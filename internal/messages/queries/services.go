package queries

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/uuid"
)

var (
	// ErrRoleRequired reports an empty or whitespace-only inbox/cursor role.
	ErrRoleRequired = errors.New("messages queries: role is required")
	// ErrProductRequired reports an empty or whitespace-only inbox/cursor product.
	ErrProductRequired = errors.New("messages queries: product is required")
	// ErrNilContext reports a nil context, which pgx and application ports reject.
	ErrNilContext = errors.New("messages queries: context is nil")
)

// InboxService implements the cursor-advancing Messages.ReadInbox use case.
type InboxService struct {
	store InboxStore
}

// NewInboxService validates the read-store port without performing I/O.
func NewInboxService(store InboxStore) (*InboxService, error) {
	if isNilStore(store) {
		return nil, errors.New("messages queries: inbox store is nil")
	}
	return &InboxService{store: store}, nil
}

// Query returns only rows for the requested product addressed to Role or ALL.
// The store advances the cursor only when rows exist and ReadUpTo increases.
func (s *InboxService) Query(ctx context.Context, query InboxQuery) (InboxView, error) {
	if ctx == nil {
		return InboxView{}, ErrNilContext
	}
	if err := validateIdentity(query.Role, query.Product); err != nil {
		return InboxView{}, err
	}
	view, err := s.store.Inbox(ctx, query)
	if err != nil {
		return InboxView{}, fmt.Errorf("messages queries: inbox: %w", err)
	}
	view.Role = query.Role
	view.Product = query.Product
	if view.Messages == nil {
		view.Messages = make([]InboxItemView, 0)
	}
	return view, nil
}

// ReadCursorService implements the side-effect-free Messages.ReadCursor use case.
type ReadCursorService struct {
	store ReadCursorStore
}

// NewReadCursorService validates the cursor read-store port.
func NewReadCursorService(store ReadCursorStore) (*ReadCursorService, error) {
	if isNilStore(store) {
		return nil, errors.New("messages queries: read cursor store is nil")
	}
	return &ReadCursorService{store: store}, nil
}

// Query returns the exact product/role cursor and never creates or advances it.
func (s *ReadCursorService) Query(ctx context.Context, query ReadCursorQuery) (ReadCursorView, error) {
	if ctx == nil {
		return ReadCursorView{}, ErrNilContext
	}
	if err := validateIdentity(query.Role, query.Product); err != nil {
		return ReadCursorView{}, err
	}
	lastReadAt, err := s.store.ReadCursor(ctx, query.Product, query.Role)
	if err != nil {
		return ReadCursorView{}, fmt.Errorf("messages queries: read cursor: %w", err)
	}
	return ReadCursorView{Product: query.Product, Role: query.Role, LastReadAt: lastReadAt}, nil
}

// RecentService implements Messages.Recent using only the message read model.
type RecentService struct {
	store RecentStore
}

// NewRecentService validates the recent read-store port.
func NewRecentService(store RecentStore) (*RecentService, error) {
	if isNilStore(store) {
		return nil, errors.New("messages queries: recent store is nil")
	}
	return &RecentService{store: store}, nil
}

// Query returns the latest N rows newer than Since, ordered ascending for
// display. Non-positive limits become DefaultRecentLimit.
func (s *RecentService) Query(ctx context.Context, query RecentQuery) (SummaryView, error) {
	if ctx == nil {
		return SummaryView{}, ErrNilContext
	}
	if query.Limit <= 0 {
		query.Limit = DefaultRecentLimit
	}
	rows, err := s.store.Recent(ctx, query)
	if err != nil {
		return SummaryView{}, fmt.Errorf("messages queries: recent: %w", err)
	}
	if rows == nil {
		rows = make([]SummaryItemView, 0)
	}
	for index := range rows {
		if rows[index].To == nil {
			rows[index].To = make([]AddresseeView, 0)
		}
	}
	return SummaryView{Since: query.Since, Product: query.Product, Messages: rows}, nil
}

// SearchService implements Messages.Search using only the message read model.
type SearchService struct {
	store SearchStore
}

// NewSearchService validates the search read-store port.
func NewSearchService(store SearchStore) (*SearchService, error) {
	if isNilStore(store) {
		return nil, errors.New("messages queries: search store is nil")
	}
	return &SearchService{store: store}, nil
}

// Query returns the latest matching messages first. Non-positive limits become
// DefaultSearchLimit. Addressee filtering is performed by the read store after
// all other SQL filters but before applying the limit.
func (s *SearchService) Query(ctx context.Context, query SearchQuery) ([]MessageView, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	if query.Limit <= 0 {
		query.Limit = DefaultSearchLimit
	}
	rows, err := s.store.Search(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("messages queries: search: %w", err)
	}
	if rows == nil {
		rows = make([]MessageView, 0)
	}
	for index := range rows {
		normalizeMessage(&rows[index])
	}
	return rows, nil
}

// LastTimestampService implements Messages.LastTimestamp as a read-model MAX.
type LastTimestampService struct {
	store LastTimestampStore
}

// NewLastTimestampService validates the timestamp read-store port.
func NewLastTimestampService(store LastTimestampStore) (*LastTimestampService, error) {
	if isNilStore(store) {
		return nil, errors.New("messages queries: last timestamp store is nil")
	}
	return &LastTimestampService{store: store}, nil
}

// Query returns MAX(messages.timestamp), or zero for an empty projection.
func (s *LastTimestampService) Query(ctx context.Context) (int64, error) {
	if ctx == nil {
		return 0, ErrNilContext
	}
	value, err := s.store.LastTimestamp(ctx)
	if err != nil {
		return 0, fmt.Errorf("messages queries: last timestamp: %w", err)
	}
	return value, nil
}

func validateIdentity(role, product string) error {
	if strings.TrimSpace(role) == "" {
		return ErrRoleRequired
	}
	if strings.TrimSpace(product) == "" {
		return ErrProductRequired
	}
	return nil
}

func normalizeMessage(message *MessageView) {
	if message.To == nil {
		message.To = make([]AddresseeView, 0)
	}
	if message.Attachments == nil {
		message.Attachments = make([]uuid.UUID, 0)
	}
	if message.ExtendedFields == nil {
		message.ExtendedFields = make(map[string]string)
	}
	if message.ReadReceipts == nil {
		message.ReadReceipts = make([]ReadReceiptView, 0)
	}
}

func isNilStore(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
