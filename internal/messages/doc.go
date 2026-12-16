// Package messages implements the current BC-Messages Message aggregate. It
// ports SendMessage, AddAttachment and ReadMessage from the active .NET
// Chat.Messages implementation. It is separate from the legacy support-chat
// domain and is composed into a standalone HTTP process by cmd/messages.
//
// Typed value-object JSON envelopes and replay of commandpostgres.DomainEventEntry
// are available as narrowly scoped ports. The surrounding packages add HTTP,
// PostgreSQL persistence, projections, durable delivery and the standalone
// runtime; those layers are intentionally separate from this domain package.
// Callers use the returned result.OperationData old/new *AnemicModel snapshots
// and events.NewDomainEventFromResultChecked to check publishability.
//
// Authorization, BC-Registry alias resolution, SSE/notification delivery,
// metrics and cross-service transports are not part of this slice.
//
// Registry alias plan (deferred): a future BC-Registry adapter may resolve role
// or product aliases to canonical values before invoking SendMessage or
// ReadMessage. The aggregate boundary will continue to accept and store only
// canonical recipient (Product, Role) pairs; explicit recipient products,
// first-seen order, and case-insensitive deduplication must survive that
// resolution. Alias lookup, ALL expansion/author exclusion, authorization, and
// persistence of registry snapshots intentionally do not belong to this slice.
package messages
