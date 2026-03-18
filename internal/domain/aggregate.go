package domain

import (
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/invariants"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/domain/specifications"
)

// ChatScope реализует BoundedContextScope для агрегата Chat.
type ChatScope struct {
	currentModel tacticalpatterns.AnemicModel
}

// NewChatScope создаёт область агрегата Chat.
func NewChatScope(currentModel tacticalpatterns.AnemicModel) *ChatScope {
	return &ChatScope{currentModel: currentModel}
}

// GetOperations возвращает бизнес-операции агрегата.
func (s *ChatScope) GetOperations() map[string]tacticalpatterns.AggregateBusinessOperation {
	return map[string]tacticalpatterns.AggregateBusinessOperation{
		OpSubscriberRequestQuestion: &subscriberRequestQuestionOp{scope: s},
		OpBotRepliedToUser:          &genericChatOp{scope: s, opName: OpBotRepliedToUser},
		OpOperatorDequeueRequest:    &operatorDequeueRequestOp{scope: s},
		OpOperatorRepliedToMessage:  &genericChatOp{scope: s, opName: OpOperatorRepliedToMessage},
		OpOperatorClarifiedQuestion: &genericChatOp{scope: s, opName: OpOperatorClarifiedQuestion},
		OpSubscriberGaveFeedback:    &genericChatOp{scope: s, opName: OpSubscriberGaveFeedback},
		OpSubscriberDownloadMedia:   &genericChatOp{scope: s, opName: OpSubscriberDownloadMedia},
		OpOperatorDownloadMedia:     &genericChatOp{scope: s, opName: OpOperatorDownloadMedia},
		OpSessionEndingByTrigger:    &sessionEndingByTriggerOp{scope: s},
	}
}

// GetValidators возвращает валидаторы.
func (s *ChatScope) GetValidators() []tacticalpatterns.Validator {
	return nil
}

// CurrentModel возвращает текущую модель агрегата.
func (s *ChatScope) CurrentModel() tacticalpatterns.AnemicModel {
	return s.currentModel
}

// --- ChatAggregate — фасад над бизнес-операциями ---

// ChatAggregate — агрегат Chat с бизнес-операциями.
type ChatAggregate struct {
	aggregate *tacticalpatterns.Aggregate
	scope     *ChatScope
}

// NewChatAggregate создаёт агрегат Chat.
func NewChatAggregate(currentModel tacticalpatterns.AnemicModel) *ChatAggregate {
	scope := NewChatScope(currentModel)
	agg := tacticalpatterns.NewAggregate(scope)
	return &ChatAggregate{aggregate: agg, scope: scope}
}

// ExecuteOperation выполняет именованную операцию.
func (a *ChatAggregate) ExecuteOperation(opName string, incomingModel tacticalpatterns.AnemicModel, cmd *events.CommandToAggregateData) *result.AggregateResult {
	op, ok := a.aggregate.Operations[opName]
	if !ok {
		return result.NewAggregateResultException(
			result.NewOperationData(a.scope.currentModel, incomingModel),
			ChatBoundedContext,
			[]string{"operation not found: " + opName},
		)
	}
	return op.Handle(incomingModel, cmd, a.scope)
}

// --- Business operations ---

// subscriberRequestQuestionOp — SubscriberRequestQuestion.
type subscriberRequestQuestionOp struct {
	scope *ChatScope
}

func (op *subscriberRequestQuestionOp) Handle(model tacticalpatterns.AnemicModel, cmd *events.CommandToAggregateData, scope tacticalpatterns.BoundedContextScope) *result.AggregateResult {
	opData := result.NewOperationData(op.scope.currentModel, model)

	// Validate: must be new aggregate
	spec := specifications.NewIsNewSubscriberRequest()
	validator := invariants.NewSpecificationValidator(opData, spec)
	if !validator.Result() {
		failed := validator.GetFailedValidatorsReasons()
		reasons := make([]string, 0, len(failed))
		for reason := range failed {
			reasons = append(reasons, reason)
		}
		return result.NewAggregateResultException(opData, ChatBoundedContext, reasons)
	}

	return result.NewAggregateResultSuccess(opData, ChatBoundedContext)
}

// operatorDequeueRequestOp — OperatorDequeueRequest.
type operatorDequeueRequestOp struct {
	scope *ChatScope
}

func (op *operatorDequeueRequestOp) Handle(model tacticalpatterns.AnemicModel, cmd *events.CommandToAggregateData, scope tacticalpatterns.BoundedContextScope) *result.AggregateResult {
	opData := result.NewOperationData(op.scope.currentModel, model)

	// Validate: session must be active and not already dequeued
	activeSpec := specifications.NewIsSessionActive()
	dequeueSpec := specifications.NewIsNotAlreadyDequeued()
	validator := invariants.NewSpecificationValidator(opData, activeSpec, dequeueSpec)
	if !validator.Result() {
		failed := validator.GetFailedValidatorsReasons()
		reasons := make([]string, 0, len(failed))
		for reason := range failed {
			reasons = append(reasons, reason)
		}
		return result.NewAggregateResultException(opData, ChatBoundedContext, reasons)
	}

	return result.NewAggregateResultSuccess(opData, ChatBoundedContext)
}

// sessionEndingByTriggerOp — SessionEndingByTrigger.
type sessionEndingByTriggerOp struct {
	scope *ChatScope
}

func (op *sessionEndingByTriggerOp) Handle(model tacticalpatterns.AnemicModel, cmd *events.CommandToAggregateData, scope tacticalpatterns.BoundedContextScope) *result.AggregateResult {
	opData := result.NewOperationData(op.scope.currentModel, model)

	// Validate: session must be active
	spec := specifications.NewIsSessionActive()
	validator := invariants.NewSpecificationValidator(opData, spec)
	if !validator.Result() {
		failed := validator.GetFailedValidatorsReasons()
		reasons := make([]string, 0, len(failed))
		for reason := range failed {
			reasons = append(reasons, reason)
		}
		return result.NewAggregateResultException(opData, ChatBoundedContext, reasons)
	}

	return result.NewAggregateResultSuccess(opData, ChatBoundedContext)
}

// genericChatOp — общая операция без специфической валидации (кроме IsSessionActive).
type genericChatOp struct {
	scope  *ChatScope
	opName string
}

func (op *genericChatOp) Handle(model tacticalpatterns.AnemicModel, cmd *events.CommandToAggregateData, scope tacticalpatterns.BoundedContextScope) *result.AggregateResult {
	opData := result.NewOperationData(op.scope.currentModel, model)

	spec := specifications.NewIsSessionActive()
	validator := invariants.NewSpecificationValidator(opData, spec)
	if !validator.Result() {
		failed := validator.GetFailedValidatorsReasons()
		reasons := make([]string, 0, len(failed))
		for reason := range failed {
			reasons = append(reasons, reason)
		}
		return result.NewAggregateResultException(opData, ChatBoundedContext, reasons)
	}

	return result.NewAggregateResultSuccess(opData, ChatBoundedContext)
}

// NewCommandFromModel создаёт CommandToAggregateData из модели.
func NewCommandFromModel(model *ChatAnemicModel) *events.CommandToAggregateData {
	return events.NewCommandToAggregate(
		uuid.New(),
		model.CommandName(),
		model.SubjectName(),
		time.Now().UTC().UnixMilli(),
	)
}
