package dto

import "github.com/google/uuid"

// ChatOperationResponse — HTTP-ответ на команду.
type ChatOperationResponse struct {
	AggregateID uuid.UUID `json:"aggregateId"`
	Version     int64     `json:"version"`
	Result      string    `json:"result"`
	Reasons     []string  `json:"reasons"`
	IsSuccess   bool      `json:"isSuccess"`
}
