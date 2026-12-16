// Package commands implements the current BC-Messages SendMessage,
// AddAttachment, and ReadMessage application services. Every command checks its
// non-Nil correlation token before execution. Infrastructure failures trigger a
// cancellation-independent token recheck so a committed event is acknowledged
// with its original aggregate ID rather than duplicated or reported as lost.
//
// The package performs no authorization, recipient expansion, or transport
// work. The HTTP adapter maps the internal not-found marker to 404 and all other
// domain Exceptions to 400; infrastructure errors remain errors for HTTP 500.
package commands
