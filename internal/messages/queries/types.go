package queries

import (
	"context"

	"github.com/google/uuid"
)

const (
	// DefaultRecentLimit is used by Recent when Limit is zero or negative.
	DefaultRecentLimit = 200
	// DefaultSearchLimit is used by Search when Limit is zero or negative.
	DefaultSearchLimit = 100
)

// InboxQuery reads direct and same-product ALL rows newer than the independent
// cursor for Role and Product. Both fields are required by the current API.
type InboxQuery struct {
	Role    string
	Product string
}

// InboxItemView is the message content exposed by an inbox response. Product is
// the sender's source product, not the recipient routing product.
type InboxItemView struct {
	MessageID uuid.UUID `json:"messageId"`
	Product   string    `json:"product"`
	From      string    `json:"from"`
	Timestamp int64     `json:"timestamp"`
	Text      string    `json:"text"`
}

// InboxView reports the cursor before and after a read. Since is null when the
// product/role pair has no cursor. StoreVersion is MAX(inbox.version) over the
// recipient base query before applying Since.
type InboxView struct {
	Role         string          `json:"role"`
	Product      string          `json:"product"`
	Since        *int64          `json:"since"`
	ReadUpTo     int64           `json:"readUpTo"`
	StoreVersion int64           `json:"storeVersion"`
	Messages     []InboxItemView `json:"messages"`
}

// ReadCursorQuery identifies one independent operational read cursor.
type ReadCursorQuery struct {
	Role    string
	Product string
}

// ReadCursorView contains only cursor metadata. LastReadAt is null when no
// cursor row exists; executing this query never creates or advances one.
type ReadCursorView struct {
	Product    string `json:"product"`
	Role       string `json:"role"`
	LastReadAt *int64 `json:"lastReadAt"`
}

// RecentQuery selects messages strictly newer than Since. A whitespace Product
// means all products; otherwise Product is an exact, case-sensitive SQL filter.
type RecentQuery struct {
	Since   int64
	Limit   int
	Product string
}

// SummaryItemView is one item in a Recent response.
type SummaryItemView struct {
	MessageID uuid.UUID       `json:"messageId"`
	Product   string          `json:"product"`
	From      string          `json:"from"`
	To        []AddresseeView `json:"to"`
	Timestamp int64           `json:"timestamp"`
	Text      string          `json:"text"`
}

// SummaryView contains the latest matching Recent page in chronological order.
type SummaryView struct {
	Product  string            `json:"product,omitempty"`
	Since    int64             `json:"since"`
	Messages []SummaryItemView `json:"messages"`
}

// SearchQuery filters the message projection. Text is a case-sensitive contains
// filter; From and Product are exact; Timestamp is exact when non-nil. To uses
// MatchesAddressee after the other SQL filters and before the result limit.
type SearchQuery struct {
	Text      string
	To        string
	From      string
	Product   string
	Limit     int
	Timestamp *int64
}

// AddresseeView identifies a recipient role in the recipient's product.
type AddresseeView struct {
	Product string `json:"product"`
	Role    string `json:"role"`
}

// ReadReceiptView is one concrete product/role read receipt.
type ReadReceiptView struct {
	Product string `json:"product"`
	Role    string `json:"role"`
	Moment  int64  `json:"moment"`
}

// MessageView is the full current Search DTO, including attachments, reply,
// opaque extended fields, and read receipts. Store-only snapshot and command
// metadata are intentionally not exposed.
type MessageView struct {
	ID             uuid.UUID         `json:"id"`
	Product        string            `json:"product"`
	Role           string            `json:"role"`
	Timestamp      int64             `json:"timestamp"`
	To             []AddresseeView   `json:"to"`
	Text           string            `json:"text"`
	Attachments    []uuid.UUID       `json:"attachments"`
	ReplyTo        *uuid.UUID        `json:"replyTo"`
	ExtendedFields map[string]string `json:"extendedFields"`
	ReadReceipts   []ReadReceiptView `json:"readReceipts"`
}

// InboxStore atomically reads an inbox page and advances only its product/role
// cursor when returned rows make ReadUpTo increase.
type InboxStore interface {
	Inbox(ctx context.Context, query InboxQuery) (InboxView, error)
}

// ReadCursorStore reads one cursor without performing any write.
type ReadCursorStore interface {
	ReadCursor(ctx context.Context, product, role string) (*int64, error)
}

// RecentStore returns the latest limited page in ascending timestamp order.
type RecentStore interface {
	Recent(ctx context.Context, query RecentQuery) ([]SummaryItemView, error)
}

// SearchStore returns full matching messages in descending timestamp order.
type SearchStore interface {
	Search(ctx context.Context, query SearchQuery) ([]MessageView, error)
}

// LastTimestampStore derives MAX(messages.timestamp), returning zero if empty.
type LastTimestampStore interface {
	LastTimestamp(ctx context.Context) (int64, error)
}
