package test

import (
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/domain"
)

// --- Aggregate Builders (порт из C# AggregateBuilder) ---

// CreatePureModelForNewChat создаёт модель для новой сессии (New → SubscriberRequestQuestion).
func CreatePureModelForNewChat(id uuid.UUID) *domain.ChatAnemicModel {
	vos := map[string]any{
		domain.VoRoot: domain.ChatRoot{
			UserId:    uuid.New(),
			SessionId: 1,
		},
		domain.VoActor: domain.ChatActor{
			Login: "subscriber1",
			Type:  int(domain.UserTypeClient),
		},
		domain.VoMessage: domain.ChatMessage{
			Type:        int(domain.MessageTypeText),
			Text:        "Здравствуйте, у меня вопрос",
			Platform:    int(domain.PlatformWindows),
			Application: int(domain.ApplicationTypeSite),
			ContentId:   uuid.Nil,
		},
	}

	return domain.NewChatAnemicModel(
		id, 0, uuid.New(),
		domain.OpSubscriberRequestQuestion,
		domain.OpSubscriberRequestQuestion,
		vos,
	)
}

// CreateExistingActiveChat создаёт модель активного чата (после SubscriberRequestQuestion).
func CreateExistingActiveChat(id uuid.UUID) *domain.ChatAnemicModel {
	vos := map[string]any{
		domain.VoRoot: domain.ChatRoot{
			UserId:    uuid.New(),
			SessionId: 1,
		},
		domain.VoActor: domain.ChatActor{
			Login: "subscriber1",
			Type:  int(domain.UserTypeClient),
		},
		domain.VoMessage: domain.ChatMessage{
			Type: int(domain.MessageTypeText),
			Text: "Здравствуйте",
		},
	}

	return domain.NewChatAnemicModel(
		id, 1, uuid.New(),
		domain.OpSubscriberRequestQuestion,
		domain.OpSubscriberRequestQuestion,
		vos,
	)
}

// CreateAlreadyDequeuedChat создаёт модель чата, где оператор уже назначен.
func CreateAlreadyDequeuedChat(id uuid.UUID) *domain.ChatAnemicModel {
	vos := map[string]any{
		domain.VoRoot: domain.ChatRoot{
			UserId:    uuid.New(),
			SessionId: 1,
		},
		domain.VoActor: domain.ChatActor{
			Login: "operator1",
			Type:  int(domain.UserTypeOperator),
		},
	}

	return domain.NewChatAnemicModel(
		id, 2, uuid.New(),
		domain.OpOperatorDequeueRequest,
		domain.OpOperatorDequeueRequest,
		vos,
	)
}

// CreateBotReplyModel создаёт модель ответа бота.
func CreateBotReplyModel(id uuid.UUID) *domain.ChatAnemicModel {
	vos := map[string]any{
		domain.VoActor: domain.ChatActor{
			Login: "bot",
			Type:  int(domain.UserTypBot),
		},
		domain.VoMessage: domain.ChatMessage{
			Type: int(domain.MessageTypeText),
			Text: "Подскажите номер договора",
		},
	}

	return domain.NewChatAnemicModel(
		id, 0, uuid.New(),
		domain.OpBotRepliedToUser,
		domain.OpBotRepliedToUser,
		vos,
	)
}

// CreateFeedbackModel создаёт модель обратной связи (Free).
func CreateFeedbackModel(id uuid.UUID) *domain.ChatAnemicModel {
	vos := map[string]any{
		domain.VoFeedback: domain.ChatFeedback{
			Type:  int(domain.AnswerTypeFree),
			Value: 0,
			Text:  "Отлично, спасибо!",
		},
	}

	return domain.NewChatAnemicModel(
		id, 0, uuid.New(),
		domain.OpSubscriberGaveFeedback,
		domain.OpSubscriberGaveFeedback,
		vos,
	)
}

// CreateFeedbackByScoresModel создаёт модель обратной связи (Scores).
func CreateFeedbackByScoresModel(id uuid.UUID) *domain.ChatAnemicModel {
	vos := map[string]any{
		domain.VoFeedback: domain.ChatFeedback{
			Type:  int(domain.AnswerTypeScores),
			Value: 5,
			Text:  "",
		},
	}

	return domain.NewChatAnemicModel(
		id, 0, uuid.New(),
		domain.OpSubscriberGaveFeedback,
		domain.OpSubscriberGaveFeedback,
		vos,
	)
}

// CreateSessionEndModel создаёт модель завершения сессии.
func CreateSessionEndModel(id uuid.UUID) *domain.ChatAnemicModel {
	vos := map[string]any{
		domain.VoMessage: domain.ChatMessage{
			Type: int(domain.MessageTypeText),
			Text: "Сессия завершена",
		},
	}

	return domain.NewChatAnemicModel(
		id, 0, uuid.New(),
		domain.OpSessionEndingByTrigger,
		domain.OpSessionEndingByTrigger,
		vos,
	)
}

// --- Operator Builders ---

// CreateOperatorDequeueModel создаёт модель взятия обращения оператором.
func CreateOperatorDequeueModel(id uuid.UUID) *domain.ChatAnemicModel {
	vos := map[string]any{
		domain.VoActor: domain.ChatActor{
			Login: "operator1",
			Type:  int(domain.UserTypeOperator),
		},
	}

	return domain.NewChatAnemicModel(
		id, 0, uuid.New(),
		domain.OpOperatorDequeueRequest,
		domain.OpOperatorDequeueRequest,
		vos,
	)
}

// CreateOperatorReplyModel создаёт модель ответа оператора.
func CreateOperatorReplyModel(id uuid.UUID) *domain.ChatAnemicModel {
	vos := map[string]any{
		domain.VoActor: domain.ChatActor{
			Login: "operator1",
			Type:  int(domain.UserTypeOperator),
		},
		domain.VoMessage: domain.ChatMessage{
			Type: int(domain.MessageTypeText),
			Text: "Ваш вопрос решён",
		},
	}

	return domain.NewChatAnemicModel(
		id, 0, uuid.New(),
		domain.OpOperatorRepliedToMessage,
		domain.OpOperatorRepliedToMessage,
		vos,
	)
}
