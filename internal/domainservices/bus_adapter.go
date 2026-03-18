package domainservices

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"

	cmdrepo "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
)

// BusAdapter наблюдает за результатами операций агрегата,
// сохраняет события в Event Store и публикует в EventBus.
type BusAdapter struct {
	eventBus   events.EventBusProducer
	eventStore cmdrepo.EventStoreRepository
	logger     *slog.Logger
}

// NewBusAdapter создаёт BusAdapter.
func NewBusAdapter(eventBus events.EventBusProducer, eventStore cmdrepo.EventStoreRepository, logger *slog.Logger) *BusAdapter {
	return &BusAdapter{
		eventBus:   eventBus,
		eventStore: eventStore,
		logger:     logger,
	}
}

// OnResult обрабатывает результат бизнес-операции:
// 1. Создаёт DomainEvent
// 2. Сохраняет в Event Store
// 3. Публикует в EventBus
func (a *BusAdapter) OnResult(ctx context.Context, aggResult *result.AggregateResult) error {
	domainEvent := events.NewDomainEventFromResult(aggResult)

	changedVOsJSON, err := json.Marshal(domainEvent.ChangedValueObjects)
	if err != nil {
		changedVOsJSON = []byte("{}")
	}

	a.logger.Info("DE!",
		"commandVersion", domainEvent.Ver,
		"changedVOs", string(changedVOsJSON),
	)

	entry := &cmdrepo.DomainEventEntry{
		ID:                      domainEvent.AggregateID,
		Version:                 domainEvent.Ver,
		CorrelationToken:        domainEvent.CorrelationToken(),
		BoundedContext:          domainEvent.BoundedContextName,
		CommandName:             domainEvent.Command.CommandName(),
		SubjectName:             domainEvent.Command.SubjectName(),
		ChangedValueObjectsJSON: string(changedVOsJSON),
		Result:                  fmt.Sprintf("%d", domainEvent.ResultStatus),
		CreatedAt:               time.Now().UTC(),
	}

	if err := a.eventStore.SaveEvent(ctx, entry); err != nil {
		return fmt.Errorf("save event to store: %w", err)
	}

	if err := a.eventBus.Publish(ctx, domainEvent); err != nil {
		return fmt.Errorf("publish event to bus: %w", err)
	}

	return nil
}
