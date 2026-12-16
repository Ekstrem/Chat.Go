package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/messages/queries"
)

// QueryStore implements all current BC-Messages read-store ports over the
// messages, inbox, and last_read projections. It has no Event Store dependency.
type QueryStore struct {
	pool  *pgxpool.Pool
	names projectionNames
}

// NewQueryStore validates dependencies without database I/O. Call
// InitializeProjectionSchema explicitly for a fresh or disposable database.
func NewQueryStore(pool *pgxpool.Pool, options ProjectionOptions) (*QueryStore, error) {
	if pool == nil {
		return nil, errors.New("messages persistence: query store pool is nil")
	}
	names, err := options.names()
	if err != nil {
		return nil, err
	}
	return &QueryStore{pool: pool, names: names}, nil
}

// Inbox reads the exact product/role cursor, computes StoreVersion over direct
// and same-product ALL rows before the cursor predicate, returns newer rows in
// ascending timestamp order, and advances only a cursor that ReadUpTo increases.
// Cursor loading, message selection, and the conditional upsert share one tx.
func (s *QueryStore) Inbox(ctx context.Context, query queries.InboxQuery) (queries.InboxView, error) {
	if err := s.validateContext(ctx); err != nil {
		return queries.InboxView{}, err
	}
	if strings.TrimSpace(query.Role) == "" {
		return queries.InboxView{}, queries.ErrRoleRequired
	}
	if strings.TrimSpace(query.Product) == "" {
		return queries.InboxView{}, queries.ErrProductRequired
	}
	product := strings.TrimSpace(query.Product)

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return queries.InboxView{}, fmt.Errorf("messages persistence: begin inbox query: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var since *int64
	cursorQuery := fmt.Sprintf(`SELECT last_read_at FROM %s WHERE product = $1 AND role = $2`, s.names.lastRead)
	err = tx.QueryRow(ctx, cursorQuery, product, query.Role).Scan(&since)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return queries.InboxView{}, fmt.Errorf("messages persistence: read inbox cursor %s/%s: %w", product, query.Role, err)
	}
	cursorValue := int64(0)
	if since != nil {
		cursorValue = *since
	}

	baseFilter := `product = $1 AND (role = $2 OR role = 'ALL')`
	var storeVersion int64
	versionQuery := fmt.Sprintf(`SELECT COALESCE(MAX(version), 0) FROM %s WHERE %s`, s.names.inbox, baseFilter)
	if err := tx.QueryRow(ctx, versionQuery, product, query.Role).Scan(&storeVersion); err != nil {
		return queries.InboxView{}, fmt.Errorf("messages persistence: read inbox store version %s/%s: %w", product, query.Role, err)
	}

	cursorFilter := ""
	arguments := []any{product, query.Role}
	if since != nil {
		cursorFilter = ` AND "timestamp" > $3`
		arguments = append(arguments, *since)
	}
	rowsQuery := fmt.Sprintf(`SELECT message_id, COALESCE(source_product, product), COALESCE("from", ''),
		"timestamp", COALESCE(text, '') FROM %s WHERE %s%s
		ORDER BY "timestamp" ASC, message_id ASC`, s.names.inbox, baseFilter, cursorFilter)
	rows, err := tx.Query(ctx, rowsQuery, arguments...)
	if err != nil {
		return queries.InboxView{}, fmt.Errorf("messages persistence: select inbox %s/%s: %w", product, query.Role, err)
	}
	messages := make([]queries.InboxItemView, 0)
	for rows.Next() {
		var row queries.InboxItemView
		if err := rows.Scan(&row.MessageID, &row.Product, &row.From, &row.Timestamp, &row.Text); err != nil {
			rows.Close()
			return queries.InboxView{}, fmt.Errorf("messages persistence: scan inbox %s/%s: %w", product, query.Role, err)
		}
		messages = append(messages, row)
	}
	rowsErr := rows.Err()
	rows.Close()
	if rowsErr != nil {
		return queries.InboxView{}, fmt.Errorf("messages persistence: iterate inbox %s/%s: %w", product, query.Role, rowsErr)
	}

	readUpTo := cursorValue
	if len(messages) > 0 {
		readUpTo = messages[len(messages)-1].Timestamp
	}
	if len(messages) > 0 && readUpTo > cursorValue {
		advanceQuery := fmt.Sprintf(`INSERT INTO %s (product, role, last_read_at) VALUES ($1, $2, $3)
			ON CONFLICT (lower(product), lower(role)) DO UPDATE
			SET last_read_at = GREATEST(last_read.last_read_at, EXCLUDED.last_read_at)
			WHERE last_read.last_read_at < EXCLUDED.last_read_at`, s.names.lastRead)
		if _, err := tx.Exec(ctx, advanceQuery, product, query.Role, readUpTo); err != nil {
			return queries.InboxView{}, fmt.Errorf("messages persistence: advance inbox cursor %s/%s: %w", product, query.Role, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return queries.InboxView{}, fmt.Errorf("messages persistence: commit inbox query %s/%s: %w", product, query.Role, err)
	}
	return queries.InboxView{
		Role: query.Role, Product: query.Product, Since: since, ReadUpTo: readUpTo,
		StoreVersion: storeVersion, Messages: messages,
	}, nil
}

// ReadCursor reads an exact product/role cursor. It never writes last_read.
func (s *QueryStore) ReadCursor(ctx context.Context, product, role string) (*int64, error) {
	if err := s.validateContext(ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(role) == "" {
		return nil, queries.ErrRoleRequired
	}
	if strings.TrimSpace(product) == "" {
		return nil, queries.ErrProductRequired
	}
	query := fmt.Sprintf(`SELECT last_read_at FROM %s WHERE product = $1 AND role = $2`, s.names.lastRead)
	var lastReadAt *int64
	err := s.pool.QueryRow(ctx, query, product, role).Scan(&lastReadAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("messages persistence: read cursor %s/%s: %w", product, role, err)
	}
	return lastReadAt, nil
}

// Recent selects messages strictly newer than Since, optionally with an exact
// product, takes the latest N in descending order, and returns that page ascending.
func (s *QueryStore) Recent(ctx context.Context, query queries.RecentQuery) ([]queries.SummaryItemView, error) {
	if err := s.validateContext(ctx); err != nil {
		return nil, err
	}
	if query.Limit <= 0 {
		query.Limit = queries.DefaultRecentLimit
	}
	filter := `"timestamp" > $1`
	arguments := []any{query.Since}
	if strings.TrimSpace(query.Product) != "" {
		arguments = append(arguments, query.Product)
		filter += fmt.Sprintf(` AND product = $%d`, len(arguments))
	}
	arguments = append(arguments, query.Limit)
	statement := fmt.Sprintf(`SELECT id, product, role, "timestamp", "to", text FROM (
		SELECT id, product, role, "timestamp", "to", text FROM %[1]s
		WHERE %[2]s ORDER BY "timestamp" DESC, id DESC LIMIT $%[3]d
	) AS recent ORDER BY "timestamp" ASC, id ASC`, s.names.messages, filter, len(arguments))
	rows, err := s.pool.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, fmt.Errorf("messages persistence: recent messages: %w", err)
	}
	defer rows.Close()

	result := make([]queries.SummaryItemView, 0)
	for rows.Next() {
		var row queries.SummaryItemView
		var recipientsJSON []byte
		if err := rows.Scan(&row.MessageID, &row.Product, &row.From, &row.Timestamp, &recipientsJSON, &row.Text); err != nil {
			return nil, fmt.Errorf("messages persistence: scan recent message: %w", err)
		}
		if err := json.Unmarshal(recipientsJSON, &row.To); err != nil {
			return nil, fmt.Errorf("messages persistence: decode recent recipients %s: %w", row.MessageID, err)
		}
		if row.To == nil {
			row.To = make([]queries.AddresseeView, 0)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("messages persistence: iterate recent messages: %w", err)
	}
	return result, nil
}

// Search applies text/from/product/timestamp filters in PostgreSQL. When To is
// present, it decodes recipients and applies the current case-insensitive matcher
// after those SQL filters but before Limit. Results are latest first.
func (s *QueryStore) Search(ctx context.Context, query queries.SearchQuery) ([]queries.MessageView, error) {
	if err := s.validateContext(ctx); err != nil {
		return nil, err
	}
	if query.Limit <= 0 {
		query.Limit = queries.DefaultSearchLimit
	}
	filter := "TRUE"
	arguments := make([]any, 0, 5)
	if strings.TrimSpace(query.Text) != "" {
		arguments = append(arguments, query.Text)
		filter += fmt.Sprintf(` AND strpos(text, $%d) > 0`, len(arguments))
	}
	if strings.TrimSpace(query.From) != "" {
		arguments = append(arguments, query.From)
		filter += fmt.Sprintf(` AND role = $%d`, len(arguments))
	}
	if strings.TrimSpace(query.Product) != "" {
		arguments = append(arguments, query.Product)
		filter += fmt.Sprintf(` AND product = $%d`, len(arguments))
	}
	if query.Timestamp != nil {
		arguments = append(arguments, *query.Timestamp)
		filter += fmt.Sprintf(` AND "timestamp" = $%d`, len(arguments))
	}

	hasAddresseeFilter := strings.TrimSpace(query.To) != ""
	if !hasAddresseeFilter {
		arguments = append(arguments, query.Limit)
		filter += fmt.Sprintf(` ORDER BY "timestamp" DESC, id DESC LIMIT $%d`, len(arguments))
	} else {
		filter += ` ORDER BY "timestamp" DESC, id DESC`
	}
	statement := fmt.Sprintf(`SELECT id, product, role, "timestamp", "to", text,
		attachments, reply_to, extended_fields, read_receipts FROM %s WHERE %s`, s.names.messages, filter)
	rows, err := s.pool.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, fmt.Errorf("messages persistence: search messages: %w", err)
	}
	defer rows.Close()

	result := make([]queries.MessageView, 0)
	for rows.Next() {
		var row queries.MessageView
		var recipientsJSON, attachmentsJSON, fieldsJSON, receiptsJSON []byte
		if err := rows.Scan(&row.ID, &row.Product, &row.Role, &row.Timestamp, &recipientsJSON, &row.Text,
			&attachmentsJSON, &row.ReplyTo, &fieldsJSON, &receiptsJSON); err != nil {
			return nil, fmt.Errorf("messages persistence: scan search message: %w", err)
		}
		if err := json.Unmarshal(recipientsJSON, &row.To); err != nil {
			return nil, fmt.Errorf("messages persistence: decode search recipients %s: %w", row.ID, err)
		}
		if hasAddresseeFilter && !matchesAnyAddressee(row.To, query.To) {
			continue
		}
		if err := json.Unmarshal(attachmentsJSON, &row.Attachments); err != nil {
			return nil, fmt.Errorf("messages persistence: decode search attachments %s: %w", row.ID, err)
		}
		if err := json.Unmarshal(fieldsJSON, &row.ExtendedFields); err != nil {
			return nil, fmt.Errorf("messages persistence: decode search extended fields %s: %w", row.ID, err)
		}
		if err := json.Unmarshal(receiptsJSON, &row.ReadReceipts); err != nil {
			return nil, fmt.Errorf("messages persistence: decode search read receipts %s: %w", row.ID, err)
		}
		normalizeQueryMessage(&row)
		result = append(result, row)
		if len(result) == query.Limit {
			break
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("messages persistence: iterate search messages: %w", err)
	}
	return result, nil
}

// LastTimestamp returns MAX(messages.timestamp), or zero for an empty projection.
func (s *QueryStore) LastTimestamp(ctx context.Context) (int64, error) {
	if err := s.validateContext(ctx); err != nil {
		return 0, err
	}
	query := fmt.Sprintf(`SELECT COALESCE(MAX("timestamp"), 0) FROM %s`, s.names.messages)
	var value int64
	if err := s.pool.QueryRow(ctx, query).Scan(&value); err != nil {
		return 0, fmt.Errorf("messages persistence: last timestamp: %w", err)
	}
	return value, nil
}

func (s *QueryStore) validateContext(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return errors.New("messages persistence: query store is not initialized")
	}
	if ctx == nil {
		return queries.ErrNilContext
	}
	return nil
}

func matchesAnyAddressee(items []queries.AddresseeView, filter string) bool {
	for _, item := range items {
		if queries.MatchesAddressee(item, filter) {
			return true
		}
	}
	return false
}

func normalizeQueryMessage(message *queries.MessageView) {
	if message.To == nil {
		message.To = make([]queries.AddresseeView, 0)
	}
	if message.Attachments == nil {
		message.Attachments = make([]uuid.UUID, 0)
	}
	if message.ExtendedFields == nil {
		message.ExtendedFields = make(map[string]string)
	}
	if message.ReadReceipts == nil {
		message.ReadReceipts = make([]queries.ReadReceiptView, 0)
	}
}

var _ queries.InboxStore = (*QueryStore)(nil)
var _ queries.ReadCursorStore = (*QueryStore)(nil)
var _ queries.RecentStore = (*QueryStore)(nil)
var _ queries.SearchStore = (*QueryStore)(nil)
var _ queries.LastTimestampStore = (*QueryStore)(nil)
