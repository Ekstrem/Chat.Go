package domain

import (
	"encoding/json"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"
)

// ChatAnemicModel — анемичная модель агрегата Chat.
type ChatAnemicModel struct {
	tacticalpatterns.BaseAnemicModel
	cmdName  string
	subjName string
}

// NewChatAnemicModel создаёт анемичную модель Chat.
func NewChatAnemicModel(id uuid.UUID, version int64, corrToken uuid.UUID, cmdName, subjName string, vos map[string]any) *ChatAnemicModel {
	key := &complexKey{id: id, version: version, corrToken: corrToken}
	base := tacticalpatterns.NewBaseAnemicModel(key, vos)
	return &ChatAnemicModel{
		BaseAnemicModel: base,
		cmdName:         cmdName,
		subjName:        subjName,
	}
}

// NewDefaultChatAnemicModel создаёт пустую модель для нового агрегата.
func NewDefaultChatAnemicModel(id uuid.UUID) *ChatAnemicModel {
	return NewChatAnemicModel(id, 0, uuid.Nil, "", "", nil)
}

// CommandName возвращает имя команды.
func (m *ChatAnemicModel) CommandName() string { return m.cmdName }

// SubjectName возвращает имя субъекта бизнес-операции.
func (m *ChatAnemicModel) SubjectName() string { return m.subjName }

// SetCommandName устанавливает имя команды.
func (m *ChatAnemicModel) SetCommandName(name string) { m.cmdName = name }

// SetSubjectName устанавливает имя субъекта.
func (m *ChatAnemicModel) SetSubjectName(name string) { m.subjName = name }

// Root возвращает Value Object Root.
func (m *ChatAnemicModel) Root() *ChatRoot {
	return extractVO[ChatRoot](m.GetValueObjects(), VoRoot)
}

// Actor возвращает Value Object Actor.
func (m *ChatAnemicModel) Actor() *ChatActor {
	return extractVO[ChatActor](m.GetValueObjects(), VoActor)
}

// Message возвращает Value Object Message.
func (m *ChatAnemicModel) Message() *ChatMessage {
	return extractVO[ChatMessage](m.GetValueObjects(), VoMessage)
}

// Feedback возвращает Value Object Feedback.
func (m *ChatAnemicModel) Feedback() *ChatFeedback {
	return extractVO[ChatFeedback](m.GetValueObjects(), VoFeedback)
}

// Clone создаёт копию модели с новыми VO.
func (m *ChatAnemicModel) Clone(newVersion int64, corrToken uuid.UUID, cmdName, subjName string, vos map[string]any) *ChatAnemicModel {
	return NewChatAnemicModel(m.ID(), newVersion, corrToken, cmdName, subjName, vos)
}

// extractVO извлекает типизированный Value Object из карты.
func extractVO[T any](vos map[string]any, key string) *T {
	v, ok := vos[key]
	if !ok {
		return nil
	}

	switch typed := v.(type) {
	case T:
		return &typed
	case *T:
		return typed
	case map[string]any:
		data, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		var result T
		if err := json.Unmarshal(data, &result); err != nil {
			return nil
		}
		return &result
	default:
		data, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		var result T
		if err := json.Unmarshal(data, &result); err != nil {
			return nil
		}
		return &result
	}
}

// complexKey реализует characteristics.ComplexKey.
type complexKey struct {
	id        uuid.UUID
	version   int64
	corrToken uuid.UUID
}

func (k *complexKey) ID() uuid.UUID                          { return k.id }
func (k *complexKey) Version() int64                         { return k.version }
func (k *complexKey) CorrelationToken() uuid.UUID            { return k.corrToken }

// Verify interface compliance.
var _ characteristics.ComplexKey = (*complexKey)(nil)
var _ tacticalpatterns.AnemicModel = (*ChatAnemicModel)(nil)
