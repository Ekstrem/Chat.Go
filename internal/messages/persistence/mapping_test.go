package persistence_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
	"github.com/Ekstrem/Chat.Go/internal/messages/persistence"
)

type recordingExpectedStore struct {
	entries  []commandpostgres.DomainEventEntry
	expected []int64
	err      error
}

func (s *recordingExpectedStore) SaveEventExpected(_ context.Context, entry *commandpostgres.DomainEventEntry, expectedVersion int64) error {
	s.expected = append(s.expected, expectedVersion)
	if s.err != nil {
		return s.err
	}
	s.entries = append(s.entries, *entry)
	return nil
}

type recordingProjector struct {
	entries []commandpostgres.DomainEventEntry
	err     error
	onApply func()
}

func (p *recordingProjector) Apply(_ context.Context, entry commandpostgres.DomainEventEntry) error {
	if p.onApply != nil {
		p.onApply()
	}
	if p.err != nil {
		return p.err
	}
	p.entries = append(p.entries, entry)
	return nil
}

func TestMapDomainEventUsesResultingVersionAndTypedMessagesSerializer(t *testing.T) {
	serializer := newPersistenceSerializer(t)
	id := uuid.New()
	send := messages.NewAggregate(messages.NewDefaultAnemicModel(id)).SendMessage(
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "author", 100),
		"Chat", "@BE", "@DO + @TE@XDiary", "text 世界", nil, nil, map[string]string{"k": "v"},
	)
	requirePersistenceStatus(t, send, result.Success)
	sendEvent := requirePersistenceEvent(t, send)
	if sendEvent.Version() != 0 || sendEvent.Command.Version() != 100 {
		t.Fatalf("test event versions = acted-on %d, resulting %d", sendEvent.Version(), sendEvent.Command.Version())
	}

	entry, err := persistence.MapDomainEvent(serializer, sendEvent)
	if err != nil {
		t.Fatalf("MapDomainEvent(send) error = %v", err)
	}
	if entry.ID != id || entry.Version != 100 {
		t.Fatalf("entry identity/version = %s/%d, want %s/100", entry.ID, entry.Version, id)
	}
	if entry.BoundedContext != sendEvent.ContextName || entry.CommandName != messages.CommandSendMessage || entry.SubjectName != "author" {
		t.Fatalf("entry metadata = %#v", entry)
	}
	if entry.Result != result.Success.String() {
		t.Fatalf("entry Result = %q, want Success", entry.Result)
	}
	decoded, err := serializer.Deserialize([]byte(entry.ChangedValueObjectsJSON))
	if err != nil {
		t.Fatalf("Deserialize(entry changes) error = %v", err)
	}
	if !reflect.DeepEqual(decoded, sendEvent.ChangedValueObjects) {
		t.Fatalf("typed changes round trip\n got: %#v\nwant: %#v", decoded, sendEvent.ChangedValueObjects)
	}

	add := messages.NewAggregate(persistenceModel(t, send)).AddAttachment(
		events.NewCommandToAggregate(uuid.New(), messages.CommandAddAttachment, "editor", 200), uuid.New(),
	)
	requirePersistenceStatus(t, add, result.Success)
	addEvent := requirePersistenceEvent(t, add)
	addEntry, err := persistence.MapDomainEvent(serializer, addEvent)
	if err != nil {
		t.Fatalf("MapDomainEvent(add) error = %v", err)
	}
	if addEvent.Version() != 100 || addEvent.Command.Version() != 200 || addEntry.Version != 200 {
		t.Fatalf("second command acted-on/resulting/entry = %d/%d/%d, want 100/200/200", addEvent.Version(), addEvent.Command.Version(), addEntry.Version)
	}
}

func TestDurableEventBusAppendsExpectedVersionBeforeSharedApply(t *testing.T) {
	serializer := newPersistenceSerializer(t)
	_, sent := persistenceMustSend(t, 100)
	add := messages.NewAggregate(sent).AddAttachment(
		events.NewCommandToAggregate(uuid.New(), messages.CommandAddAttachment, "editor", 200), uuid.New(),
	)
	requirePersistenceStatus(t, add, result.Success)
	event := requirePersistenceEvent(t, add)

	store := &recordingExpectedStore{}
	projector := &recordingProjector{}
	projector.onApply = func() {
		if len(store.entries) != 1 {
			t.Fatalf("Apply ran before append completed; stored events = %d", len(store.entries))
		}
	}
	bus, err := persistence.NewDurableEventBus(store, serializer, projector)
	if err != nil {
		t.Fatalf("NewDurableEventBus() error = %v", err)
	}
	if err := bus.HandleEvent(context.Background(), event); err != nil {
		t.Fatalf("HandleEvent() error = %v", err)
	}
	if !reflect.DeepEqual(store.expected, []int64{100}) {
		t.Fatalf("SaveEventExpected expected versions = %v, want acted-on [100]", store.expected)
	}
	if len(store.entries) != 1 || store.entries[0].Version != 200 || len(projector.entries) != 1 || projector.entries[0].Version != 200 {
		t.Fatalf("stored/projected entries = %#v / %#v", store.entries, projector.entries)
	}
}

func TestDurableEventBusFailureSemantics(t *testing.T) {
	serializer := newPersistenceSerializer(t)
	operation, _ := persistenceMustSend(t, 100)
	event := requirePersistenceEvent(t, operation)

	t.Run("append error prevents Apply", func(t *testing.T) {
		appendErr := errors.New("forced append failure")
		store := &recordingExpectedStore{err: appendErr}
		projector := &recordingProjector{}
		bus, err := persistence.NewDurableEventBus(store, serializer, projector)
		if err != nil {
			t.Fatalf("NewDurableEventBus() error = %v", err)
		}
		if err := bus.HandleEvent(context.Background(), event); !errors.Is(err, appendErr) {
			t.Fatalf("HandleEvent() error = %v, want append error", err)
		}
		if len(store.entries) != 0 || len(projector.entries) != 0 {
			t.Fatalf("failed append produced store/projection entries: %#v / %#v", store.entries, projector.entries)
		}
	})

	t.Run("projection error does not erase committed entry", func(t *testing.T) {
		projectionErr := errors.New("forced projection failure")
		store := &recordingExpectedStore{}
		projector := &recordingProjector{err: projectionErr}
		bus, err := persistence.NewDurableEventBus(store, serializer, projector)
		if err != nil {
			t.Fatalf("NewDurableEventBus() error = %v", err)
		}
		if err := bus.HandleEvent(context.Background(), event); !errors.Is(err, projectionErr) {
			t.Fatalf("HandleEvent() error = %v, want projection error", err)
		}
		if len(store.entries) != 1 || store.entries[0].Version != 100 {
			t.Fatalf("committed entry was lost: %#v", store.entries)
		}
	})
}

func TestAggregateOperationsDomainExceptionAndDurableErrorAreNotSuccess(t *testing.T) {
	models := &stubMessageRepository{}
	publishCalls := 0
	durableErr := errors.New("durable unavailable")
	operations, err := persistence.NewAggregateOperations(models, func(context.Context, *events.DomainEvent) error {
		publishCalls++
		return durableErr
	})
	if err != nil {
		t.Fatalf("NewAggregateOperations() error = %v", err)
	}

	accepted, err := operations.SendMessage(context.Background(), uuid.New(),
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "author", 100),
		persistence.SendMessageInput{Product: "Chat", Role: "@BE", To: "@DO", Text: "valid"},
	)
	if !errors.Is(err, durableErr) || accepted != nil {
		t.Fatalf("durable failure result = %#v, %v; want nil result and error", accepted, err)
	}
	if publishCalls != 1 {
		t.Fatalf("publish calls = %d, want 1", publishCalls)
	}

	rejected, err := operations.SendMessage(context.Background(), uuid.New(),
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "author", 200),
		persistence.SendMessageInput{Product: "Chat", Role: "@BE", To: "@DO", Text: " \t\n"},
	)
	if err != nil || rejected == nil || rejected.Result() != result.Exception {
		t.Fatalf("domain exception result = %#v, %v; want Exception without infrastructure error", rejected, err)
	}
	if publishCalls != 1 {
		t.Fatalf("Exception published an event; calls = %d", publishCalls)
	}
	if len(models.calls) != 2 {
		t.Fatalf("repository calls = %d, want 2", len(models.calls))
	}
}

func TestAggregateOperationsSendMessageGeneratesNonNilID(t *testing.T) {
	models := &stubMessageRepository{}
	var published *events.DomainEvent
	operations, err := persistence.NewAggregateOperations(models, func(_ context.Context, event *events.DomainEvent) error {
		published = event
		return nil
	})
	if err != nil {
		t.Fatalf("NewAggregateOperations() error = %v", err)
	}

	accepted, err := operations.SendMessage(context.Background(), uuid.Nil,
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "author", 100),
		persistence.SendMessageInput{Product: "Chat", Role: "@BE", To: "@DO", Text: "valid"},
	)
	if err != nil {
		t.Fatalf("SendMessage(nil ID) error = %v", err)
	}
	requirePersistenceStatus(t, accepted, result.Success)
	id := persistenceModel(t, accepted).ID()
	if id == uuid.Nil {
		t.Fatal("SendMessage(nil ID) returned a nil aggregate ID")
	}
	if published == nil || published.AggregateID != id {
		t.Fatalf("published event ID = %#v, want generated ID %s", published, id)
	}
	if len(models.calls) != 1 || models.calls[0] != id {
		t.Fatalf("repository IDs = %v, want [%s]", models.calls, id)
	}
}

type stubMessageRepository struct {
	model *messages.AnemicModel
	calls []uuid.UUID
}

func (r *stubMessageRepository) GetByID(_ context.Context, id uuid.UUID) ([]*messages.AnemicModel, error) {
	r.calls = append(r.calls, id)
	if r.model == nil {
		return []*messages.AnemicModel{}, nil
	}
	return []*messages.AnemicModel{r.model}, nil
}

func (r *stubMessageRepository) GetByIDAndVersion(_ context.Context, _ uuid.UUID, _ int64) (*messages.AnemicModel, error) {
	return r.model, nil
}

func (r *stubMessageRepository) GetByCorrelationToken(_ context.Context, _ uuid.UUID) (*messages.AnemicModel, error) {
	return r.model, nil
}

func newPersistenceSerializer(t *testing.T) messages.ValueObjectSerializer {
	t.Helper()
	serializer, err := messages.NewJSONEnvelopeSerializer()
	if err != nil {
		t.Fatalf("NewJSONEnvelopeSerializer() error = %v", err)
	}
	return serializer
}

func requirePersistenceStatus(t *testing.T, operation *result.AggregateResult, want result.DomainOperationResult) {
	t.Helper()
	if operation == nil || operation.Result() != want {
		t.Fatalf("operation = %#v, want status %v", operation, want)
	}
}

func requirePersistenceEvent(t *testing.T, operation *result.AggregateResult) *events.DomainEvent {
	t.Helper()
	event, err := events.NewDomainEventFromResultChecked(operation)
	if err != nil || event == nil {
		t.Fatalf("NewDomainEventFromResultChecked() = %#v, %v", event, err)
	}
	return event
}

func persistenceModel(t *testing.T, operation *result.AggregateResult) *messages.AnemicModel {
	t.Helper()
	if operation == nil || operation.OperationData == nil {
		t.Fatal("operation data is nil")
	}
	model, ok := operation.OperationData.Model.(*messages.AnemicModel)
	if !ok || model == nil {
		t.Fatalf("model = %T, want *messages.AnemicModel", operation.OperationData.Model)
	}
	return model
}

func persistenceMustSend(t *testing.T, version int64) (*result.AggregateResult, *messages.AnemicModel) {
	t.Helper()
	operation := messages.NewAggregate(messages.NewDefaultAnemicModel(uuid.New())).SendMessage(
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "author", version),
		"Chat", "@BE", "@DO", "text", nil, nil, nil,
	)
	requirePersistenceStatus(t, operation, result.Success)
	return operation, persistenceModel(t, operation)
}
