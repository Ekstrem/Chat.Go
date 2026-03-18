package queries

import (
	"context"
	"encoding/json"
	"fmt"

	cmdrepo "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/google/uuid"
)

// ChatEventDTO — DTO доменного события для ответа на запрос.
type ChatEventDTO struct {
	ID                  uuid.UUID      `json:"id"`
	Version             int64          `json:"version"`
	CorrelationToken    uuid.UUID      `json:"correlationToken"`
	BoundedContext      string         `json:"boundedContext"`
	CommandName         string         `json:"commandName"`
	SubjectName         string         `json:"subjectName"`
	ChangedValueObjects map[string]any `json:"changedValueObjects"`
	Result              string         `json:"result"`
	CreatedAt           string         `json:"createdAt"`
}

// GetChatByIdHandler обрабатывает запрос на получение чата по ID.
type GetChatByIdHandler struct {
	eventStore cmdrepo.EventStoreRepository
}

func NewGetChatByIdHandler(eventStore cmdrepo.EventStoreRepository) *GetChatByIdHandler {
	return &GetChatByIdHandler{eventStore: eventStore}
}

func (h *GetChatByIdHandler) Handle(ctx context.Context, aggregateID uuid.UUID) ([]ChatEventDTO, error) {
	entries, err := h.eventStore.GetByID(ctx, aggregateID)
	if err != nil {
		return nil, fmt.Errorf("get events for aggregate %s: %w", aggregateID, err)
	}

	dtos := make([]ChatEventDTO, 0, len(entries))
	for _, entry := range entries {
		var changedVOs map[string]any
		if err := json.Unmarshal([]byte(entry.ChangedValueObjectsJSON), &changedVOs); err != nil {
			changedVOs = map[string]any{}
		}

		dtos = append(dtos, ChatEventDTO{
			ID:                  entry.ID,
			Version:             entry.Version,
			CorrelationToken:    entry.CorrelationToken,
			BoundedContext:      entry.BoundedContext,
			CommandName:         entry.CommandName,
			SubjectName:         entry.SubjectName,
			ChangedValueObjects: changedVOs,
			Result:              entry.Result,
			CreatedAt:           entry.CreatedAt.Format("2006-01-02T15:04:05Z"),
		})
	}

	return dtos, nil
}
