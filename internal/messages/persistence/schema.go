package persistence

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultProjectionSchema = "ReadModel"

var projectionSchemaIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ProjectionOptions selects an isolated PostgreSQL schema for the three current
// projection tables. An empty SchemaName selects ReadModel. Table names are the
// fixed lower-case messages, inbox, and last_read identifiers.
type ProjectionOptions struct {
	SchemaName string
}

type projectionNames struct {
	schema   string
	messages string
	inbox    string
	lastRead string
}

func (o ProjectionOptions) names() (projectionNames, error) {
	schema := o.SchemaName
	if schema == "" {
		schema = defaultProjectionSchema
	}
	if len(schema) > 63 || !projectionSchemaIdentifier.MatchString(schema) {
		return projectionNames{}, fmt.Errorf("messages persistence: unsafe projection schema identifier %q", schema)
	}
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	return projectionNames{
		schema:   quotedSchema,
		messages: quotedSchema + `."messages"`,
		inbox:    quotedSchema + `."inbox"`,
		lastRead: quotedSchema + `."last_read"`,
	}, nil
}

// InitializeProjectionSchema creates the idempotent current-message read schema.
// It neither alters nor reads the legacy Chat.Go projection/runtime schema.
// The ADD COLUMN IF NOT EXISTS statements support fresh and disposable databases
// created with the previous inbox shape; they are not a production migration or
// a general backfill/framework for existing installations.
func InitializeProjectionSchema(ctx context.Context, pool *pgxpool.Pool, options ProjectionOptions) error {
	if ctx == nil {
		return errors.New("messages persistence: initialize projection schema context is nil")
	}
	if pool == nil {
		return errors.New("messages persistence: initialize projection schema pool is nil")
	}
	names, err := options.names()
	if err != nil {
		return err
	}
	query := fmt.Sprintf(`
CREATE SCHEMA IF NOT EXISTS %[1]s;

CREATE TABLE IF NOT EXISTS %[2]s (
    id uuid PRIMARY KEY,
    version bigint NOT NULL,
    product text NOT NULL,
    role text NOT NULL,
    "timestamp" bigint NOT NULL,
    "to" jsonb NOT NULL,
    text text NOT NULL,
    attachments jsonb NOT NULL,
    reply_to uuid NULL,
    extended_fields jsonb NOT NULL,
    read_receipts jsonb NOT NULL,
    snapshot jsonb NOT NULL,
    command_name text NOT NULL,
    subject_name text NOT NULL,
    correlation_token uuid NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS %[3]s (
    product text NOT NULL,
    source_product text NOT NULL,
    role text NOT NULL,
    message_id uuid NOT NULL REFERENCES %[2]s (id) ON DELETE CASCADE,
    "from" text NOT NULL,
    text text NOT NULL,
    "timestamp" bigint NOT NULL,
    version bigint NOT NULL,
    read_at bigint NULL,
    PRIMARY KEY (product, role, message_id)
);

CREATE TABLE IF NOT EXISTS %[4]s (
    product text NOT NULL,
    role text NOT NULL,
    last_read_at bigint NOT NULL,
    PRIMARY KEY (product, role)
);

ALTER TABLE %[3]s ADD COLUMN IF NOT EXISTS source_product text NULL;
ALTER TABLE %[3]s ADD COLUMN IF NOT EXISTS "from" text NULL;
ALTER TABLE %[3]s ADD COLUMN IF NOT EXISTS text text NULL;
ALTER TABLE %[3]s ADD COLUMN IF NOT EXISTS version bigint NULL;

CREATE UNIQUE INDEX IF NOT EXISTS "ix_last_read_product_role_fold"
    ON %[4]s (lower(product), lower(role));
CREATE INDEX IF NOT EXISTS "ix_messages_timestamp" ON %[2]s ("timestamp");
CREATE INDEX IF NOT EXISTS "ix_inbox_recipient_timestamp" ON %[3]s (product, role, "timestamp");
CREATE INDEX IF NOT EXISTS "ix_inbox_read_at" ON %[3]s (read_at);
`, names.schema, names.messages, names.inbox, names.lastRead)
	if _, err := pool.Exec(ctx, query); err != nil {
		return fmt.Errorf("messages persistence: initialize projection schema: %w", err)
	}
	return nil
}
