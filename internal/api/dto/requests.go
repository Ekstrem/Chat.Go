package dto

import "github.com/google/uuid"

// SubscriberRequestQuestionRequest — HTTP-запрос: абонент задал вопрос.
type SubscriberRequestQuestionRequest struct {
	UserID      uuid.UUID `json:"userId"`
	SessionID   int       `json:"sessionId"`
	Login       string    `json:"login"`
	MessageText string    `json:"messageText"`
	Platform    string    `json:"platform"`
	Application string    `json:"application"`
}

// OperatorDequeueRequestRequest — HTTP-запрос: оператор взял обращение.
type OperatorDequeueRequestRequest struct {
	OperatorLogin string `json:"operatorLogin"`
}

// OperatorRepliedToMessageRequest — HTTP-запрос: оператор ответил.
type OperatorRepliedToMessageRequest struct {
	MessageText string `json:"messageText"`
}
