package queries

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type inboxStoreFunc func(context.Context, InboxQuery) (InboxView, error)

func (f inboxStoreFunc) Inbox(ctx context.Context, query InboxQuery) (InboxView, error) {
	return f(ctx, query)
}

type readCursorStoreFunc func(context.Context, string, string) (*int64, error)

func (f readCursorStoreFunc) ReadCursor(ctx context.Context, product, role string) (*int64, error) {
	return f(ctx, product, role)
}

type recentStoreFunc func(context.Context, RecentQuery) ([]SummaryItemView, error)

func (f recentStoreFunc) Recent(ctx context.Context, query RecentQuery) ([]SummaryItemView, error) {
	return f(ctx, query)
}

type searchStoreFunc func(context.Context, SearchQuery) ([]MessageView, error)

func (f searchStoreFunc) Search(ctx context.Context, query SearchQuery) ([]MessageView, error) {
	return f(ctx, query)
}

type lastTimestampStoreFunc func(context.Context) (int64, error)

func (f lastTimestampStoreFunc) LastTimestamp(ctx context.Context) (int64, error) {
	return f(ctx)
}

func TestInboxAndReadCursorValidateControllerRequiredIdentity(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		query InboxQuery
		want  error
	}{
		{name: "role", query: InboxQuery{Product: "Chat"}, want: ErrRoleRequired},
		{name: "product", query: InboxQuery{Role: "@DO"}, want: ErrProductRequired},
		{name: "whitespace product", query: InboxQuery{Role: "@DO", Product: " \t"}, want: ErrProductRequired},
	} {
		t.Run("inbox "+test.name, func(t *testing.T) {
			called := false
			service, err := NewInboxService(inboxStoreFunc(func(context.Context, InboxQuery) (InboxView, error) {
				called = true
				return InboxView{}, nil
			}))
			if err != nil {
				t.Fatalf("NewInboxService() error = %v", err)
			}
			if _, err := service.Query(context.Background(), test.query); !errors.Is(err, test.want) {
				t.Fatalf("Query() error = %v, want %v", err, test.want)
			}
			if called {
				t.Fatal("invalid inbox query reached the store")
			}
		})
	}

	for _, test := range []struct {
		name  string
		query ReadCursorQuery
		want  error
	}{
		{name: "role", query: ReadCursorQuery{Product: "Chat"}, want: ErrRoleRequired},
		{name: "product", query: ReadCursorQuery{Role: "@DO"}, want: ErrProductRequired},
	} {
		t.Run("cursor "+test.name, func(t *testing.T) {
			called := false
			service, err := NewReadCursorService(readCursorStoreFunc(func(context.Context, string, string) (*int64, error) {
				called = true
				return nil, nil
			}))
			if err != nil {
				t.Fatalf("NewReadCursorService() error = %v", err)
			}
			if _, err := service.Query(context.Background(), test.query); !errors.Is(err, test.want) {
				t.Fatalf("Query() error = %v, want %v", err, test.want)
			}
			if called {
				t.Fatal("invalid cursor query reached the store")
			}
		})
	}
}

func TestRecentAndSearchNormalizeNonPositiveLimitsBeforeStore(t *testing.T) {
	t.Parallel()

	for _, limit := range []int{0, -1} {
		recent, err := NewRecentService(recentStoreFunc(func(_ context.Context, query RecentQuery) ([]SummaryItemView, error) {
			if query.Limit != DefaultRecentLimit {
				t.Fatalf("Recent store limit = %d, want %d", query.Limit, DefaultRecentLimit)
			}
			return nil, nil
		}))
		if err != nil {
			t.Fatalf("NewRecentService() error = %v", err)
		}
		view, err := recent.Query(context.Background(), RecentQuery{Since: 42, Limit: limit, Product: "Chat"})
		if err != nil {
			t.Fatalf("Recent.Query() error = %v", err)
		}
		if view.Since != 42 || view.Product != "Chat" || view.Messages == nil {
			t.Fatalf("Recent view = %#v, want populated metadata and non-nil empty messages", view)
		}

		search, err := NewSearchService(searchStoreFunc(func(_ context.Context, query SearchQuery) ([]MessageView, error) {
			if query.Limit != DefaultSearchLimit {
				t.Fatalf("Search store limit = %d, want %d", query.Limit, DefaultSearchLimit)
			}
			return nil, nil
		}))
		if err != nil {
			t.Fatalf("NewSearchService() error = %v", err)
		}
		messages, err := search.Query(context.Background(), SearchQuery{Limit: limit})
		if err != nil {
			t.Fatalf("Search.Query() error = %v", err)
		}
		if messages == nil {
			t.Fatal("Search.Query() returned a nil slice, want an empty JSON array")
		}
	}
}

func TestServicesReturnCurrentDTOsAndPreserveStoreErrors(t *testing.T) {
	t.Parallel()
	storeErr := errors.New("forced read store failure")
	cursorValue := int64(123)

	inbox, err := NewInboxService(inboxStoreFunc(func(_ context.Context, query InboxQuery) (InboxView, error) {
		return InboxView{Role: query.Role, Product: query.Product}, nil
	}))
	if err != nil {
		t.Fatalf("NewInboxService() error = %v", err)
	}
	inboxView, err := inbox.Query(context.Background(), InboxQuery{Role: "@DO", Product: "Chat"})
	if err != nil || inboxView.Messages == nil {
		t.Fatalf("Inbox.Query() = %#v, %v; want non-nil messages", inboxView, err)
	}

	cursor, err := NewReadCursorService(readCursorStoreFunc(func(_ context.Context, product, role string) (*int64, error) {
		if product != "Chat" || role != "@DO" {
			t.Fatalf("cursor store identity = %q/%q", product, role)
		}
		return &cursorValue, nil
	}))
	if err != nil {
		t.Fatalf("NewReadCursorService() error = %v", err)
	}
	cursorView, err := cursor.Query(context.Background(), ReadCursorQuery{Role: "@DO", Product: "Chat"})
	if err != nil || cursorView.LastReadAt == nil || *cursorView.LastReadAt != cursorValue {
		t.Fatalf("ReadCursor.Query() = %#v, %v", cursorView, err)
	}

	errorTests := []struct {
		name string
		call func() error
	}{
		{name: "inbox", call: func() error {
			service, newErr := NewInboxService(inboxStoreFunc(func(context.Context, InboxQuery) (InboxView, error) {
				return InboxView{}, storeErr
			}))
			if newErr != nil {
				return newErr
			}
			_, queryErr := service.Query(context.Background(), InboxQuery{Role: "@DO", Product: "Chat"})
			return queryErr
		}},
		{name: "read cursor", call: func() error {
			service, newErr := NewReadCursorService(readCursorStoreFunc(func(context.Context, string, string) (*int64, error) {
				return nil, storeErr
			}))
			if newErr != nil {
				return newErr
			}
			_, queryErr := service.Query(context.Background(), ReadCursorQuery{Role: "@DO", Product: "Chat"})
			return queryErr
		}},
		{name: "recent", call: func() error {
			service, newErr := NewRecentService(recentStoreFunc(func(context.Context, RecentQuery) ([]SummaryItemView, error) {
				return nil, storeErr
			}))
			if newErr != nil {
				return newErr
			}
			_, queryErr := service.Query(context.Background(), RecentQuery{})
			return queryErr
		}},
		{name: "search", call: func() error {
			service, newErr := NewSearchService(searchStoreFunc(func(context.Context, SearchQuery) ([]MessageView, error) {
				return nil, storeErr
			}))
			if newErr != nil {
				return newErr
			}
			_, queryErr := service.Query(context.Background(), SearchQuery{})
			return queryErr
		}},
		{name: "last timestamp", call: func() error {
			service, newErr := NewLastTimestampService(lastTimestampStoreFunc(func(context.Context) (int64, error) {
				return 0, storeErr
			}))
			if newErr != nil {
				return newErr
			}
			_, queryErr := service.Query(context.Background())
			return queryErr
		}},
	}
	for _, test := range errorTests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.call(); !errors.Is(err, storeErr) {
				t.Fatalf("service error = %v, want wrapped store error", err)
			}
		})
	}
}

func TestServiceConstructorsRejectNilStores(t *testing.T) {
	t.Parallel()

	constructors := []struct {
		name string
		call func() error
	}{
		{name: "inbox", call: func() error { _, err := NewInboxService(nil); return err }},
		{name: "read cursor", call: func() error { _, err := NewReadCursorService(nil); return err }},
		{name: "recent", call: func() error { _, err := NewRecentService(nil); return err }},
		{name: "search", call: func() error { _, err := NewSearchService(nil); return err }},
		{name: "last timestamp", call: func() error { _, err := NewLastTimestampService(nil); return err }},
	}
	for _, constructor := range constructors {
		t.Run(constructor.name, func(t *testing.T) {
			if err := constructor.call(); err == nil {
				t.Fatal("constructor accepted a nil store")
			}
		})
	}
}

func TestCurrentQueryDTOMarshalNamesAndFullMessageContent(t *testing.T) {
	t.Parallel()

	attachment := uuid.New()
	reply := uuid.New()
	message := MessageView{
		ID: uuid.New(), Product: "Chat", Role: "@BE", Timestamp: 100,
		To: []AddresseeView{{Product: "Chat", Role: "@DO"}}, Text: "payload",
		Attachments: []uuid.UUID{attachment}, ReplyTo: &reply,
		ExtendedFields: map[string]string{"priority": "high"},
		ReadReceipts:   []ReadReceiptView{{Product: "Chat", Role: "@DO", Moment: 200}},
	}
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("json.Marshal(MessageView) error = %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("json.Unmarshal(MessageView) error = %v", err)
	}
	for _, name := range []string{"id", "product", "role", "timestamp", "to", "text", "attachments", "replyTo", "extendedFields", "readReceipts"} {
		if _, exists := fields[name]; !exists {
			t.Errorf("MessageView JSON lacks %q: %s", name, encoded)
		}
	}
	if !reflect.DeepEqual(fields["extendedFields"], map[string]any{"priority": "high"}) {
		t.Fatalf("extendedFields = %#v", fields["extendedFields"])
	}

	inboxJSON, err := json.Marshal(InboxView{Role: "@DO", Product: "Chat", Messages: []InboxItemView{}})
	if err != nil {
		t.Fatalf("json.Marshal(InboxView) error = %v", err)
	}
	for _, fragment := range []string{`"since":null`, `"readUpTo":0`, `"storeVersion":0`, `"messages":[]`} {
		if !strings.Contains(string(inboxJSON), fragment) {
			t.Errorf("InboxView JSON %s lacks %s", inboxJSON, fragment)
		}
	}
}
