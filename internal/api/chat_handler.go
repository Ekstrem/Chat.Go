package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/api/dto"
	"github.com/Ekstrem/Chat.Go/internal/application/commands"
	"github.com/Ekstrem/Chat.Go/internal/application/queries"
)

// ChatHandler обрабатывает HTTP-запросы к агрегату Chat.
type ChatHandler struct {
	subscriberRequestQuestion *commands.SubscriberRequestQuestionHandler
	operatorDequeueRequest    *commands.OperatorDequeueRequestHandler
	operatorRepliedToMessage  *commands.OperatorRepliedToMessageHandler
	sessionEndingByTrigger    *commands.SessionEndingByTriggerHandler
	getChatById               *queries.GetChatByIdHandler
}

// NewChatHandler создаёт обработчик HTTP.
func NewChatHandler(
	srq *commands.SubscriberRequestQuestionHandler,
	odr *commands.OperatorDequeueRequestHandler,
	orm *commands.OperatorRepliedToMessageHandler,
	set *commands.SessionEndingByTriggerHandler,
	gcb *queries.GetChatByIdHandler,
) *ChatHandler {
	return &ChatHandler{
		subscriberRequestQuestion: srq,
		operatorDequeueRequest:    odr,
		operatorRepliedToMessage:  orm,
		sessionEndingByTrigger:    set,
		getChatById:               gcb,
	}
}

// SubscriberRequestQuestion — POST /api/chat
func (h *ChatHandler) SubscriberRequestQuestion(w http.ResponseWriter, r *http.Request) {
	var req dto.SubscriberRequestQuestionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	cmd := commands.SubscriberRequestQuestionCommand{
		UserID:      req.UserID,
		SessionID:   req.SessionID,
		Login:       req.Login,
		MessageText: req.MessageText,
		Platform:    req.Platform,
		Application: req.Application,
	}

	result := h.subscriberRequestQuestion.Handle(r.Context(), cmd)
	writeResult(w, result)
}

// OperatorDequeueRequest — POST /api/chat/{id}/dequeue
func (h *ChatHandler) OperatorDequeueRequest(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid aggregate id", http.StatusBadRequest)
		return
	}

	var req dto.OperatorDequeueRequestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	cmd := commands.OperatorDequeueRequestCommand{
		AggregateID:   id,
		OperatorLogin: req.OperatorLogin,
	}

	result := h.operatorDequeueRequest.Handle(r.Context(), cmd)
	writeResult(w, result)
}

// OperatorRepliedToMessage — POST /api/chat/{id}/reply
func (h *ChatHandler) OperatorRepliedToMessage(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid aggregate id", http.StatusBadRequest)
		return
	}

	var req dto.OperatorRepliedToMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	cmd := commands.OperatorRepliedToMessageCommand{
		AggregateID: id,
		MessageText: req.MessageText,
	}

	result := h.operatorRepliedToMessage.Handle(r.Context(), cmd)
	writeResult(w, result)
}

// SessionEndingByTrigger — POST /api/chat/{id}/end
func (h *ChatHandler) SessionEndingByTrigger(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid aggregate id", http.StatusBadRequest)
		return
	}

	cmd := commands.SessionEndingByTriggerCommand{AggregateID: id}
	result := h.sessionEndingByTrigger.Handle(r.Context(), cmd)
	writeResult(w, result)
}

// GetChatById — GET /api/chat/{id}
func (h *ChatHandler) GetChatById(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, "invalid aggregate id", http.StatusBadRequest)
		return
	}

	events, err := h.getChatById.Handle(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(events)
}

func writeResult(w http.ResponseWriter, result interface{ IsSuccessful() bool }) {
	w.Header().Set("Content-Type", "application/json")
	if !result.IsSuccessful() {
		w.WriteHeader(http.StatusBadRequest)
	}
	json.NewEncoder(w).Encode(result)
}
