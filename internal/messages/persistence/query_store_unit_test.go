package persistence_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/messages/persistence"
	"github.com/Ekstrem/Chat.Go/internal/messages/queries"
)

func TestQueryStoreConstructorValidation(t *testing.T) {
	t.Parallel()
	if _, err := persistence.NewQueryStore(nil, persistence.ProjectionOptions{}); err == nil {
		t.Fatal("NewQueryStore accepted a nil pool")
	}

	pool := newClosedQueryPool(t)
	if _, err := persistence.NewQueryStore(pool, persistence.ProjectionOptions{SchemaName: "unsafe;drop"}); err == nil {
		t.Fatal("NewQueryStore accepted an unsafe schema identifier")
	}
}

func TestQueryStoreReturnsClosedPoolErrorsForEveryQuery(t *testing.T) {
	t.Parallel()
	store, err := persistence.NewQueryStore(newClosedQueryPool(t), persistence.ProjectionOptions{})
	if err != nil {
		t.Fatalf("NewQueryStore() error = %v", err)
	}
	ctx := context.Background()
	timestamp := int64(100)

	tests := []struct {
		name string
		call func() error
	}{
		{name: "inbox", call: func() error {
			_, err := store.Inbox(ctx, queries.InboxQuery{Role: "@DO", Product: "Chat"})
			return err
		}},
		{name: "read cursor", call: func() error {
			_, err := store.ReadCursor(ctx, "Chat", "@DO")
			return err
		}},
		{name: "recent", call: func() error {
			_, err := store.Recent(ctx, queries.RecentQuery{})
			return err
		}},
		{name: "search", call: func() error {
			_, err := store.Search(ctx, queries.SearchQuery{})
			return err
		}},
		{name: "search with timestamp", call: func() error {
			_, err := store.Search(ctx, queries.SearchQuery{Timestamp: &timestamp})
			return err
		}},
		{name: "last timestamp", call: func() error {
			_, err := store.LastTimestamp(ctx)
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.call(); err == nil {
				t.Fatal("query against a closed pool returned no error")
			}
		})
	}
}

func newClosedQueryPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	config, err := pgxpool.ParseConfig("postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable")
	if err != nil {
		t.Fatalf("pgxpool.ParseConfig() error = %v", err)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatalf("pgxpool.NewWithConfig() error = %v", err)
	}
	pool.Close()
	return pool
}
