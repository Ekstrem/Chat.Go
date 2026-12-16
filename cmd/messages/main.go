// Command messages runs the standalone BC-Messages HTTP host in the
// single-process budgetCQRS profile. The legacy support-chat host in cmd/chat is
// not modified or replaced by this binary.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/messages/config"
	messagesruntime "github.com/Ekstrem/Chat.Go/internal/messages/runtime"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("messages service failed", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	commandPool, err := pgxpool.New(ctx, cfg.CommandStoreDSN)
	if err != nil {
		return fmt.Errorf("create command store pool: %w", err)
	}
	defer commandPool.Close()

	readPool := commandPool
	if cfg.ReadStoreDSN != cfg.CommandStoreDSN {
		readPool, err = pgxpool.New(ctx, cfg.ReadStoreDSN)
		if err != nil {
			return fmt.Errorf("create read store pool: %w", err)
		}
		defer readPool.Close()
	}
	if err := ping(ctx, commandPool, "command store"); err != nil {
		return err
	}
	if readPool != commandPool {
		if err := ping(ctx, readPool, "read store"); err != nil {
			return err
		}
	}

	runtimeConfig := messagesruntime.Config{
		Logger:           logger,
		EventStoreSchema: cfg.CommandStoreSchema,
		ProjectionSchema: cfg.ReadStoreSchema,
		RebuildBatchSize: cfg.RebuildBatchSize,
	}
	if err := messagesruntime.InitializeSchemas(ctx, commandPool, readPool, runtimeConfig); err != nil {
		return fmt.Errorf("initialize messages schemas: %w", err)
	}
	runtime, err := messagesruntime.NewWithPools(commandPool, readPool, runtimeConfig)
	if err != nil {
		return fmt.Errorf("compose messages runtime: %w", err)
	}

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.ServerPort),
		Handler:           runtime.Handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("messages service started", "profile", cfg.Profile, "addr", server.Addr)
		errCh <- server.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve messages HTTP: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown messages HTTP: %w", err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve messages HTTP: %w", err)
	}
	logger.Info("messages service stopped")
	return nil
}

func ping(ctx context.Context, pool *pgxpool.Pool, name string) error {
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		return fmt.Errorf("check %s connection: %w", name, err)
	}
	return nil
}
