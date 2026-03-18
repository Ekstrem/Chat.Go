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

// SessionEndingByTriggerCommand — команда: закрытие сессии по триггеру.
type SessionEndingByTriggerCommand struct {
	AggregateID uuid.UUID `json:"-"`
}

// SessionEndingByTriggerHandler обрабатывает команду.
type SessionEndingByTriggerHandler struct {
	provider *domainservices.AggregateProvider
}

func NewSessionEndingByTriggerHandler(provider *domainservices.AggregateProvider) *SessionEndingByTriggerHandler {
	return &SessionEndingByTriggerHandler{provider: provider}
}

func (h *SessionEndingByTriggerHandler) Handle(ctx context.Context, cmd SessionEndingByTriggerCommand) application.ChatOperationResult {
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
		domain.VoMessage: domain.ChatMessage{
			Type: int(domain.MessageTypeText),
			Text: "Сессия завершена по триггеру",
		},
	}

	model := domain.NewChatAnemicModel(
		cmd.AggregateID, 0, uuid.New(),
		domain.OpSessionEndingByTrigger,
		domain.OpSessionEndingByTrigger,
		vos,
	)

	command := events.NewCommandToAggregate(
		model.CorrelationToken(),
		domain.OpSessionEndingByTrigger,
		domain.OpSessionEndingByTrigger,
		time.Now().UTC().UnixMilli(),
	)

	aggResult, err := notifier.Execute(ctx, domain.OpSessionEndingByTrigger, model, command)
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
