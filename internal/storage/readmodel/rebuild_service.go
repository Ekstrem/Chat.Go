package readmodel

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	cmdrepo "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RebuildService перестраивает все проекции из Event Store.
type RebuildService struct {
	eventStore cmdrepo.EventStoreRepository
	pool       *pgxpool.Pool
	schemaName string
	logger     *slog.Logger
}

// NewRebuildService создаёт сервис перестройки проекций.
func NewRebuildService(eventStore cmdrepo.EventStoreRepository, pool *pgxpool.Pool, schemaName string, logger *slog.Logger) *RebuildService {
	return &RebuildService{
		eventStore: eventStore,
		pool:       pool,
		schemaName: schemaName,
		logger:     logger,
	}
}

// Rebuild перестраивает все проекции.
func (s *RebuildService) Rebuild(ctx context.Context) error {
	// Truncate projections table
	sql := fmt.Sprintf(`TRUNCATE TABLE %s.chat_projections`, s.schemaName)
	if _, err := s.pool.Exec(ctx, sql); err != nil {
		return fmt.Errorf("truncate projections: %w", err)
	}

	// Fetch all distinct aggregate IDs
	idSQL := fmt.Sprintf(`SELECT DISTINCT id FROM commands.domain_events ORDER BY id`)
	rows, err := s.pool.Query(ctx, idSQL)
	if err != nil {
		return fmt.Errorf("fetch aggregate ids: %w", err)
	}
	defer rows.Close()

	handler := NewProjectionHandler(s.pool, s.schemaName, s.logger)
	count := 0

	for rows.Next() {
		var id [16]byte
		if err := rows.Scan(&id); err != nil {
			continue
		}

		entries, err := s.eventStore.GetByID(ctx, id)
		if err != nil {
			s.logger.Error("failed to get events for rebuild", "id", id, "error", err)
			continue
		}

		for _, entry := range entries {
			var changedVOs map[string]any
			if err := json.Unmarshal([]byte(entry.ChangedValueObjectsJSON), &changedVOs); err != nil {
				changedVOs = map[string]any{}
			}

			// Create a minimal domain event for projection
			model := &ChatReadModel{}
			_ = model // used by handler via HandleEvent path

			// Use projection handler's apply logic directly
			existing, _ := handler.loadProjection(ctx, entry.ID)
			if existing == nil {
				existing = &ChatReadModel{
					ID:        entry.ID,
					Status:    "New",
					CreatedAt: entry.CreatedAt,
				}
			}

			applyEvent(existing, changedVOs, entry.CommandName)
			existing.LastCommand = entry.CommandName
			existing.Version = entry.Version
			existing.UpdatedAt = entry.CreatedAt

			if err := handler.upsertProjection(ctx, existing); err != nil {
				s.logger.Error("failed to upsert during rebuild", "id", entry.ID, "error", err)
			}
		}
		count++
	}

	s.logger.Info("rebuild completed", "aggregates", count)
	return nil
}
