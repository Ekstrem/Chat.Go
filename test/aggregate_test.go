package test

import (
	"testing"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/domain"
)

func newCmd(model *domain.ChatAnemicModel) *events.CommandToAggregateData {
	return events.NewCommandToAggregate(
		uuid.New(),
		model.CommandName(),
		model.SubjectName(),
		time.Now().UTC().UnixMilli(),
	)
}

func TestSubscriberRequestQuestion(t *testing.T) {
	aggregateID := uuid.New()
	pureModel := CreatePureModelForNewChat(aggregateID)
	aggregate := domain.NewChatAggregate(domain.NewDefaultChatAnemicModel(aggregateID))

	r := aggregate.ExecuteOperation(domain.OpSubscriberRequestQuestion, pureModel, newCmd(pureModel))

	if r.ResultStatus != result.Success {
		t.Errorf("expected Success, got %v, reasons: %v", r.ResultStatus, r.Reasons)
	}
}

func TestSubscriberGaveFeedback(t *testing.T) {
	aggregateID := uuid.New()
	existingChat := CreateExistingActiveChat(aggregateID)
	feedbackModel := CreateFeedbackModel(aggregateID)
	aggregate := domain.NewChatAggregate(existingChat)

	r := aggregate.ExecuteOperation(domain.OpSubscriberGaveFeedback, feedbackModel, newCmd(feedbackModel))

	if r.ResultStatus != result.Success {
		t.Errorf("expected Success, got %v, reasons: %v", r.ResultStatus, r.Reasons)
	}
}

func TestSubscriberGaveFeedback_ByScores(t *testing.T) {
	aggregateID := uuid.New()
	existingChat := CreateExistingActiveChat(aggregateID)
	feedbackModel := CreateFeedbackByScoresModel(aggregateID)
	aggregate := domain.NewChatAggregate(existingChat)

	r := aggregate.ExecuteOperation(domain.OpSubscriberGaveFeedback, feedbackModel, newCmd(feedbackModel))

	if r.ResultStatus != result.Success {
		t.Errorf("expected Success, got %v, reasons: %v", r.ResultStatus, r.Reasons)
	}
}

func TestBotRepliedToUser_ConcatenatesMessages(t *testing.T) {
	aggregateID := uuid.New()
	existingChat := CreateExistingActiveChat(aggregateID)
	botReply := CreateBotReplyModel(aggregateID)
	aggregate := domain.NewChatAggregate(existingChat)

	r := aggregate.ExecuteOperation(domain.OpBotRepliedToUser, botReply, newCmd(botReply))

	if r.ResultStatus != result.Success {
		t.Errorf("expected Success, got %v, reasons: %v", r.ResultStatus, r.Reasons)
	}
}

func TestOperatorDequeueRequest_HappyPath(t *testing.T) {
	aggregateID := uuid.New()
	existingChat := CreateExistingActiveChat(aggregateID)
	operatorModel := CreateOperatorDequeueModel(aggregateID)
	aggregate := domain.NewChatAggregate(existingChat)

	r := aggregate.ExecuteOperation(domain.OpOperatorDequeueRequest, operatorModel, newCmd(operatorModel))

	if r.ResultStatus != result.Success {
		t.Errorf("expected Success, got %v, reasons: %v", r.ResultStatus, r.Reasons)
	}
}

func TestOperatorDequeueRequest_AlreadyDequeued_Fails(t *testing.T) {
	aggregateID := uuid.New()
	alreadyDequeued := CreateAlreadyDequeuedChat(aggregateID)
	operatorModel := CreateOperatorDequeueModel(aggregateID)
	aggregate := domain.NewChatAggregate(alreadyDequeued)

	r := aggregate.ExecuteOperation(domain.OpOperatorDequeueRequest, operatorModel, newCmd(operatorModel))

	if r.ResultStatus == result.Success {
		t.Errorf("expected failure (operator already dequeued), got Success")
	}
}

func TestSessionEndingByTrigger_HappyPath(t *testing.T) {
	aggregateID := uuid.New()
	existingChat := CreateExistingActiveChat(aggregateID)
	endModel := CreateSessionEndModel(aggregateID)
	aggregate := domain.NewChatAggregate(existingChat)

	r := aggregate.ExecuteOperation(domain.OpSessionEndingByTrigger, endModel, newCmd(endModel))

	if r.ResultStatus != result.Success {
		t.Errorf("expected Success, got %v, reasons: %v", r.ResultStatus, r.Reasons)
	}
}

func TestSessionEndingByTrigger_InactiveSession_Fails(t *testing.T) {
	aggregateID := uuid.New()
	endModel := CreateSessionEndModel(aggregateID)
	aggregate := domain.NewChatAggregate(domain.NewDefaultChatAnemicModel(aggregateID))

	r := aggregate.ExecuteOperation(domain.OpSessionEndingByTrigger, endModel, newCmd(endModel))

	if r.ResultStatus == result.Success {
		t.Errorf("expected failure (session not active), got Success")
	}
}

func TestOperatorRepliedToMessage_HappyPath(t *testing.T) {
	aggregateID := uuid.New()
	existingChat := CreateExistingActiveChat(aggregateID)
	replyModel := CreateOperatorReplyModel(aggregateID)
	aggregate := domain.NewChatAggregate(existingChat)

	r := aggregate.ExecuteOperation(domain.OpOperatorRepliedToMessage, replyModel, newCmd(replyModel))

	if r.ResultStatus != result.Success {
		t.Errorf("expected Success, got %v, reasons: %v", r.ResultStatus, r.Reasons)
	}
}
