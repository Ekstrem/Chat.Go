package commands

import (
	"context"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/application"
	"github.com/Ekstrem/Chat.Go/internal/domain"
	"github.com/Ekstrem/Chat.Go/internal/domainservices"
)

// SubscriberRequestQuestionCommand — команда: абонент задал вопрос.
type SubscriberRequestQuestionCommand struct {
	UserID      uuid.UUID `json:"userId"`
	SessionID   int       `json:"sessionId"`
	Login       string    `json:"login"`
	MessageText string    `json:"messageText"`
	Platform    string    `json:"platform"`
	Application string    `json:"application"`
}

// SubscriberRequestQuestionHandler обрабатывает команду.
type SubscriberRequestQuestionHandler struct {
	provider *domainservices.AggregateProvider
}

// NewSubscriberRequestQuestionHandler создаёт обработчик.
func NewSubscriberRequestQuestionHandler(provider *domainservices.AggregateProvider) *SubscriberRequestQuestionHandler {
	return &SubscriberRequestQuestionHandler{provider: provider}
}

// Handle выполняет команду.
func (h *SubscriberRequestQuestionHandler) Handle(ctx context.Context, cmd SubscriberRequestQuestionCommand) application.ChatOperationResult {
	aggregateID := uuid.New()
	notifier, err := h.provider.GetAggregate(ctx, aggregateID)
	if err != nil {
		return application.ChatOperationResult{
			AggregateID: aggregateID,
			Result:      "Exception",
			Reasons:     []string{err.Error()},
			IsSuccess:   false,
		}
	}

	platform := parsePlatform(cmd.Platform)
	appType := parseApplicationType(cmd.Application)

	vos := map[string]any{
		domain.VoRoot: domain.ChatRoot{
			UserId:    cmd.UserID,
			SessionId: cmd.SessionID,
		},
		domain.VoActor: domain.ChatActor{
			Login: cmd.Login,
			Type:  int(domain.UserTypeClient),
		},
		domain.VoMessage: domain.ChatMessage{
			Type:        int(domain.MessageTypeText),
			Text:        cmd.MessageText,
			Platform:    int(platform),
			Application: int(appType),
			ContentId:   uuid.Nil,
		},
	}

	model := domain.NewChatAnemicModel(
		aggregateID, 0, uuid.New(),
		domain.OpSubscriberRequestQuestion,
		domain.OpSubscriberRequestQuestion,
		vos,
	)

	command := events.NewCommandToAggregate(
		model.CorrelationToken(),
		domain.OpSubscriberRequestQuestion,
		domain.OpSubscriberRequestQuestion,
		time.Now().UTC().UnixMilli(),
	)

	aggResult, err := notifier.Execute(ctx, domain.OpSubscriberRequestQuestion, model, command)
	if err != nil {
		return application.ChatOperationResult{
			AggregateID: aggregateID,
			Result:      "Exception",
			Reasons:     []string{err.Error()},
			IsSuccess:   false,
		}
	}

	return toOperationResult(aggregateID, aggResult)
}

func toOperationResult(id uuid.UUID, r *result.AggregateResult) application.ChatOperationResult {
	resultStr := "Success"
	switch r.ResultStatus {
	case result.Exception:
		resultStr = "Exception"
	case result.WithWarnings:
		resultStr = "WithWarnings"
	}

	version := int64(0)
	if r.OperationData != nil && r.OperationData.Model != nil {
		version = r.OperationData.Model.Version()
	}

	return application.ChatOperationResult{
		AggregateID: id,
		Version:     version,
		Result:      resultStr,
		Reasons:     r.Reasons,
		IsSuccess:   r.ResultStatus == result.Success,
	}
}

func parsePlatform(s string) domain.Platform {
	switch s {
	case "Linux":
		return domain.PlatformLinux
	case "Android":
		return domain.PlatformAndroid
	default:
		return domain.PlatformWindows
	}
}

func parseApplicationType(s string) domain.ApplicationType {
	switch s {
	case "Application":
		return domain.ApplicationTypeApp
	case "IncomingCall":
		return domain.ApplicationTypeIncomingCall
	default:
		return domain.ApplicationTypeSite
	}
}
