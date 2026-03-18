package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	cmdrepo "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/eventbus/inmemory"
	ebkafka "github.com/Ekstrem/DigiTFactory.Go.Libraries/eventbus/kafka"
	ebpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/eventbus/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/api"
	"github.com/Ekstrem/Chat.Go/internal/application/commands"
	"github.com/Ekstrem/Chat.Go/internal/application/queries"
	"github.com/Ekstrem/Chat.Go/internal/config"
	"github.com/Ekstrem/Chat.Go/internal/domainservices"
	"github.com/Ekstrem/Chat.Go/internal/storage"
	"github.com/Ekstrem/Chat.Go/internal/storage/readmodel"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := config.Load()
	ctx := context.Background()

	role := cfg.DeploymentRole
	logger.Info("starting Chat.Go microservice", "role", role, "port", cfg.Server.Port)

	// --- Command Store (Event Store) ---
	var eventStore cmdrepo.EventStoreRepository
	var cmdPool *pgxpool.Pool

	if role == "Command" || role == "All" {
		var err error
		cmdPool, err = pgxpool.New(ctx, cfg.CommandStore.ConnectionString)
		if err != nil {
			logger.Error("failed to connect to command store", "error", err)
			os.Exit(1)
		}
		defer cmdPool.Close()

		opts := cmdrepo.Options{
			SchemaName: cfg.CommandStore.SchemaName,
		}
		if err := cmdrepo.InitializeSchema(ctx, cmdPool, opts, logger); err != nil {
			logger.Error("failed to initialize command store schema", "error", err)
			os.Exit(1)
		}

		eventStore = storage.NewEventStoreRepository(cmdPool, opts, logger)
	}

	// --- EventBus ---
	var eventBus events.EventBus

	if role != "Query" {
		switch cfg.EventBus.Strategy {
		case "Kafka":
			kafkaBus := ebkafka.New(ebkafka.Options{
				BootstrapServers: cfg.EventBus.BootstrapServers,
				TopicPrefix:      cfg.EventBus.TopicPrefix,
				GroupID:          cfg.EventBus.GroupID,
			}, logger)
			eventBus = kafkaBus

		case "Postgres":
			connStr := cfg.EventBus.ConnectionString
			if connStr == "" {
				connStr = cfg.CommandStore.ConnectionString
			}
			ebPool, err := pgxpool.New(ctx, connStr)
			if err != nil {
				logger.Error("failed to connect to event bus postgres", "error", err)
				os.Exit(1)
			}
			defer ebPool.Close()

			pgBus := ebpostgres.New(ebPool, ebpostgres.Options{}, logger)
			eventBus = pgBus

		default: // InMemory
			eventBus = inmemory.New(logger)
		}
	}

	// --- Read Store ---
	var readPool *pgxpool.Pool

	if role == "Event" || role == "Query" || role == "All" {
		connStr := cfg.ReadStore.ConnectionString
		if connStr == "" {
			connStr = cfg.CommandStore.ConnectionString
		}

		var err error
		if cmdPool != nil && connStr == cfg.CommandStore.ConnectionString {
			readPool = cmdPool
		} else {
			readPool, err = pgxpool.New(ctx, connStr)
			if err != nil {
				logger.Error("failed to connect to read store", "error", err)
				os.Exit(1)
			}
			if readPool != cmdPool {
				defer readPool.Close()
			}
		}

		if err := readmodel.InitializeReadSchema(ctx, readPool, cfg.ReadStore.SchemaName, logger); err != nil {
			logger.Error("failed to initialize read store schema", "error", err)
			os.Exit(1)
		}
	}

	// --- Projection Handler ---
	var projectionHandler *readmodel.ProjectionHandler
	var rebuildService *readmodel.RebuildService

	if (role == "Event" || role == "All") && readPool != nil {
		projectionHandler = readmodel.NewProjectionHandler(readPool, cfg.ReadStore.SchemaName, logger)

		if eventStore != nil {
			rebuildService = readmodel.NewRebuildService(eventStore, readPool, cfg.ReadStore.SchemaName, logger)
		}

		// Subscribe projection handler to EventBus
		if eventBus != nil {
			eventBus.Subscribe("Chat", projectionHandler)
			logger.Info("projection handler subscribed to EventBus")
		}
	}

	// --- Domain Services ---
	var provider *domainservices.AggregateProvider

	if eventStore != nil && eventBus != nil {
		busAdapter := domainservices.NewBusAdapter(eventBus, eventStore, logger)
		provider = domainservices.NewAggregateProvider(eventStore, busAdapter, logger)
	}

	// --- Command Handlers ---
	var srqHandler *commands.SubscriberRequestQuestionHandler
	var odrHandler *commands.OperatorDequeueRequestHandler
	var ormHandler *commands.OperatorRepliedToMessageHandler
	var setHandler *commands.SessionEndingByTriggerHandler

	if provider != nil {
		srqHandler = commands.NewSubscriberRequestQuestionHandler(provider)
		odrHandler = commands.NewOperatorDequeueRequestHandler(provider)
		ormHandler = commands.NewOperatorRepliedToMessageHandler(provider)
		setHandler = commands.NewSessionEndingByTriggerHandler(provider)
	}

	// --- Query Handler ---
	var getChatHandler *queries.GetChatByIdHandler
	if eventStore != nil {
		getChatHandler = queries.NewGetChatByIdHandler(eventStore)
	}

	// --- HTTP Router ---
	chatHandler := api.NewChatHandler(srqHandler, odrHandler, ormHandler, setHandler, getChatHandler)
	adminHandler := api.NewAdminHandler(rebuildService)
	router := api.NewRouter(chatHandler, adminHandler)

	// --- Start HTTP Server ---
	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("HTTP server started", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("HTTP server error", "error", err)
			os.Exit(1)
		}
	}()

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("shutting down server...")
	shutdownCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("server forced to shutdown", "error", err)
	}

	logger.Info("server stopped")
}
