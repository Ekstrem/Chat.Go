package persistence

import (
	"context"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/repository"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

// SendMessageInput contains only domain input. Command identity, subject, and
// requested resulting version remain in CommandToAggregate.
type SendMessageInput struct {
	Product        string
	Role           string
	To             string
	Text           string
	Attachments    []uuid.UUID
	ReplyTo        *uuid.UUID
	ExtendedFields map[string]string
}

// AggregateOperations exposes the three current Message operations through the
// framework AggregateExecutor. The executor reloads the acted-on model for every
// call and publishes only Success/WithWarnings; a durable publish error returns
// a nil result and a non-nil error rather than durable success.
type AggregateOperations struct {
	executor *tacticalpatterns.AggregateExecutor[*messages.AnemicModel]
}

// NewAggregateOperations composes AggregateExecutor with the caller's
// commandpostgres.AggregateModelRepository and synchronous durable PublishFunc.
func NewAggregateOperations(
	models repository.AnemicModelRepository[*messages.AnemicModel],
	publish tacticalpatterns.PublishFunc,
) (*AggregateOperations, error) {
	executor, err := tacticalpatterns.NewAggregateExecutor[*messages.AnemicModel](
		models,
		func(id uuid.UUID) *messages.AnemicModel { return messages.NewDefaultAnemicModel(id) },
		publish,
	)
	if err != nil {
		return nil, err
	}
	return &AggregateOperations{executor: executor}, nil
}

// SendMessage executes SendMessage for id. A Nil id follows the domain's
// existing behavior: the accepted result contains the generated replacement ID.
func (o *AggregateOperations) SendMessage(
	ctx context.Context,
	id uuid.UUID,
	command characteristics.CommandToAggregate,
	input SendMessageInput,
) (*result.AggregateResult, error) {
	if id == uuid.Nil {
		id = uuid.New()
	}
	return o.executor.Execute(ctx, id, func(model *messages.AnemicModel) *result.AggregateResult {
		return messages.NewAggregate(model).SendMessage(
			command,
			input.Product,
			input.Role,
			input.To,
			input.Text,
			input.Attachments,
			input.ReplyTo,
			input.ExtendedFields,
		)
	})
}

// AddAttachment executes AddAttachment against the latest replayed model.
func (o *AggregateOperations) AddAttachment(
	ctx context.Context,
	id uuid.UUID,
	command characteristics.CommandToAggregate,
	attachmentID uuid.UUID,
) (*result.AggregateResult, error) {
	return o.executor.Execute(ctx, id, func(model *messages.AnemicModel) *result.AggregateResult {
		return messages.NewAggregate(model).AddAttachment(command, attachmentID)
	})
}

// ReadMessage executes ReadMessage for one concrete recipient expression.
func (o *AggregateOperations) ReadMessage(
	ctx context.Context,
	id uuid.UUID,
	command characteristics.CommandToAggregate,
	addressee string,
) (*result.AggregateResult, error) {
	return o.executor.Execute(ctx, id, func(model *messages.AnemicModel) *result.AggregateResult {
		return messages.NewAggregate(model).ReadMessage(command, addressee)
	})
}
