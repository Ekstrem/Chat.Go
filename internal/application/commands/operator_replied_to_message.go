package commands

import (
	"context"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/application"
	"github.com/Ekstrem/Chat.Go/internal/domain"
	"github.com/Ekstrem/Chat.Go/internal/domainservices"
)

// OperatorRepliedToMessageCommand — команда: оператор ответил на обращение.
type OperatorRepliedToMessageCommand struct {
	AggregateID uuid.UUID `json:"-"`
	MessageText string    `json:"messageText"`
}

// OperatorRepliedToMessageHandler обрабатывает команду.
type OperatorRepliedToMessageHandler struct {
	provider *domainservices.AggregateProvider
}

func NewOperatorRepliedToMessageHandler(provider *domainservices.AggregateProvider) *OperatorRepliedToMessageHandler {
	return &OperatorRepliedToMessageHandler{provider: provider}
}

func (h *OperatorRepliedToMessageHandler) Handle(ctx context.Context, cmd OperatorRepliedToMessageCommand) application.ChatOperationResult {
	notifier, err := h.provider.GetAggregate(ctx, cmd.AggregateID)
	if err != nil {
		return application.ChatOperationResult{
			AggregateID: cmd.AggregateID,
			Result:      "Exception",
			Reasons:     []string{err.Error()},
			IsSuccess:   false,
		}
	}

	vos := map[string]any{
		domain.VoActor: domain.ChatActor{
			Login: "",
			Type:  int(domain.UserTypeOperator),
		},
		domain.VoMessage: domain.ChatMessage{
			Type: int(domain.MessageTypeText),
			Text: cmd.MessageText,
		},
	}

	model := domain.NewChatAnemicModel(
		cmd.AggregateID, 0, uuid.New(),
		domain.OpOperatorRepliedToMessage,
		domain.OpOperatorRepliedToMessage,
		vos,
	)

	command := events.NewCommandToAggregate(
		model.CorrelationToken(),
		domain.OpOperatorRepliedToMessage,
		domain.OpOperatorRepliedToMessage,
		time.Now().UTC().UnixMilli(),
	)

	aggResult, err := notifier.Execute(ctx, domain.OpOperatorRepliedToMessage, model, command)
	if err != nil {
		return application.ChatOperationResult{
			AggregateID: cmd.AggregateID,
			Result:      "Exception",
			Reasons:     []string{err.Error()},
			IsSuccess:   false,
		}
	}

	return toOperationResult(cmd.AggregateID, aggResult)
}
