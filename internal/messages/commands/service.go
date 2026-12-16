package commands

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
	"github.com/Ekstrem/Chat.Go/internal/messages/persistence"
)

const correlationTokenRequired = "correlationToken: обязателен и не может быть пустым"

// SendMessageCommand is the application input for POST /messages/send.
type SendMessageCommand struct {
	CorrelationToken uuid.UUID
	Product          string
	Role             string
	To               string
	Text             string
	Attachments      []uuid.UUID
	ReplyTo          *uuid.UUID
	ExtendedFields   map[string]string
}

// AddAttachmentCommand is the application input for a message attachment.
type AddAttachmentCommand struct {
	CorrelationToken uuid.UUID
	MessageID        uuid.UUID
	AttachmentID     uuid.UUID
	Role             string
}

// ReadMessageCommand is the application input for a concrete read receipt.
type ReadMessageCommand struct {
	CorrelationToken uuid.UUID
	MessageID        uuid.UUID
	Addressee        string
}

// ModelRepository is the existing rehydrating model read port used for command
// idempotency and missing-ID checks. It is not a query/read-model service.
type ModelRepository interface {
	GetByID(ctx context.Context, id uuid.UUID) ([]*messages.AnemicModel, error)
	GetByCorrelationToken(ctx context.Context, correlationToken uuid.UUID) (*messages.AnemicModel, error)
}

// Operations is implemented by persistence.AggregateOperations.
type Operations interface {
	SendMessage(ctx context.Context, id uuid.UUID, command characteristics.CommandToAggregate, input persistence.SendMessageInput) (*result.AggregateResult, error)
	AddAttachment(ctx context.Context, id uuid.UUID, command characteristics.CommandToAggregate, attachmentID uuid.UUID) (*result.AggregateResult, error)
	ReadMessage(ctx context.Context, id uuid.UUID, command characteristics.CommandToAggregate, addressee string) (*result.AggregateResult, error)
}

// Service composes model lookup with the existing AggregateOperations executor.
type Service struct {
	models     ModelRepository
	operations Operations
	now        func() time.Time
	newID      func() uuid.UUID
}

// NewService validates dependencies without performing I/O.
func NewService(models ModelRepository, operations Operations) (*Service, error) {
	if isNilDependency(models) {
		return nil, errors.New("messages commands: model repository is nil")
	}
	if isNilDependency(operations) {
		return nil, errors.New("messages commands: aggregate operations are nil")
	}
	return &Service{
		models: models, operations: operations,
		now:   func() time.Time { return time.Now().UTC() },
		newID: uuid.New,
	}, nil
}

// Send executes SendMessage with an application-generated, non-Nil aggregate ID.
// The domain still performs its own monotonic version correction when needed.
func (s *Service) Send(ctx context.Context, request SendMessageCommand) (Result, error) {
	if request.CorrelationToken == uuid.Nil {
		return NewFailure([]string{correlationTokenRequired}), nil
	}
	if ctx == nil {
		return Result{}, errors.New("messages commands: context is nil")
	}
	existing, err := s.findByToken(ctx, request.CorrelationToken)
	if err != nil {
		return Result{}, err
	}
	if existing != nil {
		return NewSuccess(existing.ID(), nil), nil
	}

	id := s.newID()
	if id == uuid.Nil {
		return s.recheckAfterError(ctx, request.CorrelationToken, errors.New("messages commands: generated message ID is Nil"))
	}
	command := events.NewCommandToAggregate(request.CorrelationToken, messages.CommandSendMessage, request.Role, s.now().UTC().UnixMilli())
	operation, err := s.operations.SendMessage(ctx, id, command, persistence.SendMessageInput{
		Product: request.Product, Role: request.Role, To: request.To, Text: request.Text,
		Attachments: nonNilUUIDs(request.Attachments), ReplyTo: cloneUUID(request.ReplyTo),
		ExtendedFields: nonNilFields(request.ExtendedFields),
	})
	if err != nil {
		return s.recheckAfterError(ctx, request.CorrelationToken, err)
	}
	return s.mapOperation(ctx, request.CorrelationToken, operation, id, true)
}

// AddAttachment executes only for an existing message. A missing stream is a
// domain 404 result, while lookup and publish failures remain errors.
func (s *Service) AddAttachment(ctx context.Context, request AddAttachmentCommand) (Result, error) {
	if request.CorrelationToken == uuid.Nil {
		return NewFailure([]string{correlationTokenRequired}), nil
	}
	if ctx == nil {
		return Result{}, errors.New("messages commands: context is nil")
	}
	existing, err := s.findByToken(ctx, request.CorrelationToken)
	if err != nil {
		return Result{}, err
	}
	if existing != nil {
		return NewSuccess(existing.ID(), nil), nil
	}
	if result, stop, err := s.requireMessage(ctx, request.CorrelationToken, request.MessageID); stop {
		return result, err
	}
	command := events.NewCommandToAggregate(request.CorrelationToken, messages.CommandAddAttachment, request.Role, s.now().UTC().UnixMilli())
	operation, err := s.operations.AddAttachment(ctx, request.MessageID, command, request.AttachmentID)
	if err != nil {
		return s.recheckAfterError(ctx, request.CorrelationToken, err)
	}
	return s.mapOperation(ctx, request.CorrelationToken, operation, request.MessageID, false)
}

// Read executes ReadMessage with the concrete addressee as command subject.
func (s *Service) Read(ctx context.Context, request ReadMessageCommand) (Result, error) {
	if request.CorrelationToken == uuid.Nil {
		return NewFailure([]string{correlationTokenRequired}), nil
	}
	if ctx == nil {
		return Result{}, errors.New("messages commands: context is nil")
	}
	existing, err := s.findByToken(ctx, request.CorrelationToken)
	if err != nil {
		return Result{}, err
	}
	if existing != nil {
		return NewSuccess(existing.ID(), nil), nil
	}
	if result, stop, err := s.requireMessage(ctx, request.CorrelationToken, request.MessageID); stop {
		return result, err
	}
	command := events.NewCommandToAggregate(request.CorrelationToken, messages.CommandReadMessage, request.Addressee, s.now().UTC().UnixMilli())
	operation, err := s.operations.ReadMessage(ctx, request.MessageID, command, request.Addressee)
	if err != nil {
		return s.recheckAfterError(ctx, request.CorrelationToken, err)
	}
	return s.mapOperation(ctx, request.CorrelationToken, operation, request.MessageID, false)
}

func (s *Service) requireMessage(ctx context.Context, token, id uuid.UUID) (Result, bool, error) {
	stream, err := s.models.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, commandpostgres.ErrAggregateNotFound) {
			return NewNotFound(notFoundReason(id)), true, nil
		}
		recovered, recoveryErr := s.recheckAfterError(ctx, token, fmt.Errorf("messages commands: load message %s: %w", id, err))
		return recovered, true, recoveryErr
	}
	if len(stream) == 0 {
		return NewNotFound(notFoundReason(id)), true, nil
	}
	return Result{}, false, nil
}

func (s *Service) mapOperation(ctx context.Context, token uuid.UUID, operation *result.AggregateResult, requestedID uuid.UUID, useResultID bool) (Result, error) {
	if operation == nil {
		return s.recheckAfterError(ctx, token, errors.New("messages commands: aggregate operation returned nil result"))
	}
	switch operation.Result() {
	case result.Success, result.WithWarnings:
		messageID := requestedID
		if useResultID {
			if operation.OperationData == nil || operation.OperationData.Model == nil {
				return s.recheckAfterError(ctx, token, errors.New("messages commands: successful SendMessage has no resulting model"))
			}
			messageID = operation.OperationData.Model.ID()
			if messageID == uuid.Nil {
				return s.recheckAfterError(ctx, token, errors.New("messages commands: successful SendMessage returned Nil ID"))
			}
		}
		return NewSuccess(messageID, operation.Reasons), nil
	case result.Exception:
		return NewFailure(operation.Reasons), nil
	default:
		return s.recheckAfterError(ctx, token, fmt.Errorf("messages commands: unsupported domain result %d", operation.Result()))
	}
}

func (s *Service) findByToken(ctx context.Context, token uuid.UUID) (*messages.AnemicModel, error) {
	model, err := s.models.GetByCorrelationToken(ctx, token)
	if err != nil {
		if errors.Is(err, commandpostgres.ErrAggregateNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("messages commands: find correlation token %s: %w", token, err)
	}
	return model, nil
}

func (s *Service) recheckAfterError(ctx context.Context, token uuid.UUID, operationErr error) (Result, error) {
	recheckCtx := context.WithoutCancel(ctx)
	existing, recheckErr := s.findByToken(recheckCtx, token)
	if recheckErr == nil && existing != nil {
		return NewSuccess(existing.ID(), nil), nil
	}
	if recheckErr != nil {
		return Result{}, fmt.Errorf("%w; correlation recheck failed: %v", operationErr, recheckErr)
	}
	return Result{}, operationErr
}

func notFoundReason(id uuid.UUID) string {
	return fmt.Sprintf("messageId: сообщение %s не найдено", id)
}

func nonNilUUIDs(items []uuid.UUID) []uuid.UUID {
	if items == nil {
		return make([]uuid.UUID, 0)
	}
	return append([]uuid.UUID(nil), items...)
}

func nonNilFields(items map[string]string) map[string]string {
	if items == nil {
		return make(map[string]string)
	}
	copy := make(map[string]string, len(items))
	for key, value := range items {
		copy[key] = value
	}
	return copy
}

func cloneUUID(id *uuid.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	copy := *id
	return &copy
}

func isNilDependency(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
