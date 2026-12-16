package runtime

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository"
	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/eventbus/inmemory"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/messages"
	"github.com/Ekstrem/Chat.Go/internal/messages/commands"
	"github.com/Ekstrem/Chat.Go/internal/messages/httpapi"
	"github.com/Ekstrem/Chat.Go/internal/messages/persistence"
	"github.com/Ekstrem/Chat.Go/internal/messages/queries"
)

// Config selects isolated current-message schemas and rebuild paging. Empty
// schema names select the current .NET-compatible Commands and ReadModel names.
type Config struct {
	Logger           *slog.Logger
	EventStoreSchema string
	ProjectionSchema string
	RebuildBatchSize int
}

// Runtime exposes the composed production graph for a host to mount or test.
// It deliberately has no Close method: the caller owns Pool lifetime.
type Runtime struct {
	EventStore     *commandpostgres.FullEventSourcingRepository
	Rehydrator     *commandpostgres.Rehydrator[*messages.AnemicModel]
	Models         *commandpostgres.AggregateModelRepository[*messages.AnemicModel]
	Projector      *persistence.Projector
	DurableBus     *persistence.DurableEventBus
	Bus            *inmemory.EventBus
	Operations     *persistence.AggregateOperations
	Commands       *commands.Service
	QueryStore     *persistence.QueryStore
	Inbox          *queries.InboxService
	ReadCursor     *queries.ReadCursorService
	Recent         *queries.RecentService
	Search         *queries.SearchService
	LastTimestamp  *queries.LastTimestampService
	Handler        *httpapi.Handler
	RebuildService *commandpostgres.RebuildService
}

// New composes the complete slice without connecting, pinging, migrating, or
// closing pool. The host remains responsible for schema lifecycle and Pool.Close.
func New(pool *pgxpool.Pool, config Config) (*Runtime, error) {
	if pool == nil {
		return nil, errors.New("messages runtime: pool is nil")
	}
	return NewWithPools(pool, pool, config)
}

// NewWithPools composes the same graph with separate command and read pools.
// The BudgetCQRS profile may point both pools at one database; other host
// profiles may use different connection strings. Construction performs no I/O
// and does not take ownership of either pool.
func NewWithPools(commandPool, readPool *pgxpool.Pool, config Config) (*Runtime, error) {
	if commandPool == nil {
		return nil, errors.New("messages runtime: command pool is nil")
	}
	if readPool == nil {
		return nil, errors.New("messages runtime: read pool is nil")
	}
	logger := config.Logger
	if logger == nil {
		logger = slog.Default()
	}
	eventSchema := config.EventStoreSchema
	if eventSchema == "" {
		eventSchema = "Commands"
	}
	projectionSchema := config.ProjectionSchema
	if projectionSchema == "" {
		projectionSchema = "ReadModel"
	}

	eventOptions := commandpostgres.DefaultOptions()
	eventOptions.Strategy = commandrepository.FullEventSourcing
	eventOptions.NamingMode = commandpostgres.DotNetV1
	eventOptions.SchemaName = eventSchema
	eventStore := commandpostgres.NewFullEventSourcingRepository(commandPool, eventOptions, logger)
	// The batch reader validates the physical event-store options without I/O.
	reader, err := commandpostgres.NewPostgresBatchEventReader(eventStore)
	if err != nil {
		return nil, err
	}
	serializer, err := messages.NewJSONEnvelopeSerializer()
	if err != nil {
		return nil, err
	}
	rehydrator, err := messages.NewRehydrator(serializer)
	if err != nil {
		return nil, err
	}
	models := commandpostgres.NewAggregateModelRepository(eventStore, rehydrator)
	projectionOptions := persistence.ProjectionOptions{SchemaName: projectionSchema}
	projector, err := persistence.NewProjector(readPool, projectionOptions, serializer)
	if err != nil {
		return nil, err
	}
	durableBus, err := persistence.NewDurableEventBus(eventStore, serializer, projector)
	if err != nil {
		return nil, err
	}
	bus := inmemory.New(logger)
	bus.SubscribeDurable(persistence.BoundedContextName, durableBus)
	operations, err := persistence.NewAggregateOperations(models, bus.Publish)
	if err != nil {
		return nil, err
	}
	commandService, err := commands.NewService(models, operations)
	if err != nil {
		return nil, err
	}

	queryStore, err := persistence.NewQueryStore(readPool, projectionOptions)
	if err != nil {
		return nil, err
	}
	inbox, err := queries.NewInboxService(queryStore)
	if err != nil {
		return nil, err
	}
	readCursor, err := queries.NewReadCursorService(queryStore)
	if err != nil {
		return nil, err
	}
	recent, err := queries.NewRecentService(queryStore)
	if err != nil {
		return nil, err
	}
	search, err := queries.NewSearchService(queryStore)
	if err != nil {
		return nil, err
	}
	lastTimestamp, err := queries.NewLastTimestampService(queryStore)
	if err != nil {
		return nil, err
	}
	handler, err := httpapi.NewHandler(commandService, httpapi.QueryServices{
		Inbox: inbox, ReadCursor: readCursor, Recent: recent, Search: search, LastTimestamp: lastTimestamp,
	})
	if err != nil {
		return nil, err
	}
	rebuildService, err := commandpostgres.NewRebuildService(reader, projector, commandpostgres.RebuildConfig{
		BatchSize: config.RebuildBatchSize, BoundedContext: persistence.BoundedContextName,
	})
	if err != nil {
		return nil, err
	}

	return &Runtime{
		EventStore: eventStore, Rehydrator: rehydrator, Models: models,
		Projector: projector, DurableBus: durableBus, Bus: bus, Operations: operations,
		Commands: commandService, QueryStore: queryStore, Inbox: inbox, ReadCursor: readCursor,
		Recent: recent, Search: search, LastTimestamp: lastTimestamp, Handler: handler,
		RebuildService: rebuildService,
	}, nil
}

// InitializeSchemas creates the current Messages command and projection schemas.
// Empty schema names select the .NET-compatible Commands and ReadModel names.
// It is explicit host setup: New and NewWithPools never call it. The caller owns
// both pools and should pass the same pools it will give to NewWithPools.
func InitializeSchemas(ctx context.Context, commandPool, readPool *pgxpool.Pool, config Config) error {
	if ctx == nil {
		return errors.New("messages runtime: context is nil")
	}
	if commandPool == nil {
		return errors.New("messages runtime: command pool is nil")
	}
	if readPool == nil {
		return errors.New("messages runtime: read pool is nil")
	}
	logger := config.Logger
	if logger == nil {
		logger = slog.Default()
	}
	eventSchema := config.EventStoreSchema
	if eventSchema == "" {
		eventSchema = "Commands"
	}
	projectionSchema := config.ProjectionSchema
	if projectionSchema == "" {
		projectionSchema = "ReadModel"
	}
	eventOptions := commandpostgres.DefaultOptions()
	eventOptions.Strategy = commandrepository.FullEventSourcing
	eventOptions.NamingMode = commandpostgres.DotNetV1
	eventOptions.SchemaName = eventSchema
	if err := commandpostgres.InitializeSchema(ctx, commandPool, eventOptions, logger); err != nil {
		return err
	}
	return persistence.InitializeProjectionSchema(ctx, readPool, persistence.ProjectionOptions{SchemaName: projectionSchema})
}
