package readmodel

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

// InitializeReadSchema создаёт таблицу проекций в PostgreSQL.
func InitializeReadSchema(ctx context.Context, pool *pgxpool.Pool, schemaName string, logger *slog.Logger) error {
	sql := fmt.Sprintf(`
CREATE SCHEMA IF NOT EXISTS %s;

CREATE TABLE IF NOT EXISTS %s.chat_projections (
    id UUID PRIMARY KEY,
    user_id UUID,
    session_id INT,
    actor_login TEXT NOT NULL DEFAULT '',
    actor_type TEXT NOT NULL DEFAULT '',
    operator_login TEXT,
    last_message_text TEXT,
    message_count INT NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'New',
    feedback_text TEXT,
    feedback_value SMALLINT,
    last_command TEXT NOT NULL DEFAULT '',
    version BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS ix_chat_projections_user_id
    ON %s.chat_projections (user_id);
CREATE INDEX IF NOT EXISTS ix_chat_projections_status
    ON %s.chat_projections (status);
`, schemaName, schemaName, schemaName, schemaName)

	_, err := pool.Exec(ctx, sql)
	if err != nil {
		return fmt.Errorf("initialize read schema: %w", err)
	}

	logger.Info("read store schema initialized", "schema", schemaName)
	return nil
}
