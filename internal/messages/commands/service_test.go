package commands_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
	"github.com/Ekstrem/Chat.Go/internal/messages/commands"
	"github.com/Ekstrem/Chat.Go/internal/messages/persistence"
)

type correlationAnswer struct {
	model *messages.AnemicModel
	err   error
}

type fakeModels struct {
	correlationAnswers []correlationAnswer
	correlationCalls   int
	correlationCheck   func(context.Context, int)
	byID               map[uuid.UUID][]*messages.AnemicModel
	byIDErr            error
	byIDCalls          int
}

func (f *fakeModels) GetByCorrelationToken(ctx context.Context, token uuid.UUID) (*messages.AnemicModel, error) {
	f.correlationCalls++
	if f.correlationCheck != nil {
		f.correlationCheck(ctx, f.correlationCalls)
	}
	if len(f.correlationAnswers) == 0 {
		return nil, &commandpostgres.AggregateNotFoundError{CorrelationToken: token}
	}
	answer := f.correlationAnswers[0]
	f.correlationAnswers = f.correlationAnswers[1:]
	return answer.model, answer.err
}

func (f *fakeModels) GetByID(_ context.Context, id uuid.UUID) ([]*messages.AnemicModel, error) {
	f.byIDCalls++
	if f.byIDErr != nil {
		return nil, f.byIDErr
	}
	return f.byID[id], nil
}

type fakeOperations struct {
	send      func(context.Context, uuid.UUID, characteristics.CommandToAggregate, persistence.SendMessageInput) (*result.AggregateResult, error)
	add       func(context.Context, uuid.UUID, characteristics.CommandToAggregate, uuid.UUID) (*result.AggregateResult, error)
	read      func(context.Context, uuid.UUID, characteristics.CommandToAggregate, string) (*result.AggregateResult, error)
	sendCalls int
	addCalls  int
	readCalls int
}

func (f *fakeOperations) SendMessage(ctx context.Context, id uuid.UUID, command characteristics.CommandToAggregate, input persistence.SendMessageInput) (*result.AggregateResult, error) {
	f.sendCalls++
	if f.send == nil {
		return nil, errors.New("unexpected SendMessage")
	}
	return f.send(ctx, id, command, input)
}

func (f *fakeOperations) AddAttachment(ctx context.Context, id uuid.UUID, command characteristics.CommandToAggregate, attachmentID uuid.UUID) (*result.AggregateResult, error) {
	f.addCalls++
	if f.add == nil {
		return nil, errors.New("unexpected AddAttachment")
	}
	return f.add(ctx, id, command, attachmentID)
}

func (f *fakeOperations) ReadMessage(ctx context.Context, id uuid.UUID, command characteristics.CommandToAggregate, addressee string) (*result.AggregateResult, error) {
	f.readCalls++
	if f.read == nil {
		return nil, errors.New("unexpected ReadMessage")
	}
	return f.read(ctx, id, command, addressee)
}

func TestResultJSONHasExactlyPublicDOTFields(t *testing.T) {
	notFound := commands.NewNotFound("missing")
	encoded, err := json.Marshal(notFound)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if got, want := len(payload), 3; got != want {
		t.Fatalf("JSON property count = %d, want %d: %s", got, want, encoded)
	}
	for _, name := range []string{"success", "messageId", "reasons"} {
		if _, ok := payload[name]; !ok {
			t.Errorf("JSON lacks %q: %s", name, encoded)
		}
	}
	if _, leaked := payload["isNotFound"]; leaked {
		t.Fatalf("internal not-found marker leaked: %s", encoded)
	}
	if !notFound.IsNotFound() || notFound.Success || notFound.MessageID != uuid.Nil {
		t.Fatalf("NotFound result = %#v", notFound)
	}
	if string(payload["reasons"]) != `["missing"]` {
		t.Fatalf("reasons = %s", payload["reasons"])
	}

	success := commands.NewSuccess(uuid.New(), nil)
	encoded, err = json.Marshal(success)
	if err != nil {
		t.Fatalf("Marshal(success) error = %v", err)
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("Unmarshal(success) error = %v", err)
	}
	if string(payload["reasons"]) != `[]` {
		t.Fatalf("success reasons = %s, want []", payload["reasons"])
	}
}

func TestSendGeneratesNonNilIDAndCurrentUTCCommandMetadata(t *testing.T) {
	token := uuid.New()
	models := &fakeModels{}
	operations := &fakeOperations{}
	var executedID uuid.UUID
	var input persistence.SendMessageInput
	before := time.Now().UTC().UnixMilli()
	operations.send = func(_ context.Context, id uuid.UUID, command characteristics.CommandToAggregate, got persistence.SendMessageInput) (*result.AggregateResult, error) {
		executedID = id
		input = got
		if id == uuid.Nil {
			t.Fatal("production Send passed uuid.Nil to AggregateOperations")
		}
		if command.CorrelationToken() != token || command.CommandName() != messages.CommandSendMessage || command.SubjectName() != "@BE" {
			t.Fatalf("command metadata = token %s, name %q, subject %q", command.CorrelationToken(), command.CommandName(), command.SubjectName())
		}
		if command.Version() < before || command.Version() > time.Now().UTC().UnixMilli() {
			t.Fatalf("command version %d is outside UTC current-millisecond range beginning %d", command.Version(), before)
		}
		return aggregateResult(id, result.Success, nil), nil
	}
	service := newCommandService(t, models, operations)
	replyTo := uuid.New()
	attachment := uuid.New()
	got, err := service.Send(context.Background(), commands.SendMessageCommand{
		CorrelationToken: token, Product: "Chat", Role: "@BE", To: "@DO", Text: "hello",
		Attachments: []uuid.UUID{attachment}, ReplyTo: &replyTo, ExtendedFields: map[string]string{"priority": "high"},
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if !got.Success || got.MessageID == uuid.Nil || got.MessageID != executedID || got.IsNotFound() {
		t.Fatalf("Send() result = %#v, executed ID = %s", got, executedID)
	}
	if got.Reasons == nil || len(got.Reasons) != 0 {
		t.Fatalf("Send() reasons = %#v, want non-nil empty", got.Reasons)
	}
	if input.Product != "Chat" || input.Role != "@BE" || input.To != "@DO" || input.Text != "hello" ||
		!reflect.DeepEqual(input.Attachments, []uuid.UUID{attachment}) || input.ReplyTo == nil || *input.ReplyTo != replyTo ||
		!reflect.DeepEqual(input.ExtendedFields, map[string]string{"priority": "high"}) {
		t.Fatalf("Send input = %#v", input)
	}
	if models.correlationCalls != 1 || models.byIDCalls != 0 || operations.sendCalls != 1 {
		t.Fatalf("calls correlation/byID/send = %d/%d/%d", models.correlationCalls, models.byIDCalls, operations.sendCalls)
	}
}

func TestCorrelationRetryReturnsOriginalIDWithoutExecuting(t *testing.T) {
	originalID := uuid.New()
	token := uuid.New()
	original := messages.NewDefaultAnemicModel(originalID)
	tests := []struct {
		name    string
		invoke  func(*commands.Service) (commands.Result, error)
		opCalls func(*fakeOperations) int
	}{
		{
			name: "send",
			invoke: func(service *commands.Service) (commands.Result, error) {
				return service.Send(context.Background(), commands.SendMessageCommand{CorrelationToken: token, Product: "Chat", Role: "@BE", To: "@DO", Text: "changed retry"})
			},
			opCalls: func(operations *fakeOperations) int { return operations.sendCalls },
		},
		{
			name: "add attachment",
			invoke: func(service *commands.Service) (commands.Result, error) {
				return service.AddAttachment(context.Background(), commands.AddAttachmentCommand{CorrelationToken: token, MessageID: uuid.New(), AttachmentID: uuid.New(), Role: "@BE"})
			},
			opCalls: func(operations *fakeOperations) int { return operations.addCalls },
		},
		{
			name: "read",
			invoke: func(service *commands.Service) (commands.Result, error) {
				return service.Read(context.Background(), commands.ReadMessageCommand{CorrelationToken: token, MessageID: uuid.New(), Addressee: "@DO"})
			},
			opCalls: func(operations *fakeOperations) int { return operations.readCalls },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			models := &fakeModels{correlationAnswers: []correlationAnswer{{model: original}}}
			operations := &fakeOperations{}
			service := newCommandService(t, models, operations)
			got, err := test.invoke(service)
			if err != nil || !got.Success || got.MessageID != originalID {
				t.Fatalf("retry result = %#v, %v; want original %s", got, err, originalID)
			}
			if got.Reasons == nil || len(got.Reasons) != 0 {
				t.Fatalf("retry reasons = %#v", got.Reasons)
			}
			if calls := test.opCalls(operations); calls != 0 {
				t.Fatalf("operation calls = %d, want zero", calls)
			}
			if models.byIDCalls != 0 || models.correlationCalls != 1 {
				t.Fatalf("byID/correlation calls = %d/%d", models.byIDCalls, models.correlationCalls)
			}
		})
	}
}

func TestAddAttachmentAndReadMissingIDReturnNotFoundWithoutExecuting(t *testing.T) {
	tests := []struct {
		name    string
		invoke  func(*commands.Service, uuid.UUID) (commands.Result, error)
		opCalls func(*fakeOperations) int
	}{
		{
			name: "add attachment",
			invoke: func(service *commands.Service, id uuid.UUID) (commands.Result, error) {
				return service.AddAttachment(context.Background(), commands.AddAttachmentCommand{CorrelationToken: uuid.New(), MessageID: id, AttachmentID: uuid.New(), Role: "@BE"})
			},
			opCalls: func(operations *fakeOperations) int { return operations.addCalls },
		},
		{
			name: "read",
			invoke: func(service *commands.Service, id uuid.UUID) (commands.Result, error) {
				return service.Read(context.Background(), commands.ReadMessageCommand{CorrelationToken: uuid.New(), MessageID: id, Addressee: "@DO"})
			},
			opCalls: func(operations *fakeOperations) int { return operations.readCalls },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			id := uuid.New()
			models := &fakeModels{byID: map[uuid.UUID][]*messages.AnemicModel{}}
			operations := &fakeOperations{}
			got, err := test.invoke(newCommandService(t, models, operations), id)
			if err != nil {
				t.Fatalf("missing command error = %v", err)
			}
			if got.Success || !got.IsNotFound() || got.MessageID != uuid.Nil || len(got.Reasons) != 1 {
				t.Fatalf("missing result = %#v", got)
			}
			if calls := test.opCalls(operations); calls != 0 {
				t.Fatalf("operation calls = %d, want zero", calls)
			}
		})
	}
}

func TestDomainStatusesAndReasonsArePreserved(t *testing.T) {
	id := uuid.New()
	model := messages.NewDefaultAnemicModel(id)
	models := &fakeModels{byID: map[uuid.UUID][]*messages.AnemicModel{id: {model}}}
	operations := &fakeOperations{
		add: func(_ context.Context, gotID uuid.UUID, command characteristics.CommandToAggregate, attachmentID uuid.UUID) (*result.AggregateResult, error) {
			if gotID != id || attachmentID == uuid.Nil || command.CommandName() != messages.CommandAddAttachment || command.SubjectName() != "@BE" {
				t.Fatalf("AddAttachment input/metadata = %s, %s, %q, %q", gotID, attachmentID, command.CommandName(), command.SubjectName())
			}
			return aggregateResult(id, result.WithWarnings, []string{"version corrected", "second warning"}), nil
		},
		read: func(_ context.Context, gotID uuid.UUID, command characteristics.CommandToAggregate, addressee string) (*result.AggregateResult, error) {
			if gotID != id || addressee != "ALL" || command.CommandName() != messages.CommandReadMessage || command.SubjectName() != "ALL" {
				t.Fatalf("ReadMessage input/metadata = %s, %q, %q, %q", gotID, addressee, command.CommandName(), command.SubjectName())
			}
			return aggregateResult(id, result.Exception, []string{"one concrete addressee is required"}), nil
		},
	}
	service := newCommandService(t, models, operations)
	warnings, err := service.AddAttachment(context.Background(), commands.AddAttachmentCommand{CorrelationToken: uuid.New(), MessageID: id, AttachmentID: uuid.New(), Role: "@BE"})
	if err != nil || !warnings.Success || warnings.IsNotFound() || warnings.MessageID != id || !reflect.DeepEqual(warnings.Reasons, []string{"version corrected", "second warning"}) {
		t.Fatalf("WithWarnings result = %#v, %v", warnings, err)
	}
	rejected, err := service.Read(context.Background(), commands.ReadMessageCommand{CorrelationToken: uuid.New(), MessageID: id, Addressee: "ALL"})
	if err != nil || rejected.Success || rejected.IsNotFound() || rejected.MessageID != uuid.Nil || !reflect.DeepEqual(rejected.Reasons, []string{"one concrete addressee is required"}) {
		t.Fatalf("Exception result = %#v, %v", rejected, err)
	}
}

func TestInfrastructureErrorRechecksTokenWithoutCancellation(t *testing.T) {
	token := uuid.New()
	originalID := uuid.New()
	original := messages.NewDefaultAnemicModel(originalID)
	publishErr := errors.New("projection failed after append")
	ctx, cancel := context.WithCancel(context.Background())
	models := &fakeModels{correlationAnswers: []correlationAnswer{{}, {model: original}}}
	models.correlationCheck = func(ctx context.Context, call int) {
		if call == 2 && ctx.Err() != nil {
			t.Fatalf("post-error correlation recheck retained cancellation: %v", ctx.Err())
		}
	}
	operations := &fakeOperations{send: func(_ context.Context, id uuid.UUID, _ characteristics.CommandToAggregate, _ persistence.SendMessageInput) (*result.AggregateResult, error) {
		cancel()
		return nil, publishErr
	}}
	got, err := newCommandService(t, models, operations).Send(ctx, commands.SendMessageCommand{CorrelationToken: token, Product: "Chat", Role: "@BE", To: "@DO", Text: "committed"})
	if err != nil || !got.Success || got.MessageID != originalID {
		t.Fatalf("post-completion recheck result = %#v, %v; want original success", got, err)
	}
	if models.correlationCalls != 2 || operations.sendCalls != 1 {
		t.Fatalf("correlation/send calls = %d/%d", models.correlationCalls, operations.sendCalls)
	}
}

func TestInfrastructureErrorPropagatesWhenCorrelationRecheckFindsNoEvent(t *testing.T) {
	publishErr := errors.New("durable store unavailable")
	models := &fakeModels{correlationAnswers: []correlationAnswer{{}, {err: &commandpostgres.AggregateNotFoundError{CorrelationToken: uuid.New()}}}}
	operations := &fakeOperations{send: func(context.Context, uuid.UUID, characteristics.CommandToAggregate, persistence.SendMessageInput) (*result.AggregateResult, error) {
		return nil, publishErr
	}}
	got, err := newCommandService(t, models, operations).Send(context.Background(), commands.SendMessageCommand{CorrelationToken: uuid.New(), Product: "Chat", Role: "@BE", To: "@DO", Text: "not committed"})
	if !errors.Is(err, publishErr) {
		t.Fatalf("Send() error = %v, want original infrastructure error", err)
	}
	if got.Success || got.IsNotFound() {
		t.Fatalf("infrastructure error was converted to domain result: %#v", got)
	}
	if models.correlationCalls != 2 {
		t.Fatalf("correlation calls = %d, want initial lookup plus recheck", models.correlationCalls)
	}
}

func TestInitialCorrelationInfrastructureErrorIsNotTreatedAsMissing(t *testing.T) {
	lookupErr := errors.New("event store unavailable")
	models := &fakeModels{correlationAnswers: []correlationAnswer{{err: lookupErr}}}
	operations := &fakeOperations{}
	got, err := newCommandService(t, models, operations).Send(context.Background(), commands.SendMessageCommand{CorrelationToken: uuid.New(), Product: "Chat", Role: "@BE", To: "@DO", Text: "text"})
	if !errors.Is(err, lookupErr) || got.Success || operations.sendCalls != 0 || models.correlationCalls != 1 {
		t.Fatalf("initial lookup result/error/calls = %#v, %v, %d, %d", got, err, operations.sendCalls, models.correlationCalls)
	}
}

func TestNilCorrelationTokenIsRejectedBeforeInfrastructure(t *testing.T) {
	models := &fakeModels{}
	operations := &fakeOperations{}
	service := newCommandService(t, models, operations)
	commandsToRun := []func() (commands.Result, error){
		func() (commands.Result, error) {
			return service.Send(context.Background(), commands.SendMessageCommand{Product: "Chat", Role: "@BE", To: "@DO", Text: "text"})
		},
		func() (commands.Result, error) {
			return service.AddAttachment(context.Background(), commands.AddAttachmentCommand{MessageID: uuid.New(), AttachmentID: uuid.New(), Role: "@BE"})
		},
		func() (commands.Result, error) {
			return service.Read(context.Background(), commands.ReadMessageCommand{MessageID: uuid.New(), Addressee: "@DO"})
		},
	}
	for index, invoke := range commandsToRun {
		got, err := invoke()
		if err != nil || got.Success || got.IsNotFound() || len(got.Reasons) == 0 {
			t.Errorf("Nil-token command %d result = %#v, %v", index, got, err)
		}
	}
	if models.correlationCalls != 0 || models.byIDCalls != 0 || operations.sendCalls+operations.addCalls+operations.readCalls != 0 {
		t.Fatal("Nil-token command reached repositories or operations")
	}
}

func newCommandService(t *testing.T, models *fakeModels, operations *fakeOperations) *commands.Service {
	t.Helper()
	service, err := commands.NewService(models, operations)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service
}

func aggregateResult(id uuid.UUID, status result.DomainOperationResult, reasons []string) *result.AggregateResult {
	model := messages.NewDefaultAnemicModel(id)
	return &result.AggregateResult{
		OperationData: result.NewOperationData(model, model),
		ResultStatus:  status,
		Reasons:       reasons,
	}
}
