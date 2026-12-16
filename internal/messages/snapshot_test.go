package messages_test

import (
	"reflect"
	"testing"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

func TestSnapshotRoundTripAndIncrementalApplyWithoutEventHistory(t *testing.T) {
	history := buildMessageHistory(t)
	serializer := newMessageSerializer(t)
	rehydrator := newMessageRehydrator(t)

	throughAttachment, err := rehydrator.Rehydrate(history.id, history.entries[:2])
	if err != nil {
		t.Fatalf("Rehydrate(prefix) error = %v", err)
	}
	encoded, err := messages.MarshalSnapshot(throughAttachment)
	if err != nil {
		t.Fatalf("MarshalSnapshot() error = %v", err)
	}
	restored, err := messages.RestoreSnapshot(encoded)
	if err != nil {
		t.Fatalf("RestoreSnapshot() error = %v", err)
	}
	assertMessageAtVersion(t, restored, history, 200)
	if !reflect.DeepEqual(restored.GetValueObjects(), throughAttachment.GetValueObjects()) {
		t.Fatalf("snapshot round trip changed value objects\n got: %#v\nwant: %#v", restored.GetValueObjects(), throughAttachment.GetValueObjects())
	}

	// Only the restored full snapshot and the next changed-VO entry are supplied.
	// No event reader or earlier event history is available to this operation.
	incremental, err := messages.ApplyDomainEvent(serializer, restored, history.entries[2])
	if err != nil {
		t.Fatalf("ApplyDomainEvent(incremental) error = %v", err)
	}
	fullyReplayed, err := rehydrator.Rehydrate(history.id, history.entries)
	if err != nil {
		t.Fatalf("Rehydrate(full) error = %v", err)
	}
	assertMessageAtVersion(t, incremental, history, 300)
	if !reflect.DeepEqual(incremental.GetValueObjects(), fullyReplayed.GetValueObjects()) {
		t.Fatalf("incremental snapshot != full replay\n got: %#v\nwant: %#v", incremental.GetValueObjects(), fullyReplayed.GetValueObjects())
	}

	secondEncoding, err := messages.MarshalSnapshot(incremental)
	if err != nil {
		t.Fatalf("MarshalSnapshot(incremental) error = %v", err)
	}
	secondRestore, err := messages.RestoreSnapshot(secondEncoding)
	if err != nil {
		t.Fatalf("RestoreSnapshot(incremental) error = %v", err)
	}
	assertMessageAtVersion(t, secondRestore, history, 300)
}

func TestSnapshotHelpersRejectInvalidInputWithoutMutatingState(t *testing.T) {
	history := buildMessageHistory(t)
	serializer := newMessageSerializer(t)
	model, err := newMessageRehydrator(t).Rehydrate(history.id, history.entries[:2])
	if err != nil {
		t.Fatalf("Rehydrate(prefix) error = %v", err)
	}
	before, err := messages.MarshalSnapshot(model)
	if err != nil {
		t.Fatalf("MarshalSnapshot(before) error = %v", err)
	}

	malformed := history.entries[2]
	malformed.ChangedValueObjectsJSON = `[`
	if next, err := messages.ApplyDomainEvent(serializer, model, malformed); err == nil || next != nil {
		t.Fatalf("ApplyDomainEvent(malformed) = %#v, %v; want nil, error", next, err)
	}
	after, err := messages.MarshalSnapshot(model)
	if err != nil {
		t.Fatalf("MarshalSnapshot(after) error = %v", err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatal("failed incremental apply mutated the input snapshot")
	}
	if _, err := messages.RestoreSnapshot([]byte(`{`)); err == nil {
		t.Fatal("RestoreSnapshot(malformed) unexpectedly succeeded")
	}
	if _, err := messages.MarshalSnapshot(nil); err == nil {
		t.Fatal("MarshalSnapshot(nil) unexpectedly succeeded")
	}
}
