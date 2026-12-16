// Package runtime composes the standalone current BC-Messages HTTP slice. It
// wires the DotNetV1 full Event Store, domain rehydrator, synchronous durable
// append/projector bus, AggregateOperations, command services, projection-backed
// query services, HTTP handler, and clean rebuild service over caller-owned
// PostgreSQL command and read pools.
//
// New and NewWithPools perform no schema initialization or production migration;
// InitializeSchemas is the explicit startup helper. cmd/messages is the
// standalone BudgetCQRS host; this package does not modify cmd/chat or cut over
// the legacy runtime. Authorization, ALL expansion, SSE/notifications, metrics,
// outbox/integration transport, deployment guarantees, and service-level DoD
// claims remain out of scope.
package runtime
