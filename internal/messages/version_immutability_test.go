package messages_test

import (
	"math"
	"reflect"
	"strconv"
	"testing"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

func TestAddAttachment_WhenVersionNotMonotonic_ShouldCorrectWarnAndPublish(t *testing.T) {
	for _, requested := range []int64{2000, 1999} {
		t.Run(strconv.FormatInt(requested, 10), func(t *testing.T) {
			_, sent := mustSend(t, 2000, "@DO", "original")

			operation := messages.NewAggregate(sent).AddAttachment(command(messages.CommandAddAttachment, requested), uuid.New())

			requireStatus(t, operation, result.WithWarnings)
			requireReason(t, operation, "previous+1")
			model := modelFrom(t, operation)
			if model.Version() != 2001 || sent.Version() != 2000 {
				t.Fatalf("versions = old %d, new %d; want 2000/2001", sent.Version(), model.Version())
			}
			event := requireEvent(t, operation)
			if event.ResultStatus != result.WithWarnings || event.Ver != 2000 || event.Command.Ver != 2001 || event.ResultReason == "" {
				t.Fatalf("warning event = %#v", event)
			}
		})
	}
}

func TestReadMessage_WhenVersionGoesBackwards_ShouldCorrectReceiptMomentAndWarn(t *testing.T) {
	_, sent := mustSend(t, 2000, "@DO", "original")

	operation := messages.NewAggregate(sent).ReadMessage(command(messages.CommandReadMessage, 1999), "@DO")

	requireStatus(t, operation, result.WithWarnings)
	requireReason(t, operation, "previous+1")
	model := modelFrom(t, operation)
	if model.Version() != 2001 || len(model.ReadReceipts().Items) != 1 || model.ReadReceipts().Items[0].Moment != 2001 {
		t.Fatalf("version/receipts = %d/%#v, want 2001 at moment 2001", model.Version(), model.ReadReceipts().Items)
	}
	if sent.Version() != 2000 || len(sent.ReadReceipts().Items) != 0 {
		t.Fatal("corrective ReadMessage mutated old model")
	}
	requireEvent(t, operation)
}

func TestAddAttachment_WhenVersionAdvances_ShouldSucceedWithoutWarnings(t *testing.T) {
	_, sent := mustSend(t, 2000, "@DO", "original")

	operation := messages.NewAggregate(sent).AddAttachment(command(messages.CommandAddAttachment, 2001), uuid.New())

	requireStatus(t, operation, result.Success)
	if len(operation.Reasons) != 0 {
		t.Fatalf("Reasons = %q, want none", operation.Reasons)
	}
	if got := modelFrom(t, operation).Version(); got != 2001 {
		t.Fatalf("Version() = %d, want 2001", got)
	}
	requireEvent(t, operation)
}

func TestResolveVersion_WhenPreviousIsMaxInt64_ShouldPanicInsteadOfOverflow(t *testing.T) {
	_, sent := mustSend(t, math.MaxInt64, "@DO", "original")
	defer func() {
		if recovered := recover(); recovered == nil {
			t.Fatal("AddAttachment did not panic when previous+1 would overflow")
		}
	}()

	messages.NewAggregate(sent).AddAttachment(command(messages.CommandAddAttachment, 1), uuid.New())
}

func TestAnemicModel_WhenInputsOrViewsMutated_ShouldNotLeakIntoOldOrNewState(t *testing.T) {
	attachmentA := uuid.New()
	attachmentB := uuid.New()
	replacement := uuid.New()
	attachments := []uuid.UUID{attachmentA}
	replyTo := attachmentB
	extendedFields := map[string]string{"priority": "high", "nested": "original"}
	originalFields := map[string]string{"priority": "high", "nested": "original"}

	operation := messages.NewAggregate(messages.NewDefaultAnemicModel(uuid.New())).SendMessage(
		command(messages.CommandSendMessage, 100),
		"Chat",
		"@BE",
		"@DO + @TE@XDiary",
		"immutable text",
		attachments,
		&replyTo,
		extendedFields,
	)
	requireStatus(t, operation, result.Success)
	model := modelFrom(t, operation)
	old := aggregateFrom(t, operation)

	attachments[0] = replacement
	replyTo = replacement
	extendedFields["priority"] = "changed"
	delete(extendedFields, "nested")

	if !reflect.DeepEqual(model.Attachments().Items, []uuid.UUID{attachmentA}) {
		t.Fatalf("attachments aliased input: %v", model.Attachments().Items)
	}
	if model.ReplyTo() == nil || *model.ReplyTo() != attachmentB {
		t.Fatalf("reply aliased input: %v", model.ReplyTo())
	}
	if !reflect.DeepEqual(model.ExtendedFields().Items, originalFields) {
		t.Fatalf("extended fields aliased input: %#v", model.ExtendedFields().Items)
	}

	root := model.Root()
	root.Product = "changed"
	text := model.Text()
	text.Value = "changed"
	addressee := model.Addressee()
	addressee.Items[0].Role = "@changed"
	attachmentView := model.Attachments()
	attachmentView.Items[0] = replacement
	fieldsView := model.ExtendedFields()
	fieldsView.Items["priority"] = "changed-again"
	replyView := model.ReplyTo()
	*replyView = replacement

	if model.Root().Product != "Chat" || model.Text().Value != "immutable text" || model.Addressee().Items[0].Role != "@DO" {
		t.Fatal("mutating a value-object view changed the model")
	}
	if model.Attachments().Items[0] != attachmentA || *model.ReplyTo() != attachmentB || !reflect.DeepEqual(model.ExtendedFields().Items, originalFields) {
		t.Fatal("mutating a collection or pointer view changed the model")
	}

	valueObjects := model.GetValueObjects()
	for name, want := range map[string]any{
		"Root":           messages.MessageRoot{},
		"Text":           messages.MessageText{},
		"To":             messages.Addressee{},
		"Attachments":    messages.AttachmentList{},
		"Reply":          messages.Reply{},
		"ExtendedFields": messages.ExtendedFields{},
		"ReadReceipts":   messages.ReadReceiptList{},
	} {
		if reflect.TypeOf(valueObjects[name]) != reflect.TypeOf(want) {
			t.Errorf("GetValueObjects()[%q] type = %T, want %T", name, valueObjects[name], want)
		}
	}
	delete(valueObjects, "Text")
	valueObjects["Root"] = messages.MessageRoot{Product: "changed"}
	invariants := model.Invariants()
	delete(invariants, "To")
	if len(model.GetValueObjects()) != 7 || model.Text().Value != "immutable text" || len(model.Invariants()) != 7 {
		t.Fatal("mutating returned VO dictionaries changed the model")
	}

	read := messages.NewAggregate(model).ReadMessage(command(messages.CommandReadMessage, 200), "@DO")
	requireStatus(t, read, result.Success)
	readModel := modelFrom(t, read)
	receiptView := readModel.ReadReceipts()
	receiptView.Items[0].Moment = 999
	if readModel.ReadReceipts().Items[0].Moment != 200 || len(model.ReadReceipts().Items) != 0 {
		t.Fatal("receipt view or new model mutated its predecessor")
	}
	if old.Version() != 0 || old.Text().Value != "" || len(old.GetValueObjects()) != 0 {
		t.Fatal("default old model was mutated")
	}
}
