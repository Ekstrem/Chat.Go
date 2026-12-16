// Package httpapi exposes only the current BC-Messages HTTP slice:
// SendMessage, AddAttachment, ReadMessage, Inbox, ReadCursor, Recent, Search,
// LastTimestamp, and /hc. Query endpoints depend on application query services,
// never on an Event Store. Authorization claims, ALL expansion, SSE, metrics,
// and legacy runtime routing are intentionally outside this package.
package httpapi
