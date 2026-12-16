//go:build integration

package runtime_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository"
	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/messages/persistence"
	messagesruntime "github.com/Ekstrem/Chat.Go/internal/messages/runtime"
)

const defaultRuntimeIntegrationPostgres = "postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable"

func newRuntimeIntegrationPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("DTF_TEST_POSTGRES")
	if dsn == "" {
		dsn = defaultRuntimeIntegrationPostgres
	}
	adminConfig, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse DTF_TEST_POSTGRES: %v", err)
	}
	if strings.EqualFold(adminConfig.Database, "Chat") {
		t.Fatal("refusing to use the existing Chat database as an integration admin connection")
	}
	admin, err := pgx.ConnectConfig(context.Background(), adminConfig)
	if err != nil {
		t.Fatalf("real PostgreSQL is required for integration tests (no skip): %v", err)
	}
	databaseName := "chat_go_messages_http_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	createCtx, createCancel := context.WithTimeout(context.Background(), 20*time.Second)
	_, err = admin.Exec(createCtx, "CREATE DATABASE "+quotedDatabase)
	createCancel()
	if err != nil {
		_ = admin.Close(context.Background())
		t.Fatalf("create unique disposable database %s: %v", databaseName, err)
	}
	var exists bool
	if err := admin.QueryRow(context.Background(), "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", databaseName).Scan(&exists); err != nil || !exists {
		_ = admin.Close(context.Background())
		t.Fatalf("verify created disposable database %s: exists=%v error=%v", databaseName, exists, err)
	}

	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if pool != nil {
			pool.Close()
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, "DROP DATABASE "+quotedDatabase+" WITH (FORCE)"); err != nil {
			t.Errorf("force-drop disposable database %s: %v", databaseName, err)
			_ = admin.Close(cleanupCtx)
			return
		}
		var remains bool
		if err := admin.QueryRow(cleanupCtx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", databaseName).Scan(&remains); err != nil {
			t.Errorf("verify disposable database cleanup for %s: %v", databaseName, err)
		} else if remains {
			t.Errorf("disposable database %s still exists after DROP DATABASE WITH (FORCE)", databaseName)
		} else {
			t.Logf("dropped and verified disposable database %s", databaseName)
		}
		if err := admin.Close(cleanupCtx); err != nil {
			t.Errorf("close integration admin connection: %v", err)
		}
	})

	poolConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse integration pool DSN: %v", err)
	}
	poolConfig.ConnConfig.Database = databaseName
	poolConfig.MaxConns = 8
	pool, err = pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		t.Fatalf("create integration pool: %v", err)
	}
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = pool.Ping(pingCtx)
	pingCancel()
	if err != nil {
		t.Fatalf("ping disposable database %s (no skip): %v", databaseName, err)
	}
	t.Logf("using unique disposable database %s", databaseName)
	return pool
}

func initializeRuntimeIntegrationSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	eventOptions := commandpostgres.DefaultOptions()
	eventOptions.Strategy = commandrepository.FullEventSourcing
	eventOptions.NamingMode = commandpostgres.DotNetV1
	eventOptions.SchemaName = "Commands"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := commandpostgres.InitializeSchema(ctx, pool, eventOptions, logger); err != nil {
		t.Fatalf("InitializeSchema(DotNetV1 disposable) error = %v", err)
	}
	if err := persistence.InitializeProjectionSchema(ctx, pool, persistence.ProjectionOptions{SchemaName: "ReadModel"}); err != nil {
		t.Fatalf("InitializeProjectionSchema(disposable) error = %v", err)
	}
}

func assertRuntimeSchemaExists(t *testing.T, ctx context.Context, pool *pgxpool.Pool, schema string, want bool) {
	t.Helper()
	var got bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = $1)", schema).Scan(&got); err != nil {
		t.Fatalf("check schema %s: %v", schema, err)
	}
	if got != want {
		t.Fatalf("schema %s exists = %v, want %v", schema, got, want)
	}
}

func newComposedRuntimeBeforeMigration(t *testing.T, ctx context.Context, pool *pgxpool.Pool) *messagesruntime.Runtime {
	t.Helper()
	runtime, err := messagesruntime.New(pool, messagesruntime.Config{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), RebuildBatchSize: 1,
	})
	if err != nil {
		t.Fatalf("runtime.New() error = %v", err)
	}
	assertRuntimeSchemaExists(t, ctx, pool, "Commands", false)
	assertRuntimeSchemaExists(t, ctx, pool, "ReadModel", false)
	return runtime
}

func TestInitializeSchemasAndComposeBudgetCQRSPools(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool := newRuntimeIntegrationPostgres(t)
	config := messagesruntime.Config{
		Logger:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		RebuildBatchSize: 1,
	}
	if err := messagesruntime.InitializeSchemas(ctx, pool, pool, config); err != nil {
		t.Fatalf("InitializeSchemas() error = %v", err)
	}
	assertRuntimeSchemaExists(t, ctx, pool, "Commands", true)
	assertRuntimeSchemaExists(t, ctx, pool, "ReadModel", true)
	runtime, err := messagesruntime.NewWithPools(pool, pool, config)
	if err != nil {
		t.Fatalf("NewWithPools() after InitializeSchemas() error = %v", err)
	}
	if runtime.Handler == nil || runtime.Commands == nil || runtime.QueryStore == nil || runtime.RebuildService == nil {
		t.Fatal("NewWithPools() returned an incomplete runtime after schema initialization")
	}
}
