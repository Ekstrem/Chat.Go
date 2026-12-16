// Package queries implements the five current BC-Messages application queries:
// Inbox, ReadCursor, Recent, Search, and LastTimestamp.
//
// The package contains only DTOs, small read-store ports, validation, and query
// semantics. Its services depend neither on the Event Store nor on PostgreSQL.
// The persistence package supplies a PostgreSQL implementation of every port.
// Constructors are deliberately independent of HTTP so a later transport can
// map ErrRoleRequired and ErrProductRequired to its request-validation response.
package queries
