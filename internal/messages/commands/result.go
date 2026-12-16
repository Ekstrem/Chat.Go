package commands

import (
	"strings"

	"github.com/google/uuid"
)

// Result is the complete public JSON contract of a BC-Messages command.
// notFound is transport metadata only and deliberately has no JSON field.
type Result struct {
	Success   bool      `json:"success"`
	MessageID uuid.UUID `json:"messageId"`
	Reasons   []string  `json:"reasons"`

	notFound bool
}

// IsNotFound lets HTTP select 404 without exposing the marker in JSON.
func (r Result) IsNotFound() bool { return r.notFound }

// NewSuccess constructs a successful result, including optional warnings.
func NewSuccess(messageID uuid.UUID, warnings []string) Result {
	return Result{Success: true, MessageID: messageID, Reasons: cleanReasons(warnings)}
}

// NewFailure constructs a domain rejection. Reasons are always a non-nil slice.
func NewFailure(reasons []string) Result {
	return Result{Reasons: cleanReasons(reasons)}
}

// NewNotFound constructs a missing-message result for HTTP 404 mapping.
func NewNotFound(reason string) Result {
	return Result{Reasons: cleanReasons([]string{reason}), notFound: true}
}

func cleanReasons(reasons []string) []string {
	cleaned := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		if strings.TrimSpace(reason) != "" {
			cleaned = append(cleaned, reason)
		}
	}
	return cleaned
}
