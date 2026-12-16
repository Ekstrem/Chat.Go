package messages_test

import (
	"errors"
	"reflect"
	"testing"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	seedserialization "github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

type messageHistory struct {
	id                   uuid.UUID
	entries              []commandpostgres.DomainEventEntry
	sendToken            uuid.UUID
	attachmentToken      uuid.UUID
	readToken            uuid.UUID
	initialAttachment    uuid.UUID
	additionalAttachment uuid.UUID
	replyTo              uuid.UUID
}

func domainEventEntry(t *testing.T, serializer messages.ValueObjectSerializer, operation *result.AggregateResult) commandpostgres.DomainEventEntry {
	t.Helper()
	event := requireEvent(t, operation)
	changed, err := serializer.Serialize(event.ChangedValueObjects)
	if err != nil {
		t.Fatalf("Serialize(event changes) error = %v", err)
	}
	return commandpostgres.DomainEventEntry{
		ID:                      event.AggregateID,
		Version:                 event.Command.Ver,
		CorrelationToken:        event.CorrelationToken(),
		BoundedContext:          event.ContextName,
		CommandName:             event.Command.CmdName,
		SubjectName:             event.Command.SubjName,
		ChangedValueObjectsJSON: string(changed),
		Result:                  event.ResultStatus.String(),
	}
}

func buildMessageHistory(t *testing.T) messageHistory {
	t.Helper()
	serializer := newMessageSerializer(t)
	history := messageHistory{
		id:                   uuid.New(),
		sendToken:            uuid.New(),
		attachmentToken:      uuid.New(),
		readToken:            uuid.New(),
		initialAttachment:    uuid.New(),
		additionalAttachment: uuid.New(),
		replyTo:              uuid.New(),
	}
	send := messages.NewAggregate(messages.NewDefaultAnemicModel(history.id)).SendMessage(
		events.NewCommandToAggregate(history.sendToken, messages.CommandSendMessage, "author@example", 100),
		"Chat",
		"@BE",
		"@DO + @TE@XDiary",
		"исходный текст 世界 🙂",
		[]uuid.UUID{history.initialAttachment},
		&history.replyTo,
		map[string]string{"priority": "high"},
	)
	requireStatus(t, send, result.Success)
	sent := modelFrom(t, send)

	add := messages.NewAggregate(sent).AddAttachment(
		events.NewCommandToAggregate(history.attachmentToken, messages.CommandAddAttachment, "editor@example", 200),
		history.additionalAttachment,
	)
	requireStatus(t, add, result.Success)
	withAttachment := modelFrom(t, add)

	read := messages.NewAggregate(withAttachment).ReadMessage(
		events.NewCommandToAggregate(history.readToken, messages.CommandReadMessage, "reader@example", 300),
		"@DO",
	)
	requireStatus(t, read, result.Success)

	history.entries = []commandpostgres.DomainEventEntry{
		domainEventEntry(t, serializer, send),
		domainEventEntry(t, serializer, add),
		domainEventEntry(t, serializer, read),
	}
	return history
}

func newMessageRehydrator(t *testing.T) *commandpostgres.Rehydrator[*messages.AnemicModel] {
	t.Helper()
	rehydrator, err := messages.NewRehydrator(newMessageSerializer(t))
	if err != nil {
		t.Fatalf("NewRehydrator() error = %v", err)
	}
	return rehydrator
}

func TestMessageRehydratorReplaysLatestInAscendingResultingVersionOrder(t *testing.T) {
	history := buildMessageHistory(t)
	shuffled := []commandpostgres.DomainEventEntry{history.entries[2], history.entries[0], history.entries[1]}
	originalOrder := []int64{shuffled[0].Version, shuffled[1].Version, shuffled[2].Version}

	model, err := newMessageRehydrator(t).Rehydrate(history.id, shuffled)
	if err != nil {
		t.Fatalf("Rehydrate(latest) error = %v", err)
	}
	if got := []int64{shuffled[0].Version, shuffled[1].Version, shuffled[2].Version}; !reflect.DeepEqual(got, originalOrder) {
		t.Fatalf("Rehydrate mutated input order: got %v, want %v", got, originalOrder)
	}
	assertMessageAtVersion(t, model, history, 300)
}

func TestMessageRehydratorReplaysHistoricalPrefix(t *testing.T) {
	history := buildMessageHistory(t)
	shuffledPrefix := []commandpostgres.DomainEventEntry{history.entries[1], history.entries[0]}

	model, err := newMessageRehydrator(t).Rehydrate(history.id, shuffledPrefix)
	if err != nil {
		t.Fatalf("Rehydrate(historical) error = %v", err)
	}
	assertMessageAtVersion(t, model, history, 200)
	if len(model.ReadReceipts().Items) != 0 {
		t.Fatalf("historical receipts = %#v, want empty before version 300", model.ReadReceipts().Items)
	}
}

func assertMessageAtVersion(t *testing.T, model *messages.AnemicModel, history messageHistory, version int64) {
	t.Helper()
	if model == nil {
		t.Fatal("Rehydrate returned a nil model")
	}
	if model.ID() != history.id || model.Version() != version {
		t.Fatalf("model identity/version = %s/%d, want %s/%d", model.ID(), model.Version(), history.id, version)
	}
	if model.Root() != (messages.MessageRoot{Product: "Chat", Role: "@BE", Timestamp: 100}) {
		t.Fatalf("Root() = %#v", model.Root())
	}
	if model.Text().Value != "исходный текст 世界 🙂" {
		t.Fatalf("Text() = %q", model.Text().Value)
	}
	wantAddressee := []messages.AddresseeItem{{Product: "Chat", Role: "@DO"}, {Product: "XDiary", Role: "@TE"}}
	if !reflect.DeepEqual(model.Addressee().Items, wantAddressee) {
		t.Fatalf("Addressee() = %#v, want %#v", model.Addressee().Items, wantAddressee)
	}
	wantAttachments := []uuid.UUID{history.initialAttachment, history.additionalAttachment}
	if !reflect.DeepEqual(model.Attachments().Items, wantAttachments) {
		t.Fatalf("Attachments() = %v, want %v", model.Attachments().Items, wantAttachments)
	}
	if model.ReplyTo() == nil || *model.ReplyTo() != history.replyTo {
		t.Fatalf("ReplyTo() = %v, want %s", model.ReplyTo(), history.replyTo)
	}
	if !reflect.DeepEqual(model.ExtendedFields().Items, map[string]string{"priority": "high"}) {
		t.Fatalf("ExtendedFields() = %#v", model.ExtendedFields().Items)
	}

	switch version {
	case 200:
		if model.CommandName() != messages.CommandAddAttachment || model.SubjectName() != "editor@example" || model.CorrelationToken() != history.attachmentToken {
			t.Fatalf("historical metadata = %q/%q/%s", model.CommandName(), model.SubjectName(), model.CorrelationToken())
		}
	case 300:
		if model.CommandName() != messages.CommandReadMessage || model.SubjectName() != "reader@example" || model.CorrelationToken() != history.readToken {
			t.Fatalf("latest metadata = %q/%q/%s", model.CommandName(), model.SubjectName(), model.CorrelationToken())
		}
		wantReceipts := []messages.ReadReceipt{{Product: "Chat", Role: "@DO", Moment: 300}}
		if !reflect.DeepEqual(model.ReadReceipts().Items, wantReceipts) {
			t.Fatalf("ReadReceipts() = %#v, want %#v", model.ReadReceipts().Items, wantReceipts)
		}
	default:
		t.Fatalf("unexpected assertion version %d", version)
	}
}

func TestMessageRehydratorPropagatesMalformedAndUnknownEvents(t *testing.T) {
	history := buildMessageHistory(t)
	tests := []struct {
		name    string
		payload string
		want    error
	}{
		{name: "malformed JSON", payload: `[`, want: seedserialization.ErrInvalidPayload},
		{name: "wrong payload field type", payload: `[{"key":"Attachments","type":"MessageAttachments","payload":{"items":"not-a-list"}}]`},
		{name: "unknown alias", payload: `[{"key":"Attachments","type":"Not.Registered","payload":{"items":[]}}]`, want: seedserialization.ErrUnknownAlias},
		{name: "known alias under wrong event key", payload: `[{"key":"Text","type":"MessageRoot","payload":{"product":"Chat","role":"@BE","timestamp":100}}]`, want: messages.ErrInvalidChangedValueObjects},
		{name: "unknown event key", payload: `[{"key":"Future","type":"MessageText","payload":{"value":"must not be ignored"}}]`, want: messages.ErrInvalidChangedValueObjects},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			malformed := history.entries[1]
			malformed.ChangedValueObjectsJSON = test.payload
			model, err := newMessageRehydrator(t).Rehydrate(history.id, []commandpostgres.DomainEventEntry{
				history.entries[2], malformed, history.entries[0],
			})
			if err == nil || (test.want != nil && !errors.Is(err, test.want)) {
				t.Fatalf("Rehydrate() error = %v, want non-nil matching %v", err, test.want)
			}
			if model != nil {
				t.Fatalf("Rehydrate() model = %#v, want nil on malformed event", model)
			}
		})
	}
}

func TestMessageRehydratorRejectsDuplicateVersionAndSupportsIndependentReplay(t *testing.T) {
	history := buildMessageHistory(t)
	rehydrator := newMessageRehydrator(t)

	model, err := rehydrator.Rehydrate(history.id, []commandpostgres.DomainEventEntry{
		history.entries[0], history.entries[1], history.entries[1], history.entries[2],
	})
	if !errors.Is(err, messages.ErrDuplicateEventVersion) {
		t.Fatalf("duplicate Rehydrate() error = %v, want ErrDuplicateEventVersion", err)
	}
	if model != nil {
		t.Fatalf("duplicate Rehydrate() model = %#v, want nil", model)
	}

	first, err := rehydrator.Rehydrate(history.id, history.entries)
	if err != nil {
		t.Fatalf("first replay error = %v", err)
	}
	second, err := rehydrator.Rehydrate(history.id, history.entries)
	if err != nil {
		t.Fatalf("second replay error = %v", err)
	}
	if first == second {
		t.Fatal("independent replays returned the same mutable model pointer")
	}
	assertMessageAtVersion(t, first, history, 300)
	assertMessageAtVersion(t, second, history, 300)
	if !reflect.DeepEqual(first.GetValueObjects(), second.GetValueObjects()) {
		t.Fatal("identical event streams produced different value-object snapshots")
	}
}

func TestMessageRehydratorRejectsEntryFromAnotherAggregate(t *testing.T) {
	history := buildMessageHistory(t)
	other := history.entries[0]
	other.ID = uuid.New()
	model, err := newMessageRehydrator(t).Rehydrate(history.id, []commandpostgres.DomainEventEntry{other})
	if !errors.Is(err, messages.ErrAggregateIDMismatch) {
		t.Fatalf("Rehydrate() error = %v, want ErrAggregateIDMismatch", err)
	}
	if model != nil {
		t.Fatalf("Rehydrate() model = %#v, want nil", model)
	}
}

func TestMessageRehydratorRestoresLegacyDotNetShapesAndNormalizesCollections(t *testing.T) {
	// Hand-written semantic fixture from the active .NET VO/property shapes.
	// It is not a generated .NET golden JSON fixture or a shared-database proof.
	id := uuid.New()
	token := uuid.New()
	entry := commandpostgres.DomainEventEntry{
		ID:               id,
		Version:          9_007_199_254_740_993,
		CorrelationToken: token,
		BoundedContext:   "Chat",
		CommandName:      messages.CommandSendMessage,
		SubjectName:      "legacy@example",
		ChangedValueObjectsJSON: `[
			{"key":"Root","type":"MessageRoot","payload":{"product":"Chat","role":"@BE","timestamp":9007199254740993}},
			{"key":"Text","type":"MessageText","payload":{"value":"legacy текст 🙂"}},
			{"key":"To","type":"MessageAddressee","payload":{"items":[],"to":["@DO"]}},
			{"key":"Attachments","type":"MessageAttachments","payload":{"items":null}},
			{"key":"Reply","type":"MessageReply","payload":{"to":null}},
			{"key":"ExtendedFields","type":"MessageExtendedFields","payload":{"items":null}},
			{"key":"ReadReceipts","type":"MessageReceipts","payload":{"items":[{"product":"","role":"","moment":9007199254740993,"addressee":"@DO"}]}}
		]`,
		Result: "Success",
	}

	model, err := newMessageRehydrator(t).Rehydrate(id, []commandpostgres.DomainEventEntry{entry})
	if err != nil {
		t.Fatalf("Rehydrate(legacy semantic fixture) error = %v", err)
	}
	wantAddressee := []messages.AddresseeItem{{Product: "Chat", Role: "@DO"}}
	if !reflect.DeepEqual(model.Addressee().Items, wantAddressee) {
		t.Fatalf("legacy Addressee = %#v, want %#v", model.Addressee().Items, wantAddressee)
	}
	wantReceipts := []messages.ReadReceipt{{Product: "Chat", Role: "@DO", Moment: 9_007_199_254_740_993}}
	if !reflect.DeepEqual(model.ReadReceipts().Items, wantReceipts) {
		t.Fatalf("legacy ReadReceipts = %#v, want %#v", model.ReadReceipts().Items, wantReceipts)
	}
	if model.Attachments().Items == nil || len(model.Attachments().Items) != 0 {
		t.Fatalf("Attachments = %#v, want non-nil empty", model.Attachments().Items)
	}
	if model.ExtendedFields().Items == nil || len(model.ExtendedFields().Items) != 0 {
		t.Fatalf("ExtendedFields = %#v, want non-nil empty", model.ExtendedFields().Items)
	}
	if model.Version() != entry.Version || model.Root().Timestamp != entry.Version || model.CorrelationToken() != token {
		t.Fatalf("legacy int64/metadata not restored: version=%d root=%#v token=%s", model.Version(), model.Root(), model.CorrelationToken())
	}
}

func TestMessageRehydratorSnapshotsAreMutationIsolated(t *testing.T) {
	history := buildMessageHistory(t)
	rehydrator := newMessageRehydrator(t)
	latest, err := rehydrator.Rehydrate(history.id, history.entries)
	if err != nil {
		t.Fatalf("latest replay error = %v", err)
	}
	historical, err := rehydrator.Rehydrate(history.id, history.entries[:2])
	if err != nil {
		t.Fatalf("historical replay error = %v", err)
	}

	addressee := latest.Addressee()
	addressee.Items[0].Role = "@MUTATED"
	attachments := latest.Attachments()
	attachments.Items[0] = uuid.Nil
	fields := latest.ExtendedFields()
	fields.Items["priority"] = "changed"
	reply := latest.ReplyTo()
	*reply = uuid.Nil
	receipts := latest.ReadReceipts()
	receipts.Items[0].Moment = 999
	valueObjects := latest.GetValueObjects()
	delete(valueObjects, "Root")
	valueObjectsTo := valueObjects["To"].(messages.Addressee)
	valueObjectsTo.Items[0].Product = "Mutated"
	valueObjects["To"] = valueObjectsTo

	assertMessageAtVersion(t, latest, history, 300)
	assertMessageAtVersion(t, historical, history, 200)

	fresh, err := rehydrator.Rehydrate(history.id, history.entries)
	if err != nil {
		t.Fatalf("fresh replay error = %v", err)
	}
	assertMessageAtVersion(t, fresh, history, 300)
}
