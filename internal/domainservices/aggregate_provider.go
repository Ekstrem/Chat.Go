package domainservices

import (
	"context"
	"encoding/json"
	"log/slog"

	cmdrepo "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/domain"
)

// AggregateProvider загружает агрегат Chat из Event Store.
type AggregateProvider struct {
	eventStore cmdrepo.EventStoreRepository
	busAdapter *BusAdapter
	logger     *slog.Logger
}

// NewAggregateProvider создаёт провайдер агрегата.
func NewAggregateProvider(eventStore cmdrepo.EventStoreRepository, busAdapter *BusAdapter, logger *slog.Logger) *AggregateProvider {
	return &AggregateProvider{
		eventStore: eventStore,
		busAdapter: busAdapter,
		logger:     logger,
	}
}

// GetAggregate загружает агрегат по ID из Event Store.
func (p *AggregateProvider) GetAggregate(ctx context.Context, id uuid.UUID) (*Notifier, error) {
	entries, err := p.eventStore.GetByID(ctx, id)
	if err != nil {
		p.logger.Debug("no events found for aggregate, creating default", "aggregateId", id)
		entries = nil
	}

	model := ReconstructModel(id, entries)
	aggregate := domain.NewChatAggregate(model)
	return NewNotifier(aggregate, p.busAdapter, p.logger), nil
}

// GetAggregateByVersion загружает агрегат по ID и версии.
func (p *AggregateProvider) GetAggregateByVersion(ctx context.Context, id uuid.UUID, version int64) (*Notifier, error) {
	entry, err := p.eventStore.GetByIDAndVersion(ctx, id, version)
	if err != nil {
		model := domain.NewDefaultChatAnemicModel(id)
		aggregate := domain.NewChatAggregate(model)
		return NewNotifier(aggregate, p.busAdapter, p.logger), nil
	}

	model := reconstructFromEntry(id, entry)
	aggregate := domain.NewChatAggregate(model)
	return NewNotifier(aggregate, p.busAdapter, p.logger), nil
}

// ReconstructModel воссоздаёт модель из потока событий.
func ReconstructModel(id uuid.UUID, entries []cmdrepo.DomainEventEntry) *domain.ChatAnemicModel {
	if len(entries) == 0 {
		return domain.NewDefaultChatAnemicModel(id)
	}

	last := entries[len(entries)-1]
	vos := make(map[string]any)

	// Fold all events: merge changed value objects
	for _, entry := range entries {
		var changedVOs map[string]any
		if err := json.Unmarshal([]byte(entry.ChangedValueObjectsJSON), &changedVOs); err != nil {
			continue
		}
		for k, v := range changedVOs {
			vos[k] = v
		}
	}

	return domain.NewChatAnemicModel(
		last.ID,
		last.Version,
		last.CorrelationToken,
		last.CommandName,
		last.SubjectName,
		vos,
	)
}

func reconstructFromEntry(id uuid.UUID, entry *cmdrepo.DomainEventEntry) *domain.ChatAnemicModel {
	vos := make(map[string]any)
	if entry.ChangedValueObjectsJSON != "" {
		_ = json.Unmarshal([]byte(entry.ChangedValueObjectsJSON), &vos)
	}
	return domain.NewChatAnemicModel(
		entry.ID,
		entry.Version,
		entry.CorrelationToken,
		entry.CommandName,
		entry.SubjectName,
		vos,
	)
}
