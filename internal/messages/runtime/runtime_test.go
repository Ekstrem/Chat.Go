package runtime_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	messagesruntime "github.com/Ekstrem/Chat.Go/internal/messages/runtime"
)

func TestNewRejectsNilPool(t *testing.T) {
	if _, err := messagesruntime.New(nil, messagesruntime.Config{}); err == nil {
		t.Fatal("New(nil) returned nil error")
	}
}

func TestNewWithPoolsRejectsNilPools(t *testing.T) {
	config, err := pgxpool.ParseConfig("postgres://postgres:postgres@127.0.0.1:1/disposable?sslmode=disable")
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatalf("NewWithConfig() error = %v", err)
	}
	defer pool.Close()

	if _, err := messagesruntime.NewWithPools(nil, pool, messagesruntime.Config{}); err == nil {
		t.Fatal("NewWithPools(nil command) returned nil error")
	}
	if _, err := messagesruntime.NewWithPools(pool, nil, messagesruntime.Config{}); err == nil {
		t.Fatal("NewWithPools(nil read) returned nil error")
	}
}

func TestNewWithPoolsComposesWithSeparatePools(t *testing.T) {
	newPool := func() *pgxpool.Pool {
		config, err := pgxpool.ParseConfig("postgres://postgres:postgres@127.0.0.1:1/disposable?sslmode=disable")
		if err != nil {
			t.Fatalf("ParseConfig() error = %v", err)
		}
		pool, err := pgxpool.NewWithConfig(context.Background(), config)
		if err != nil {
			t.Fatalf("NewWithConfig() error = %v", err)
		}
		return pool
	}
	commandPool, readPool := newPool(), newPool()
	defer commandPool.Close()
	defer readPool.Close()

	runtime, err := messagesruntime.NewWithPools(commandPool, readPool, messagesruntime.Config{})
	if err != nil {
		t.Fatalf("NewWithPools() performed unexpected I/O or failed composition: %v", err)
	}
	if runtime.EventStore == nil || runtime.Projector == nil || runtime.QueryStore == nil ||
		runtime.Commands == nil || runtime.Handler == nil || runtime.RebuildService == nil {
		t.Fatal("NewWithPools() returned an incompletely composed runtime")
	}
}

func TestInitializeSchemasRejectsNilDependencies(t *testing.T) {
	if err := messagesruntime.InitializeSchemas(nil, nil, nil, messagesruntime.Config{}); err == nil {
		t.Fatal("InitializeSchemas(nil context) returned nil error")
	}
	if err := messagesruntime.InitializeSchemas(context.Background(), nil, nil, messagesruntime.Config{}); err == nil {
		t.Fatal("InitializeSchemas(nil pools) returned nil error")
	}
}

func TestNewComposesWithoutConnectingOrTakingPoolOwnership(t *testing.T) {
	config, err := pgxpool.ParseConfig("postgres://postgres:postgres@127.0.0.1:1/disposable?sslmode=disable")
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatalf("NewWithConfig() error = %v", err)
	}
	runtime, err := messagesruntime.New(pool, messagesruntime.Config{})
	if err != nil {
		pool.Close()
		t.Fatalf("New() performed unexpected I/O or failed composition: %v", err)
	}
	if runtime.EventStore == nil || runtime.Rehydrator == nil || runtime.Models == nil ||
		runtime.Projector == nil || runtime.DurableBus == nil || runtime.Bus == nil ||
		runtime.Operations == nil || runtime.Commands == nil || runtime.QueryStore == nil ||
		runtime.Inbox == nil || runtime.ReadCursor == nil || runtime.Recent == nil ||
		runtime.Search == nil || runtime.LastTimestamp == nil || runtime.Handler == nil || runtime.RebuildService == nil {
		t.Fatal("New() returned an incompletely composed runtime")
	}

	// No Runtime.Close exists: construction and server shutdown must not close the
	// caller-owned pool. The caller performs the only close here.
	pool.Close()
}
