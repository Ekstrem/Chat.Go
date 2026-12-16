package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages/commands"
	"github.com/Ekstrem/Chat.Go/internal/messages/queries"
)

// CorrelationHeader is emitted on success, domain errors, infrastructure errors,
// and recovered panics. A command token overrides the request/fallback value.
const CorrelationHeader = "X-Correlation-Id"

// CommandService is implemented by commands.Service.
type CommandService interface {
	Send(ctx context.Context, request commands.SendMessageCommand) (commands.Result, error)
	AddAttachment(ctx context.Context, request commands.AddAttachmentCommand) (commands.Result, error)
	Read(ctx context.Context, request commands.ReadMessageCommand) (commands.Result, error)
}

// InboxQueryService is the existing Inbox application service port.
type InboxQueryService interface {
	Query(ctx context.Context, query queries.InboxQuery) (queries.InboxView, error)
}

// ReadCursorQueryService is the existing ReadCursor application service port.
type ReadCursorQueryService interface {
	Query(ctx context.Context, query queries.ReadCursorQuery) (queries.ReadCursorView, error)
}

// RecentQueryService is the existing Recent application service port.
type RecentQueryService interface {
	Query(ctx context.Context, query queries.RecentQuery) (queries.SummaryView, error)
}

// SearchQueryService is the existing Search application service port.
type SearchQueryService interface {
	Query(ctx context.Context, query queries.SearchQuery) ([]queries.MessageView, error)
}

// LastTimestampQueryService is the existing LastTimestamp application service port.
type LastTimestampQueryService interface {
	Query(ctx context.Context) (int64, error)
}

// QueryServices groups only application query services; no repository or Event
// Store dependency is accepted by the HTTP layer.
type QueryServices struct {
	Inbox         InboxQueryService
	ReadCursor    ReadCursorQueryService
	Recent        RecentQueryService
	Search        SearchQueryService
	LastTimestamp LastTimestampQueryService
}

// Handler is the standalone current-messages http.Handler.
type Handler struct {
	commands CommandService
	queries  QueryServices
	router   *chi.Mux
}

// NewHandler composes routes and validates all dependencies without I/O.
func NewHandler(commandService CommandService, queryServices QueryServices) (*Handler, error) {
	if isNilHTTPDependency(commandService) {
		return nil, errors.New("messages httpapi: command service is nil")
	}
	for name, dependency := range map[string]any{
		"inbox": queryServices.Inbox, "read cursor": queryServices.ReadCursor,
		"recent": queryServices.Recent, "search": queryServices.Search,
		"last timestamp": queryServices.LastTimestamp,
	} {
		if isNilHTTPDependency(dependency) {
			return nil, fmt.Errorf("messages httpapi: %s query service is nil", name)
		}
	}
	h := &Handler{commands: commandService, queries: queryServices, router: chi.NewRouter()}
	h.routes()
	return h, nil
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.router.ServeHTTP(w, r)
}

func (h *Handler) routes() {
	h.router.Use(correlationMiddleware)
	h.router.Use(recoveryMiddleware)
	h.router.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "route: not found")
	})
	h.router.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method: not allowed for this route")
	})

	h.router.Post("/messages/send", h.send)
	h.router.Post("/messages/{id}/attachments", h.addAttachment)
	h.router.Post("/messages/{id}/read", h.read)
	h.router.Get("/messages/inbox", h.inbox)
	h.router.Get("/messages/read-cursor", h.readCursor)
	h.router.Get("/messages/recent", h.recent)
	h.router.Get("/messages/search", h.search)
	h.router.Get("/messages/last-timestamp", h.lastTimestamp)
	h.router.Get("/hc", health)
}

type sendMessageRequest struct {
	CorrelationToken uuid.UUID         `json:"correlationToken"`
	Product          string            `json:"product"`
	Role             string            `json:"role"`
	To               string            `json:"to"`
	Text             string            `json:"text"`
	Attachments      []uuid.UUID       `json:"attachments"`
	ReplyTo          *uuid.UUID        `json:"replyTo"`
	ExtendedFields   map[string]string `json:"extendedFields"`
}

type addAttachmentRequest struct {
	CorrelationToken uuid.UUID `json:"correlationToken"`
	AttachmentID     uuid.UUID `json:"attachmentId"`
	Role             string    `json:"role"`
}

type readMessageRequest struct {
	CorrelationToken uuid.UUID `json:"correlationToken"`
	Addressee        string    `json:"addressee"`
}

func (h *Handler) send(w http.ResponseWriter, r *http.Request) {
	var request sendMessageRequest
	if !decodeCommandRequest(w, r, &request) {
		return
	}
	if request.CorrelationToken == uuid.Nil {
		writeCommandValidationError(w, "correlationToken: обязателен и не может быть пустым")
		return
	}
	if strings.TrimSpace(request.Product) == "" {
		writeCommandValidationError(w, "product: обязателен и не может быть пустым")
		return
	}
	if strings.TrimSpace(request.Role) == "" {
		writeCommandValidationError(w, "role: обязателен и не может быть пустым")
		return
	}
	setCommandCorrelation(w, request.CorrelationToken)
	if request.Attachments == nil {
		request.Attachments = make([]uuid.UUID, 0)
	}
	if request.ExtendedFields == nil {
		request.ExtendedFields = make(map[string]string)
	}
	result, err := h.commands.Send(r.Context(), commands.SendMessageCommand{
		CorrelationToken: request.CorrelationToken, Product: request.Product, Role: request.Role,
		To: request.To, Text: request.Text, Attachments: request.Attachments,
		ReplyTo: request.ReplyTo, ExtendedFields: request.ExtendedFields,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeCommandResult(w, result)
}

func (h *Handler) addAttachment(w http.ResponseWriter, r *http.Request) {
	messageID, ok := parseMessageID(w, r)
	if !ok {
		return
	}
	var request addAttachmentRequest
	if !decodeCommandRequest(w, r, &request) {
		return
	}
	if request.CorrelationToken == uuid.Nil {
		writeCommandValidationError(w, "correlationToken: обязателен и не может быть пустым")
		return
	}
	if request.AttachmentID == uuid.Nil {
		writeCommandValidationError(w, "attachmentId: идентификатор вложения обязателен")
		return
	}
	if strings.TrimSpace(request.Role) == "" {
		writeCommandValidationError(w, "role: обязателен и не может быть пустым")
		return
	}
	setCommandCorrelation(w, request.CorrelationToken)
	result, err := h.commands.AddAttachment(r.Context(), commands.AddAttachmentCommand{
		CorrelationToken: request.CorrelationToken, MessageID: messageID,
		AttachmentID: request.AttachmentID, Role: request.Role,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeCommandResult(w, result)
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	messageID, ok := parseMessageID(w, r)
	if !ok {
		return
	}
	var request readMessageRequest
	if !decodeCommandRequest(w, r, &request) {
		return
	}
	if request.CorrelationToken == uuid.Nil {
		writeCommandValidationError(w, "correlationToken: обязателен и не может быть пустым")
		return
	}
	if strings.TrimSpace(request.Addressee) == "" {
		writeCommandValidationError(w, "addressee: обязателен и не может быть пустым")
		return
	}
	setCommandCorrelation(w, request.CorrelationToken)
	result, err := h.commands.Read(r.Context(), commands.ReadMessageCommand{
		CorrelationToken: request.CorrelationToken, MessageID: messageID, Addressee: request.Addressee,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeCommandResult(w, result)
}

func (h *Handler) inbox(w http.ResponseWriter, r *http.Request) {
	role := r.URL.Query().Get("role")
	product := r.URL.Query().Get("product")
	if !requireIdentity(w, role, product) {
		return
	}
	view, err := h.queries.Inbox.Query(r.Context(), queries.InboxQuery{Role: role, Product: product})
	if err != nil {
		writeQueryError(w, err)
		return
	}
	if view.Messages == nil {
		view.Messages = make([]queries.InboxItemView, 0)
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) readCursor(w http.ResponseWriter, r *http.Request) {
	role := r.URL.Query().Get("role")
	product := r.URL.Query().Get("product")
	if !requireIdentity(w, role, product) {
		return
	}
	view, err := h.queries.ReadCursor.Query(r.Context(), queries.ReadCursorQuery{Role: role, Product: product})
	if err != nil {
		writeQueryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) recent(w http.ResponseWriter, r *http.Request) {
	since, ok := int64Parameter(w, r, "since", 0)
	if !ok {
		return
	}
	limit, ok := intParameter(w, r, "limit", queries.DefaultRecentLimit)
	if !ok {
		return
	}
	view, err := h.queries.Recent.Query(r.Context(), queries.RecentQuery{
		Since: since, Limit: limit, Product: r.URL.Query().Get("product"),
	})
	if err != nil {
		writeQueryError(w, err)
		return
	}
	if view.Messages == nil {
		view.Messages = make([]queries.SummaryItemView, 0)
	}
	for index := range view.Messages {
		if view.Messages[index].To == nil {
			view.Messages[index].To = make([]queries.AddresseeView, 0)
		}
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	limit, ok := intParameter(w, r, "limit", queries.DefaultSearchLimit)
	if !ok {
		return
	}
	var timestamp *int64
	if r.URL.Query().Has("timestamp") {
		value, valid := int64Parameter(w, r, "timestamp", 0)
		if !valid {
			return
		}
		timestamp = &value
	}
	view, err := h.queries.Search.Query(r.Context(), queries.SearchQuery{
		Text: r.URL.Query().Get("text"), To: r.URL.Query().Get("to"),
		From: r.URL.Query().Get("from"), Product: r.URL.Query().Get("product"),
		Limit: limit, Timestamp: timestamp,
	})
	if err != nil {
		writeQueryError(w, err)
		return
	}
	if view == nil {
		view = make([]queries.MessageView, 0)
	}
	for index := range view {
		normalizeMessageView(&view[index])
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) lastTimestamp(w http.ResponseWriter, r *http.Request) {
	value, err := h.queries.LastTimestamp.Query(r.Context())
	if err != nil {
		writeQueryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Status string `json:"status"`
	}{Status: "ok"})
}

func decodeCommandRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "body: malformed JSON: "+err.Error())
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			writeError(w, http.StatusBadRequest, "body: trailing JSON value is not allowed")
		} else {
			writeError(w, http.StatusBadRequest, "body: trailing data is not allowed: "+err.Error())
		}
		return false
	}
	return true
}

func parseMessageID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "id: invalid UUID")
		return uuid.Nil, false
	}
	return id, true
}

func requireIdentity(w http.ResponseWriter, role, product string) bool {
	if strings.TrimSpace(role) == "" {
		writeError(w, http.StatusBadRequest, "role: обязателен и не может быть пустым")
		return false
	}
	if strings.TrimSpace(product) == "" {
		writeError(w, http.StatusBadRequest, "product: обязателен и не может быть пустым")
		return false
	}
	return true
}

func int64Parameter(w http.ResponseWriter, r *http.Request, name string, defaultValue int64) (int64, bool) {
	if !r.URL.Query().Has(name) {
		return defaultValue, true
	}
	raw := r.URL.Query().Get(name)
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%s: invalid integer %q", name, raw))
		return 0, false
	}
	return value, true
}

func intParameter(w http.ResponseWriter, r *http.Request, name string, defaultValue int) (int, bool) {
	if !r.URL.Query().Has(name) {
		return defaultValue, true
	}
	raw := r.URL.Query().Get(name)
	value, err := strconv.Atoi(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%s: invalid integer %q", name, raw))
		return 0, false
	}
	return value, true
}

func writeCommandValidationError(w http.ResponseWriter, reason string) {
	writeCommandResult(w, commands.NewFailure([]string{reason}))
}

func writeCommandResult(w http.ResponseWriter, result commands.Result) {
	if result.Reasons == nil {
		result.Reasons = make([]string, 0)
	}
	status := http.StatusBadRequest
	if result.Success {
		status = http.StatusOK
	} else if result.IsNotFound() {
		status = http.StatusNotFound
	}
	writeJSON(w, status, result)
}

func writeQueryError(w http.ResponseWriter, err error) {
	if errors.Is(err, queries.ErrRoleRequired) || errors.Is(err, queries.ErrProductRequired) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

type errorResponse struct {
	Reasons []string `json:"reasons"`
}

func writeError(w http.ResponseWriter, status int, reason string) {
	writeJSON(w, status, errorResponse{Reasons: []string{reason}})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func correlationMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		correlationID := strings.TrimSpace(r.Header.Get(CorrelationHeader))
		if correlationID == "" {
			correlationID = uuid.NewString()
		}
		w.Header().Set(CorrelationHeader, correlationID)
		next.ServeHTTP(w, r)
	})
}

func recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				writeError(w, http.StatusInternalServerError, fmt.Sprintf("panic recovered: %v", recovered))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func setCommandCorrelation(w http.ResponseWriter, token uuid.UUID) {
	w.Header().Set(CorrelationHeader, token.String())
}

func normalizeMessageView(message *queries.MessageView) {
	if message.To == nil {
		message.To = make([]queries.AddresseeView, 0)
	}
	if message.Attachments == nil {
		message.Attachments = make([]uuid.UUID, 0)
	}
	if message.ExtendedFields == nil {
		message.ExtendedFields = make(map[string]string)
	}
	if message.ReadReceipts == nil {
		message.ReadReceipts = make([]queries.ReadReceiptView, 0)
	}
}

func isNilHTTPDependency(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
