package readmodel

import (
	"time"

	"github.com/google/uuid"
)

// ChatReadModel — материализованное представление чата (проекция).
type ChatReadModel struct {
	ID              uuid.UUID  `json:"id"`
	UserID          uuid.UUID  `json:"userId"`
	SessionID       int        `json:"sessionId"`
	ActorLogin      string     `json:"actorLogin"`
	ActorType       string     `json:"actorType"`
	OperatorLogin   string     `json:"operatorLogin"`
	LastMessageText string     `json:"lastMessageText"`
	MessageCount    int        `json:"messageCount"`
	Status          string     `json:"status"`
	FeedbackText    string     `json:"feedbackText"`
	FeedbackValue   *byte      `json:"feedbackValue"`
	LastCommand     string     `json:"lastCommand"`
	Version         int64      `json:"version"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}
