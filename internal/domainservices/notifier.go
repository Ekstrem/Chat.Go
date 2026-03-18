package domainservices

import (
	"context"
	"log/slog"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"

	"github.com/Ekstrem/Chat.Go/internal/domain"
)

// Notifier — декоратор агрегата, уведомляющий BusAdapter о результатах операций.
type Notifier struct {
	aggregate  *domain.ChatAggregate
	busAdapter *BusAdapter
	logger     *slog.Logger
}

// NewNotifier создаёт Notifier.
func NewNotifier(aggregate *domain.ChatAggregate, busAdapter *BusAdapter, logger *slog.Logger) *Notifier {
	return &Notifier{
		aggregate:  aggregate,
		busAdapter: busAdapter,
		logger:     logger,
	}
}

// Execute выполняет операцию и уведомляет BusAdapter.
func (n *Notifier) Execute(ctx context.Context, opName string, model tacticalpatterns.AnemicModel, cmd *events.CommandToAggregateData) (*result.AggregateResult, error) {
	aggResult := n.aggregate.ExecuteOperation(opName, model, cmd)

	if aggResult.ResultStatus == result.Success || aggResult.ResultStatus == result.WithWarnings {
		if err := n.busAdapter.OnResult(ctx, aggResult); err != nil {
			n.logger.Error("failed to process aggregate result", "error", err, "operation", opName)
			return aggResult, err
		}
	}

	return aggResult, nil
}
