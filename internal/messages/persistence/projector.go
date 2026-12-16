package persistence

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

// Projector applies both incremental entries and clean-rebuild entries. It reads
// only its own full JSONB snapshot, never the Event Store, to apply an
// incremental event. Each non-stale Apply is one atomic projection transaction.
type Projector struct {
	pool       *pgxpool.Pool
	serializer messages.ValueObjectSerializer
	names      projectionNames
}

// NewProjector validates dependencies without performing database I/O. Call
// InitializeProjectionSchema explicitly during disposable setup or migration.
func NewProjector(
	pool *pgxpool.Pool,
	options ProjectionOptions,
	serializer messages.ValueObjectSerializer,
) (*Projector, error) {
	if pool == nil {
		return nil, errors.New("messages persistence: projector pool is nil")
	}
	if isNilPersistenceValue(serializer) {
		return nil, errors.New("messages persistence: projector serializer is nil")
	}
	names, err := options.names()
	if err != nil {
		return nil, err
	}
	return &Projector{pool: pool, serializer: serializer, names: names}, nil
}

// Apply folds one entry into the stored full snapshot and updates messages,
// inbox, and (for ReadMessage) last_read atomically. A same/lower resulting
// version is an idempotent no-op. The advisory lock also serializes first-event
// inserts when no message row exists yet.
func (p *Projector) Apply(ctx context.Context, entry commandpostgres.DomainEventEntry) error {
	if p == nil || p.pool == nil {
		return errors.New("messages persistence: projector is not initialized")
	}
	if ctx == nil {
		return errors.New("messages persistence: apply context is nil")
	}
	if err := validateProjectionEntry(entry); err != nil {
		return err
	}

	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("messages persistence: begin projection apply: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// This is the same UUID-to-bigint lock mapping used by expected-version
	// append. Collisions can only add serialization, not weaken the version guard.
	lockKey := int64(binary.BigEndian.Uint64(entry.ID[:8]))
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", lockKey); err != nil {
		return fmt.Errorf("messages persistence: lock projection aggregate %s: %w", entry.ID, err)
	}

	var current *messages.AnemicModel
	var currentVersion int64
	var snapshotJSON []byte
	loadQuery := fmt.Sprintf(`SELECT version, snapshot FROM %s WHERE id = $1 FOR UPDATE`, p.names.messages)
	err = tx.QueryRow(ctx, loadQuery, entry.ID).Scan(&currentVersion, &snapshotJSON)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		current = nil
	case err != nil:
		return fmt.Errorf("messages persistence: load projection snapshot %s: %w", entry.ID, err)
	default:
		// Suppress before snapshot decoding or any secondary-view write.
		if currentVersion >= entry.Version {
			return nil
		}
		current, err = messages.RestoreSnapshot(snapshotJSON)
		if err != nil {
			return fmt.Errorf("messages persistence: restore projection snapshot %s: %w", entry.ID, err)
		}
	}

	next, suppressed, err := projectSnapshot(p.serializer, current, entry)
	if err != nil {
		return fmt.Errorf("messages persistence: apply event %s/%d to full snapshot: %w", entry.ID, entry.Version, err)
	}
	if suppressed {
		return nil
	}
	if err := p.writeSnapshot(ctx, tx, entry, next); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("messages persistence: commit projection event %s/%d: %w", entry.ID, entry.Version, err)
	}
	return nil
}

// Reset atomically clears messages and inbox for a clean rebuild and preserves
// every last_read operational cursor. No cursor recreation from Event Store is
// attempted or claimed. RebuildService supplies retry-by-Reset semantics.
func (p *Projector) Reset(ctx context.Context) error {
	if p == nil || p.pool == nil {
		return errors.New("messages persistence: projector is not initialized")
	}
	if ctx == nil {
		return errors.New("messages persistence: reset context is nil")
	}
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("messages persistence: begin projection reset: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s`, p.names.inbox)); err != nil {
		return fmt.Errorf("messages persistence: reset inbox: %w", err)
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s`, p.names.messages)); err != nil {
		return fmt.Errorf("messages persistence: reset messages: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("messages persistence: commit projection reset: %w", err)
	}
	return nil
}

// projectSnapshot is the pure shared transition used after the database version
// guard. suppressed means the caller must leave every projection row unchanged.
func projectSnapshot(
	serializer messages.ValueObjectSerializer,
	current *messages.AnemicModel,
	entry commandpostgres.DomainEventEntry,
) (next *messages.AnemicModel, suppressed bool, err error) {
	if err := validateProjectionEntry(entry); err != nil {
		return nil, false, err
	}
	if current != nil && current.Version() >= entry.Version {
		return current, true, nil
	}
	if current == nil {
		if entry.CommandName != messages.CommandSendMessage {
			return nil, false, fmt.Errorf("messages persistence: %s requires an existing full snapshot; Event Store fallback is forbidden", entry.CommandName)
		}
		current = messages.NewDefaultAnemicModel(entry.ID)
	}
	next, err = messages.ApplyDomainEvent(serializer, current, entry)
	if err != nil {
		return nil, false, err
	}
	if next == nil || next.ID() != entry.ID || next.Version() != entry.Version {
		return nil, false, fmt.Errorf("messages persistence: applied snapshot identity/version mismatch for %s/%d", entry.ID, entry.Version)
	}
	return next, false, nil
}

func validateProjectionEntry(entry commandpostgres.DomainEventEntry) error {
	if entry.ID == uuid.Nil {
		return errors.New("messages persistence: projection aggregate ID is nil")
	}
	if entry.Version <= 0 {
		return fmt.Errorf("messages persistence: projection version %d must be positive", entry.Version)
	}
	if entry.BoundedContext != BoundedContextName {
		return fmt.Errorf("messages persistence: projection bounded context %q, want %q", entry.BoundedContext, BoundedContextName)
	}
	switch entry.CommandName {
	case messages.CommandSendMessage, messages.CommandAddAttachment, messages.CommandReadMessage:
		return nil
	default:
		return fmt.Errorf("messages persistence: unsupported projection command %q", entry.CommandName)
	}
}

func (p *Projector) writeSnapshot(
	ctx context.Context,
	tx pgx.Tx,
	entry commandpostgres.DomainEventEntry,
	model *messages.AnemicModel,
) error {
	fullSnapshot, err := messages.MarshalSnapshot(model)
	if err != nil {
		return fmt.Errorf("messages persistence: marshal full projection snapshot: %w", err)
	}
	recipients := model.Addressee().Items
	attachments := model.Attachments().Items
	extendedFields := model.ExtendedFields().Items
	receipts := model.ReadReceipts().Items
	recipientsJSON, err := json.Marshal(recipients)
	if err != nil {
		return fmt.Errorf("messages persistence: marshal recipients: %w", err)
	}
	attachmentsJSON, err := json.Marshal(attachments)
	if err != nil {
		return fmt.Errorf("messages persistence: marshal attachments: %w", err)
	}
	fieldsJSON, err := json.Marshal(extendedFields)
	if err != nil {
		return fmt.Errorf("messages persistence: marshal extended fields: %w", err)
	}
	receiptsJSON, err := json.Marshal(receipts)
	if err != nil {
		return fmt.Errorf("messages persistence: marshal read receipts: %w", err)
	}

	eventTime := entry.CreatedAt.UTC()
	if eventTime.IsZero() {
		// Direct fixture entries may omit CreatedAt. Real repository appends set
		// UTC now. This deterministic fallback keeps rebuild content stable.
		eventTime = time.UnixMilli(entry.Version).UTC()
	}
	// ON CONFLICT deliberately preserves the original created_at. On a clean
	// rebuild the first SendMessage entry recreates the same deterministic value.
	createdAt := eventTime

	upsert := fmt.Sprintf(`INSERT INTO %s (
    id, version, product, role, "timestamp", "to", text, attachments, reply_to,
    extended_fields, read_receipts, snapshot, command_name, subject_name,
    correlation_token, created_at, updated_at
) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8::jsonb, $9,
    $10::jsonb, $11::jsonb, $12::jsonb, $13, $14, $15, $16, $17)
ON CONFLICT (id) DO UPDATE SET
    version = EXCLUDED.version,
    product = EXCLUDED.product,
    role = EXCLUDED.role,
    "timestamp" = EXCLUDED."timestamp",
    "to" = EXCLUDED."to",
    text = EXCLUDED.text,
    attachments = EXCLUDED.attachments,
    reply_to = EXCLUDED.reply_to,
    extended_fields = EXCLUDED.extended_fields,
    read_receipts = EXCLUDED.read_receipts,
    snapshot = EXCLUDED.snapshot,
    command_name = EXCLUDED.command_name,
    subject_name = EXCLUDED.subject_name,
    correlation_token = EXCLUDED.correlation_token,
    updated_at = EXCLUDED.updated_at
WHERE messages.version < EXCLUDED.version`, p.names.messages)
	tag, err := tx.Exec(ctx, upsert,
		model.ID(), model.Version(), model.Root().Product, model.Root().Role, model.Root().Timestamp,
		recipientsJSON, model.Text().Value, attachmentsJSON, model.ReplyTo(), fieldsJSON, receiptsJSON,
		fullSnapshot, model.CommandName(), model.SubjectName(), model.CorrelationToken(), createdAt, eventTime,
	)
	if err != nil {
		return fmt.Errorf("messages persistence: write full message %s/%d: %w", entry.ID, entry.Version, err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("messages persistence: version guard unexpectedly suppressed message %s/%d after locked load", entry.ID, entry.Version)
	}

	switch entry.CommandName {
	case messages.CommandSendMessage:
		if err := p.insertInboxRows(ctx, tx, model, recipients); err != nil {
			return err
		}
	case messages.CommandReadMessage:
		if err := p.applyReadReceipt(ctx, tx, entry, model); err != nil {
			return err
		}
	}
	return nil
}

func (p *Projector) insertInboxRows(ctx context.Context, tx pgx.Tx, model *messages.AnemicModel, recipients []messages.AddresseeItem) error {
	query := fmt.Sprintf(`INSERT INTO %s (
		product, source_product, role, message_id, "from", text, "timestamp", version, read_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULL)
	ON CONFLICT (product, role, message_id) DO UPDATE SET
		source_product = EXCLUDED.source_product,
		"from" = EXCLUDED."from",
		text = EXCLUDED.text,
		"timestamp" = EXCLUDED."timestamp",
		version = EXCLUDED.version`, p.names.inbox)
	for _, recipient := range recipients {
		// ALL remains one literal row. Registry-backed expansion is deferred.
		if _, err := tx.Exec(ctx, query,
			recipient.Product, model.Root().Product, recipient.Role, model.ID(), model.Root().Role,
			model.Text().Value, model.Root().Timestamp, model.Version(),
		); err != nil {
			return fmt.Errorf("messages persistence: insert inbox row %s/%s for %s: %w", recipient.Product, recipient.Role, model.ID(), err)
		}
	}
	return nil
}

func (p *Projector) applyReadReceipt(ctx context.Context, tx pgx.Tx, entry commandpostgres.DomainEventEntry, model *messages.AnemicModel) error {
	receipts := model.ReadReceipts().Items
	var receipt *messages.ReadReceipt
	for index := len(receipts) - 1; index >= 0; index-- {
		if receipts[index].Moment == entry.Version {
			receipt = &receipts[index]
			break
		}
	}
	if receipt == nil || receipt.Product == "" || receipt.Role == "" {
		return fmt.Errorf("messages persistence: ReadMessage %s/%d has no concrete resulting receipt", entry.ID, entry.Version)
	}

	inboxUpdate := fmt.Sprintf(`UPDATE %s SET read_at = $1
		WHERE message_id = $2 AND lower(product) = lower($3) AND lower(role) = lower($4)`, p.names.inbox)
	if _, err := tx.Exec(ctx, inboxUpdate, receipt.Moment, entry.ID, receipt.Product, receipt.Role); err != nil {
		return fmt.Errorf("messages persistence: update inbox receipt for %s/%d: %w", entry.ID, entry.Version, err)
	}
	cursorUpsert := fmt.Sprintf(`INSERT INTO %s (product, role, last_read_at) VALUES ($1, $2, $3)
		ON CONFLICT (lower(product), lower(role)) DO UPDATE
		SET last_read_at = GREATEST(last_read.last_read_at, EXCLUDED.last_read_at)`, p.names.lastRead)
	if _, err := tx.Exec(ctx, cursorUpsert, receipt.Product, receipt.Role, receipt.Moment); err != nil {
		return fmt.Errorf("messages persistence: advance operational read cursor for %s/%d: %w", entry.ID, entry.Version, err)
	}
	return nil
}

var _ commandpostgres.RebuildProjector = (*Projector)(nil)
