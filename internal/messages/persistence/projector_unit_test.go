package persistence

import (
	"reflect"
	"testing"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

func TestProjectionIdempotencyAndVersions(t *testing.T) {
	serializer, err := messages.NewJSONEnvelopeSerializer()
	if err != nil {
		t.Fatalf("NewJSONEnvelopeSerializer() error = %v", err)
	}
	id := uuid.New()
	send := messages.NewAggregate(messages.NewDefaultAnemicModel(id)).SendMessage(
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "author", 100),
		"Chat", "@BE", "@DO + @TE@XDiary", "text", nil, nil, nil,
	)
	if send.Result() != result.Success {
		t.Fatalf("send status = %v", send.Result())
	}
	sent := send.OperationData.Model.(*messages.AnemicModel)
	attachment := uuid.New()
	add := messages.NewAggregate(sent).AddAttachment(
		events.NewCommandToAggregate(uuid.New(), messages.CommandAddAttachment, "editor", 200), attachment,
	)
	read := messages.NewAggregate(add.OperationData.Model.(*messages.AnemicModel)).ReadMessage(
		events.NewCommandToAggregate(uuid.New(), messages.CommandReadMessage, "reader", 300), "@DO",
	)

	entries := make([]commandpostgres.DomainEventEntry, 0, 3)
	for _, operation := range []*result.AggregateResult{send, add, read} {
		event, err := events.NewDomainEventFromResultChecked(operation)
		if err != nil {
			t.Fatalf("NewDomainEventFromResultChecked() error = %v", err)
		}
		entry, err := MapDomainEvent(serializer, event)
		if err != nil {
			t.Fatalf("MapDomainEvent() error = %v", err)
		}
		entries = append(entries, entry)
	}

	current, suppressed, err := projectSnapshot(serializer, nil, entries[0])
	if err != nil || suppressed {
		t.Fatalf("projectSnapshot(send) suppressed=%v error=%v", suppressed, err)
	}
	current, suppressed, err = projectSnapshot(serializer, current, entries[1])
	if err != nil || suppressed || current.Version() != 200 {
		t.Fatalf("projectSnapshot(add) version=%d suppressed=%v error=%v", current.Version(), suppressed, err)
	}
	beforeRead := current.GetValueObjects()
	current, suppressed, err = projectSnapshot(serializer, current, entries[2])
	if err != nil || suppressed || current.Version() != 300 {
		t.Fatalf("projectSnapshot(read) version=%d suppressed=%v error=%v", current.Version(), suppressed, err)
	}
	if reflect.DeepEqual(beforeRead, current.GetValueObjects()) {
		t.Fatal("read event did not increment the snapshot")
	}
	wantReceipts := []messages.ReadReceipt{{Product: "Chat", Role: "@DO", Moment: 300}}
	if !reflect.DeepEqual(current.ReadReceipts().Items, wantReceipts) {
		t.Fatalf("receipts = %#v, want %#v", current.ReadReceipts().Items, wantReceipts)
	}

	sameVersionOtherPayload := entries[2]
	sameVersionOtherPayload.ChangedValueObjectsJSON = entries[1].ChangedValueObjectsJSON
	next, suppressed, err := projectSnapshot(serializer, current, sameVersionOtherPayload)
	if err != nil || !suppressed || next != current {
		t.Fatalf("same-version other payload = next %p current %p, suppressed %v, error %v", next, current, suppressed, err)
	}

	for _, entry := range []commandpostgres.DomainEventEntry{entries[2], entries[1], entries[0]} {
		next, suppressed, err := projectSnapshot(serializer, current, entry)
		if err != nil || !suppressed || next != current {
			t.Fatalf("projectSnapshot(stale %d) = next %p current %p, suppressed %v, error %v", entry.Version, next, current, suppressed, err)
		}
	}
}

func TestProjectSnapshotRequiresFullSnapshotForIncrementalEvent(t *testing.T) {
	serializer, err := messages.NewJSONEnvelopeSerializer()
	if err != nil {
		t.Fatalf("NewJSONEnvelopeSerializer() error = %v", err)
	}
	entry := commandpostgres.DomainEventEntry{
		ID: uuid.New(), Version: 200, BoundedContext: "Chat", CommandName: messages.CommandAddAttachment,
		ChangedValueObjectsJSON: `[]`,
	}
	if next, suppressed, err := projectSnapshot(serializer, nil, entry); err == nil || next != nil || suppressed {
		t.Fatalf("projectSnapshot(add without snapshot) = %#v, %v, %v; want nil, false, error", next, suppressed, err)
	}
}
