// Package storage содержит инфраструктурный слой хранения данных.
package storage

import (
	"log/slog"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository"
	cmdrepo "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NewEventStoreRepository создаёт Event Store репозиторий.
func NewEventStoreRepository(pool *pgxpool.Pool, opts cmdrepo.Options, logger *slog.Logger) cmdrepo.EventStoreRepository {
	switch opts.Strategy {
	case commandrepository.SnapshotAfterN:
		return cmdrepo.NewSnapshotRepository(pool, opts, logger)
	case commandrepository.StateOnly:
		return cmdrepo.NewStateOnlyRepository(pool, opts, logger)
	default:
		return cmdrepo.NewFullEventSourcingRepository(pool, opts, logger)
	}
}
