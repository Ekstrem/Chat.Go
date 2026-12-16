package messages_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

func command(name string, version int64) *events.CommandToAggregateData {
	return events.NewCommandToAggregate(uuid.New(), name, "@BE", version)
}

func modelFrom(t *testing.T, operation *result.AggregateResult) *messages.AnemicModel {
	t.Helper()
	if operation == nil || operation.OperationData == nil {
		t.Fatal("operation data is nil")
	}
	model, ok := operation.OperationData.Model.(*messages.AnemicModel)
	if !ok || model == nil {
		t.Fatalf("model type = %T, want *messages.AnemicModel", operation.OperationData.Model)
	}
	return model
}

func aggregateFrom(t *testing.T, operation *result.AggregateResult) *messages.AnemicModel {
	t.Helper()
	if operation == nil || operation.OperationData == nil {
		t.Fatal("operation data is nil")
	}
	model, ok := operation.OperationData.Aggregate.(*messages.AnemicModel)
	if !ok || model == nil {
		t.Fatalf("aggregate type = %T, want *messages.AnemicModel", operation.OperationData.Aggregate)
	}
	return model
}

func requireStatus(t *testing.T, operation *result.AggregateResult, want result.DomainOperationResult) {
	t.Helper()
	if operation.Result() != want {
		t.Fatalf("Result() = %v, want %v; reasons = %q", operation.Result(), want, operation.Reasons)
	}
}

func requireEvent(t *testing.T, operation *result.AggregateResult) *events.DomainEvent {
	t.Helper()
	event, err := events.NewDomainEventFromResultChecked(operation)
	if err != nil {
		t.Fatalf("NewDomainEventFromResultChecked() error = %v; result = %v, reasons = %q", err, operation.Result(), operation.Reasons)
	}
	if event == nil {
		t.Fatal("publishable operation returned a nil event")
	}
	return event
}

func requireNoEvent(t *testing.T, operation *result.AggregateResult) {
	t.Helper()
	event, err := events.NewDomainEventFromResultChecked(operation)
	if !errors.Is(err, events.ErrAggregateResultNotPublishable) {
		t.Fatalf("event error = %v, want ErrAggregateResultNotPublishable", err)
	}
	if event != nil {
		t.Fatalf("event = %#v, want nil for rejected operation", event)
	}
}

func requireReason(t *testing.T, operation *result.AggregateResult, fragment string) {
	t.Helper()
	for _, reason := range operation.Reasons {
		if strings.Contains(strings.ToLower(reason), strings.ToLower(fragment)) {
			return
		}
	}
	t.Fatalf("reasons = %q, want fragment %q", operation.Reasons, fragment)
}

func sendMessage(t *testing.T, model *messages.AnemicModel, name string, version int64, product, role, to, text string) *result.AggregateResult {
	t.Helper()
	return messages.NewAggregate(model).SendMessage(
		command(name, version), product, role, to, text, nil, nil, nil)
}

func mustSend(t *testing.T, version int64, to, text string) (*result.AggregateResult, *messages.AnemicModel) {
	t.Helper()
	operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, version, "Chat", "@BE", to, text)
	requireStatus(t, operation, result.Success)
	requireEvent(t, operation)
	return operation, modelFrom(t, operation)
}

func TestSendMessage_WhenValidInput_ShouldCreatePublishableMessage(t *testing.T) {
	id := uuid.New()
	correlationToken := uuid.New()
	attachmentA := uuid.New()
	attachmentB := uuid.New()
	replyTo := uuid.New()
	cmd := events.NewCommandToAggregate(correlationToken, messages.CommandSendMessage, "@BE", 1_700_000_000_123)

	operation := messages.NewAggregate(messages.NewDefaultAnemicModel(id)).SendMessage(
		cmd,
		"XDiary",
		"@BE",
		"@LM@Chat + @TE",
		"привет, 世界 🙂",
		[]uuid.UUID{attachmentA, attachmentA, attachmentB},
		&replyTo,
		map[string]string{"priority": "high", "deadline": "tomorrow"},
	)

	requireStatus(t, operation, result.Success)
	if len(operation.Reasons) != 0 {
		t.Fatalf("Reasons = %q, want none", operation.Reasons)
	}
	model := modelFrom(t, operation)
	if model.ID() != id {
		t.Fatalf("ID() = %v, want %v", model.ID(), id)
	}
	if model.Version() != cmd.Ver || model.Root().Timestamp != cmd.Ver {
		t.Fatalf("version/timestamp = %d/%d, want %d", model.Version(), model.Root().Timestamp, cmd.Ver)
	}
	if model.Root().Product != "XDiary" || model.Root().Role != "@BE" {
		t.Fatalf("Root() = %#v", model.Root())
	}
	if model.Text().Value != "привет, 世界 🙂" {
		t.Fatalf("Text() = %q", model.Text().Value)
	}
	wantAddressees := []messages.AddresseeItem{{Product: "Chat", Role: "@LM"}, {Product: "XDiary", Role: "@TE"}}
	if !reflect.DeepEqual(model.Addressee().Items, wantAddressees) {
		t.Fatalf("Addressee().Items = %#v, want %#v", model.Addressee().Items, wantAddressees)
	}
	wantAttachments := []uuid.UUID{attachmentA, attachmentB}
	if !reflect.DeepEqual(model.Attachments().Items, wantAttachments) {
		t.Fatalf("Attachments().Items = %v, want %v", model.Attachments().Items, wantAttachments)
	}
	if model.ReplyTo() == nil || *model.ReplyTo() != replyTo {
		t.Fatalf("ReplyTo() = %v, want %v", model.ReplyTo(), replyTo)
	}
	if !reflect.DeepEqual(model.ExtendedFields().Items, map[string]string{"priority": "high", "deadline": "tomorrow"}) {
		t.Fatalf("ExtendedFields().Items = %#v", model.ExtendedFields().Items)
	}
	if len(model.ReadReceipts().Items) != 0 {
		t.Fatalf("ReadReceipts().Items = %#v, want empty", model.ReadReceipts().Items)
	}
	if model.CommandName() != messages.CommandSendMessage || model.SubjectName() != "@BE" || model.CorrelationToken() != correlationToken {
		t.Fatalf("command metadata = %q/%q/%v", model.CommandName(), model.SubjectName(), model.CorrelationToken())
	}

	old := aggregateFrom(t, operation)
	if old.ID() != id || old.Version() != 0 || old.Text().Value != "" || len(old.GetValueObjects()) != 0 {
		t.Fatalf("old model mutated or is not default: id=%v version=%d text=%q VOs=%#v", old.ID(), old.Version(), old.Text().Value, old.GetValueObjects())
	}

	event := requireEvent(t, operation)
	if event.AggregateID != id || event.Ver != 0 {
		t.Fatalf("event key = %v/%d, want %v/0", event.AggregateID, event.Ver, id)
	}
	if event.Command == nil || event.Command.CorrToken != correlationToken || event.Command.CmdName != messages.CommandSendMessage || event.Command.SubjName != "@BE" || event.Command.Ver != cmd.Ver {
		t.Fatalf("event command = %#v", event.Command)
	}
	if event.CorrelationToken() != correlationToken || event.ResultStatus != result.Success {
		t.Fatalf("event correlation/result = %v/%v", event.CorrelationToken(), event.ResultStatus)
	}
	for _, name := range []string{"Root", "Text", "To", "Attachments", "Reply", "ExtendedFields", "ReadReceipts"} {
		if _, ok := event.ChangedValueObjects[name]; !ok {
			t.Errorf("ChangedValueObjects lacks %q: %#v", name, event.ChangedValueObjects)
		}
	}
}

func TestSendMessage_WhenVersionOmitted_ShouldUseCurrentUnixMilliseconds(t *testing.T) {
	before := time.Now().UTC().UnixMilli()
	operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 0, "Chat", "@BE", "@DO", "text")
	after := time.Now().UTC().UnixMilli()

	requireStatus(t, operation, result.Success)
	version := modelFrom(t, operation).Version()
	if version < before || version > after {
		t.Fatalf("Version() = %d, want within [%d, %d]", version, before, after)
	}
}

func TestSendMessage_WhenMessageAlreadyExists_ShouldRejectWithoutEvent(t *testing.T) {
	_, existing := mustSend(t, 100, "@DO", "original")

	operation := sendMessage(t, existing, messages.CommandSendMessage, 200, "Chat", "@BE", "@TE", "replacement")

	requireStatus(t, operation, result.Exception)
	requireReason(t, operation, "уже создано")
	requireNoEvent(t, operation)
	if existing.Text().Value != "original" || existing.Version() != 100 {
		t.Fatalf("existing model changed: text=%q version=%d", existing.Text().Value, existing.Version())
	}
}

func TestSendMessage_WhenRootIdentityMissing_ShouldRejectWithoutEvent(t *testing.T) {
	for _, test := range []struct {
		name    string
		product string
		role    string
		reason  string
	}{
		{name: "empty product", product: "", role: "@BE", reason: "product"},
		{name: "whitespace product", product: " \t\r\n", role: "@BE", reason: "product"},
		{name: "empty role", product: "Chat", role: "", reason: "role"},
		{name: "whitespace role", product: "Chat", role: " \t\r\n", reason: "role"},
	} {
		t.Run(test.name, func(t *testing.T) {
			operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 100, test.product, test.role, "@DO", "text")
			requireStatus(t, operation, result.Exception)
			requireReason(t, operation, test.reason)
			requireNoEvent(t, operation)
		})
	}
}

func TestAddAttachment_WhenExistingMessage_ShouldGrowOnlyAttachments(t *testing.T) {
	_, sent := mustSend(t, 100, "@DO", "original")
	attachment := uuid.New()
	correlationToken := uuid.New()
	cmd := events.NewCommandToAggregate(correlationToken, messages.CommandAddAttachment, "@BE", 200)

	operation := messages.NewAggregate(sent).AddAttachment(cmd, attachment)

	requireStatus(t, operation, result.Success)
	model := modelFrom(t, operation)
	if !reflect.DeepEqual(model.Attachments().Items, []uuid.UUID{attachment}) {
		t.Fatalf("Attachments().Items = %v", model.Attachments().Items)
	}
	if model.Version() != 200 || model.CommandName() != messages.CommandAddAttachment || model.SubjectName() != "@BE" || model.CorrelationToken() != correlationToken {
		t.Fatalf("new metadata = version %d, command %q, subject %q, token %v", model.Version(), model.CommandName(), model.SubjectName(), model.CorrelationToken())
	}
	if sent.Version() != 100 || len(sent.Attachments().Items) != 0 {
		t.Fatalf("old model changed: version=%d attachments=%v", sent.Version(), sent.Attachments().Items)
	}
	if model.Text() != sent.Text() || model.Root() != sent.Root() || !reflect.DeepEqual(model.Addressee().Items, sent.Addressee().Items) || !reflect.DeepEqual(model.ExtendedFields().Items, sent.ExtendedFields().Items) {
		t.Fatal("AddAttachment changed immutable message content")
	}

	event := requireEvent(t, operation)
	if event.Ver != 100 || event.Command.Ver != 200 || event.Command.CorrToken != correlationToken || event.Command.CmdName != messages.CommandAddAttachment {
		t.Fatalf("event metadata = %#v", event)
	}
	if len(event.ChangedValueObjects) != 1 {
		t.Fatalf("ChangedValueObjects = %#v, want only Attachments", event.ChangedValueObjects)
	}
	if _, ok := event.ChangedValueObjects["Attachments"]; !ok {
		t.Fatalf("ChangedValueObjects = %#v, want Attachments", event.ChangedValueObjects)
	}
}

func TestAddAttachment_WhenDuplicate_ShouldNotDuplicateButShouldAdvanceVersion(t *testing.T) {
	_, sent := mustSend(t, 100, "@DO", "original")
	attachment := uuid.New()
	first := messages.NewAggregate(sent).AddAttachment(command(messages.CommandAddAttachment, 200), attachment)
	requireStatus(t, first, result.Success)
	firstModel := modelFrom(t, first)

	second := messages.NewAggregate(firstModel).AddAttachment(command(messages.CommandAddAttachment, 300), attachment)

	requireStatus(t, second, result.Success)
	model := modelFrom(t, second)
	if !reflect.DeepEqual(model.Attachments().Items, []uuid.UUID{attachment}) {
		t.Fatalf("Attachments().Items = %v, want one item", model.Attachments().Items)
	}
	if model.Version() != 300 || firstModel.Version() != 200 {
		t.Fatalf("versions = old %d, new %d; want 200/300", firstModel.Version(), model.Version())
	}
	requireEvent(t, second)
}

func TestAddAttachment_WhenInvalidStateOrID_ShouldRejectWithoutEvent(t *testing.T) {
	t.Run("missing message", func(t *testing.T) {
		operation := messages.NewAggregate(messages.NewDefaultAnemicModel(uuid.New())).AddAttachment(command(messages.CommandAddAttachment, 100), uuid.New())
		requireStatus(t, operation, result.Exception)
		requireReason(t, operation, "не найдено")
		requireNoEvent(t, operation)
	})

	t.Run("empty attachment id", func(t *testing.T) {
		_, sent := mustSend(t, 100, "@DO", "original")
		operation := messages.NewAggregate(sent).AddAttachment(command(messages.CommandAddAttachment, 200), uuid.Nil)
		requireStatus(t, operation, result.Exception)
		requireReason(t, operation, "attachmentId")
		requireNoEvent(t, operation)
		if sent.Version() != 100 || len(sent.Attachments().Items) != 0 {
			t.Fatal("rejected AddAttachment mutated input model")
		}
	})
}

func TestReadMessage_WhenRecipientsRead_ShouldReplaceOnlyTheirReceipts(t *testing.T) {
	_, sent := mustSend(t, 100, "@DO@Chat + @TE@XDiary", "original")

	first := messages.NewAggregate(sent).ReadMessage(command(messages.CommandReadMessage, 200), "@DO@Chat")
	requireStatus(t, first, result.Success)
	firstModel := modelFrom(t, first)
	wantFirst := []messages.ReadReceipt{{Product: "Chat", Role: "@DO", Moment: 200}}
	if !reflect.DeepEqual(firstModel.ReadReceipts().Items, wantFirst) {
		t.Fatalf("first receipts = %#v, want %#v", firstModel.ReadReceipts().Items, wantFirst)
	}
	if len(sent.ReadReceipts().Items) != 0 || sent.Version() != 100 {
		t.Fatal("ReadMessage mutated the sent model")
	}
	firstEvent := requireEvent(t, first)
	if len(firstEvent.ChangedValueObjects) != 1 {
		t.Fatalf("first event changes = %#v, want only ReadReceipts", firstEvent.ChangedValueObjects)
	}
	if _, ok := firstEvent.ChangedValueObjects["ReadReceipts"]; !ok {
		t.Fatalf("first event changes = %#v", firstEvent.ChangedValueObjects)
	}

	second := messages.NewAggregate(firstModel).ReadMessage(command(messages.CommandReadMessage, 300), "@TE@XDiary")
	requireStatus(t, second, result.Success)
	secondModel := modelFrom(t, second)
	if len(secondModel.ReadReceipts().Items) != 2 || len(firstModel.ReadReceipts().Items) != 1 {
		t.Fatalf("receipt counts = old %d, new %d; want 1/2", len(firstModel.ReadReceipts().Items), len(secondModel.ReadReceipts().Items))
	}

	correlationToken := uuid.New()
	cmd := events.NewCommandToAggregate(correlationToken, messages.CommandReadMessage, "@do", 400)
	replacement := messages.NewAggregate(secondModel).ReadMessage(cmd, "@do@chat")
	requireStatus(t, replacement, result.Success)
	model := modelFrom(t, replacement)
	wantReplacement := []messages.ReadReceipt{
		{Product: "XDiary", Role: "@TE", Moment: 300},
		{Product: "chat", Role: "@do", Moment: 400},
	}
	if !reflect.DeepEqual(model.ReadReceipts().Items, wantReplacement) {
		t.Fatalf("replacement receipts = %#v, want %#v", model.ReadReceipts().Items, wantReplacement)
	}
	if model.Version() != 400 || model.CorrelationToken() != correlationToken || model.CommandName() != messages.CommandReadMessage || model.SubjectName() != "@do" {
		t.Fatalf("replacement metadata = %d/%v/%q/%q", model.Version(), model.CorrelationToken(), model.CommandName(), model.SubjectName())
	}
	if model.Text() != sent.Text() || !reflect.DeepEqual(model.Addressee().Items, sent.Addressee().Items) || !reflect.DeepEqual(model.ExtendedFields().Items, sent.ExtendedFields().Items) {
		t.Fatal("ReadMessage changed immutable message content")
	}
	event := requireEvent(t, replacement)
	if event.Command.CorrToken != correlationToken || event.Command.SubjName != "@do" || event.Command.Ver != 400 {
		t.Fatalf("replacement event command = %#v", event.Command)
	}
}

func TestReadMessage_WhenInvalidStateOrAddressee_ShouldRejectWithoutEvent(t *testing.T) {
	t.Run("missing message", func(t *testing.T) {
		operation := messages.NewAggregate(messages.NewDefaultAnemicModel(uuid.New())).ReadMessage(command(messages.CommandReadMessage, 100), "@DO")
		requireStatus(t, operation, result.Exception)
		requireReason(t, operation, "не найдено")
		requireNoEvent(t, operation)
	})

	for _, test := range []struct {
		addressee string
		reason    string
	}{
		{addressee: "", reason: "to"},
		{addressee: "  ", reason: "to"},
		{addressee: "not-a-role", reason: "to"},
		{addressee: "@DO + @TE", reason: "addressee"},
		{addressee: "ALL", reason: "addressee"},
		{addressee: "ALL@Chat", reason: "addressee"},
	} {
		t.Run(test.addressee, func(t *testing.T) {
			_, sent := mustSend(t, 100, "@DO", "original")
			operation := messages.NewAggregate(sent).ReadMessage(command(messages.CommandReadMessage, 200), test.addressee)
			requireStatus(t, operation, result.Exception)
			requireReason(t, operation, test.reason)
			requireNoEvent(t, operation)
			if sent.Version() != 100 || len(sent.ReadReceipts().Items) != 0 {
				t.Fatal("rejected ReadMessage mutated input model")
			}
		})
	}
}
