// Package persistence provides the current BC-Messages PostgreSQL command and
// durable projection lifecycle. It is composed by internal/messages/runtime;
// the legacy cmd/chat runtime remains separate.
//
// AggregateOperations uses tacticalpatterns.AggregateExecutor with the messages
// AggregateModelRepository/Rehydrator composition supplied by its caller.
// DurableEventBus is an events.DomainEventHandler intended for
// SubscribeDurable: it appends with SaveEventExpected and then calls the same
// Projector.Apply used by commandpostgres.RebuildService. The append transaction
// commits before the separate projection transaction begins; append+projection
// are explicitly NOT one transaction. A projection error is returned while the
// committed event remains available for Apply retry or clean rebuild.
//
// The projector keeps full versioned Message snapshots and query-ready JSONB /
// scalar fields, one inbox row per concrete or literal ALL addressee, and the
// operational last_read cursor. Apply is atomic across those writes. Reset clears
// messages and inbox but deliberately preserves last_read. Cursor values can be
// advanced by future query operations and therefore cannot be recreated from
// Event Store alone. ReadMessage projection advances a matching cursor only with
// GREATEST, so rebuild cannot move it backwards.
//
// QueryStore implements the application queries' Inbox, ReadCursor, Recent,
// Search, and LastTimestamp ports solely through these read models. Inbox cursor
// reads, row selection, StoreVersion calculation, and conditional advancement are
// transactional. ReadCursor never writes. Search applies its addressee matcher
// after other SQL filters but before limiting. No query path reads the Event Store.
//
// Deferred at service scope: ALL expansion and author exclusion, authorization,
// notification/SSE, integration/outbox transport, command retry idempotency,
// legacy runtime cutover, and service-level deployment guarantees.
package persistence
