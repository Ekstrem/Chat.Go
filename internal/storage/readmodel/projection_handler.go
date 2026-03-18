package readmodel

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/domain"
)

// ProjectionHandler обрабатывает доменные события и обновляет ChatReadModel.
type ProjectionHandler struct {
	pool       *pgxpool.Pool
	schemaName string
	logger     *slog.Logger
}

// NewProjectionHandler создаёт обработчик проекций.
func NewProjectionHandler(pool *pgxpool.Pool, schemaName string, logger *slog.Logger) *ProjectionHandler {
	return &ProjectionHandler{pool: pool, schemaName: schemaName, logger: logger}
}

// HandleEvent обрабатывает доменное событие и обновляет проекцию.
func (h *ProjectionHandler) HandleEvent(ctx context.Context, event *events.DomainEvent) error {
	commandName := event.Command.CommandName()
	aggregateID := event.AggregateID

	existing, err := h.loadProjection(ctx, aggregateID)
	if err != nil {
		existing = nil
	}

	// Idempotency: skip if version already processed
	if existing != nil && existing.Version >= event.Ver {
		h.logger.Debug("projection already up to date, skipping",
			"aggregateId", aggregateID,
			"existingVersion", existing.Version,
			"eventVersion", event.Ver)
		return nil
	}

	model := existing
	if model == nil {
		model = &ChatReadModel{
			ID:        aggregateID,
			Status:    "New",
			CreatedAt: time.Now().UTC(),
		}
	}

	applyEvent(model, event.ChangedValueObjects, commandName)

	model.LastCommand = commandName
	model.Version = event.Ver
	model.UpdatedAt = time.Now().UTC()

	if err := h.upsertProjection(ctx, model); err != nil {
		return fmt.Errorf("upsert projection: %w", err)
	}

	h.logger.Info("projection updated",
		"aggregateId", aggregateID,
		"command", commandName,
		"version", event.Ver)

	return nil
}

func applyEvent(model *ChatReadModel, changedVOs map[string]any, commandName string) {
	switch commandName {
	case domain.OpSubscriberRequestQuestion:
		if root := extractMap(changedVOs, domain.VoRoot); root != nil {
			if uid, ok := root["UserId"]; ok {
				model.UserID = parseUUID(uid)
			}
			if sid, ok := root["SessionId"]; ok {
				model.SessionID = toInt(sid)
			}
		}
		if actor := extractMap(changedVOs, domain.VoActor); actor != nil {
			if login, ok := actor["Login"]; ok {
				model.ActorLogin = fmt.Sprint(login)
			}
			if t, ok := actor["Type"]; ok {
				model.ActorType = domain.UserType(toInt(t)).String()
			}
		}
		model.Status = "New"
		model.MessageCount = 1

	case domain.OpOperatorDequeueRequest:
		if actor := extractMap(changedVOs, domain.VoActor); actor != nil {
			if login, ok := actor["Login"]; ok {
				loginStr := fmt.Sprint(login)
				model.OperatorLogin = loginStr
				model.ActorLogin = loginStr
			}
			if t, ok := actor["Type"]; ok {
				model.ActorType = domain.UserType(toInt(t)).String()
			}
		}
		model.Status = "InProgress"

	case domain.OpOperatorRepliedToMessage, domain.OpBotRepliedToUser:
		if actor := extractMap(changedVOs, domain.VoActor); actor != nil {
			if login, ok := actor["Login"]; ok {
				model.ActorLogin = fmt.Sprint(login)
			}
			if t, ok := actor["Type"]; ok {
				model.ActorType = domain.UserType(toInt(t)).String()
			}
		}
		model.MessageCount++

	case domain.OpSubscriberGaveFeedback:
		if fb := extractMap(changedVOs, domain.VoFeedback); fb != nil {
			if text, ok := fb["Text"]; ok {
				model.FeedbackText = fmt.Sprint(text)
			}
			if val, ok := fb["Value"]; ok {
				v := byte(toInt(val))
				model.FeedbackValue = &v
			}
		}

	case domain.OpSessionEndingByTrigger:
		model.Status = "Closed"
	}
}

func (h *ProjectionHandler) loadProjection(ctx context.Context, id uuid.UUID) (*ChatReadModel, error) {
	sql := fmt.Sprintf(`SELECT id, user_id, session_id, actor_login, actor_type, operator_login,
		last_message_text, message_count, status, feedback_text, feedback_value,
		last_command, version, created_at, updated_at
		FROM %s.chat_projections WHERE id = $1`, h.schemaName)

	var m ChatReadModel
	err := h.pool.QueryRow(ctx, sql, id).Scan(
		&m.ID, &m.UserID, &m.SessionID, &m.ActorLogin, &m.ActorType, &m.OperatorLogin,
		&m.LastMessageText, &m.MessageCount, &m.Status, &m.FeedbackText, &m.FeedbackValue,
		&m.LastCommand, &m.Version, &m.CreatedAt, &m.UpdatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (h *ProjectionHandler) upsertProjection(ctx context.Context, m *ChatReadModel) error {
	sql := fmt.Sprintf(`INSERT INTO %s.chat_projections
		(id, user_id, session_id, actor_login, actor_type, operator_login,
		 last_message_text, message_count, status, feedback_text, feedback_value,
		 last_command, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (id) DO UPDATE SET
		 user_id = EXCLUDED.user_id,
		 session_id = EXCLUDED.session_id,
		 actor_login = EXCLUDED.actor_login,
		 actor_type = EXCLUDED.actor_type,
		 operator_login = EXCLUDED.operator_login,
		 last_message_text = EXCLUDED.last_message_text,
		 message_count = EXCLUDED.message_count,
		 status = EXCLUDED.status,
		 feedback_text = EXCLUDED.feedback_text,
		 feedback_value = EXCLUDED.feedback_value,
		 last_command = EXCLUDED.last_command,
		 version = EXCLUDED.version,
		 updated_at = EXCLUDED.updated_at`, h.schemaName)

	_, err := h.pool.Exec(ctx, sql,
		m.ID, m.UserID, m.SessionID, m.ActorLogin, m.ActorType, m.OperatorLogin,
		m.LastMessageText, m.MessageCount, m.Status, m.FeedbackText, m.FeedbackValue,
		m.LastCommand, m.Version, m.CreatedAt, m.UpdatedAt,
	)
	return err
}

func extractMap(vos map[string]any, key string) map[string]any {
	v, ok := vos[key]
	if !ok {
		return nil
	}
	switch typed := v.(type) {
	case map[string]any:
		return typed
	default:
		data, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		var result map[string]any
		if err := json.Unmarshal(data, &result); err != nil {
			return nil
		}
		return result
	}
}

func parseUUID(v any) uuid.UUID {
	switch typed := v.(type) {
	case string:
		id, _ := uuid.Parse(typed)
		return id
	case uuid.UUID:
		return typed
	default:
		return uuid.Nil
	}
}

func toInt(v any) int {
	switch typed := v.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		i, _ := typed.Int64()
		return int(i)
	default:
		return 0
	}
}
