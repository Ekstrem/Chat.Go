package application

import "github.com/google/uuid"

// ChatOperationResult — DTO результата операции над агрегатом чата.
type ChatOperationResult struct {
	AggregateID uuid.UUID `json:"aggregateId"`
	Version     int64     `json:"version"`
	Result      string    `json:"result"`
	Reasons     []string  `json:"reasons"`
	IsSuccess   bool      `json:"isSuccess"`
}
