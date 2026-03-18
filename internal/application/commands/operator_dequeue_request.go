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

// OperatorDequeueRequestCommand — команда: оператор взял обращение.
type OperatorDequeueRequestCommand struct {
	AggregateID   uuid.UUID `json:"-"`
	OperatorLogin string    `json:"operatorLogin"`
}

// OperatorDequeueRequestHandler обрабатывает команду.
type OperatorDequeueRequestHandler struct {
	provider *domainservices.AggregateProvider
}

func NewOperatorDequeueRequestHandler(provider *domainservices.AggregateProvider) *OperatorDequeueRequestHandler {
	return &OperatorDequeueRequestHandler{provider: provider}
}

func (h *OperatorDequeueRequestHandler) Handle(ctx context.Context, cmd OperatorDequeueRequestCommand) application.ChatOperationResult {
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
			Login: cmd.OperatorLogin,
			Type:  int(domain.UserTypeOperator),
		},
	}

	model := domain.NewChatAnemicModel(
		cmd.AggregateID, 0, uuid.New(),
		domain.OpOperatorDequeueRequest,
		domain.OpOperatorDequeueRequest,
		vos,
	)

	command := events.NewCommandToAggregate(
		model.CorrelationToken(),
		domain.OpOperatorDequeueRequest,
		domain.OpOperatorDequeueRequest,
		time.Now().UTC().UnixMilli(),
	)

	aggResult, err := notifier.Execute(ctx, domain.OpOperatorDequeueRequest, model, command)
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
