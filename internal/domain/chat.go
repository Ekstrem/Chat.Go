// Package domain содержит ограниченный контекст Chat и доменную модель.
package domain

import (
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/definition"
	"github.com/google/uuid"
)

// ChatBoundedContext — описание ограниченного контекста Chat.
var ChatBoundedContext = definition.BoundedContextDescription{
	ContextName:         "Chat",
	MicroserviceVersion: 1,
}

// --- Enums ---

// MessageType — тип сообщения.
type MessageType int

const (
	MessageTypeText  MessageType = iota
	MessageTypeVoice
	MessageTypeVideo
)

func (m MessageType) String() string {
	switch m {
	case MessageTypeText:
		return "Text"
	case MessageTypeVoice:
		return "Voice"
	case MessageTypeVideo:
		return "Video"
	default:
		return "Text"
	}
}

// UserType — тип участника чата.
type UserType int

const (
	UserTypeClient   UserType = iota
	UserTypBot
	UserTypeOperator
)

func (u UserType) String() string {
	switch u {
	case UserTypeClient:
		return "Client"
	case UserTypBot:
		return "Bot"
	case UserTypeOperator:
		return "Operator"
	default:
		return "Client"
	}
}

// Platform — платформа клиента.
type Platform int

const (
	PlatformLinux   Platform = iota
	PlatformWindows
	PlatformAndroid
)

func (p Platform) String() string {
	switch p {
	case PlatformLinux:
		return "Linux"
	case PlatformWindows:
		return "Windows"
	case PlatformAndroid:
		return "Android"
	default:
		return "Windows"
	}
}

// ApplicationType — тип приложения.
type ApplicationType int

const (
	ApplicationTypeApp  ApplicationType = iota
	ApplicationTypeSite
	ApplicationTypeIncomingCall
)

func (a ApplicationType) String() string {
	switch a {
	case ApplicationTypeApp:
		return "Application"
	case ApplicationTypeSite:
		return "Site"
	case ApplicationTypeIncomingCall:
		return "IncomingCall"
	default:
		return "Site"
	}
}

// AnswerType — тип ответа обратной связи.
type AnswerType int

const (
	AnswerTypeBoolean AnswerType = iota
	AnswerTypeScores
	AnswerTypeFree
)

// --- Value Objects ---

// ChatRoot — корневой Value Object агрегата.
type ChatRoot struct {
	UserId    uuid.UUID `json:"UserId"`
	SessionId int       `json:"SessionId"`
}

// ChatMessage — сообщение в чате.
type ChatMessage struct {
	Type        int       `json:"Type"`
	Text        string    `json:"Text"`
	Platform    int       `json:"Platform"`
	Application int       `json:"Application"`
	ContentId   uuid.UUID `json:"ContentId"`
}

// ChatActor — участник чата.
type ChatActor struct {
	Login string `json:"Login"`
	Type  int    `json:"Type"`
}

// ChatFeedback — обратная связь.
type ChatFeedback struct {
	Type  int    `json:"Type"`
	Value byte   `json:"Value"`
	Text  string `json:"Text"`
}

// --- Operation names (constants matching C# method names) ---

const (
	OpSubscriberRequestQuestion = "SubscriberRequestQuestion"
	OpBotRepliedToUser          = "BotRepliedToUser"
	OpOperatorDequeueRequest    = "OperatorDequeueRequest"
	OpOperatorRepliedToMessage  = "OperatorRepliedToMessage"
	OpOperatorClarifiedQuestion = "OperatorClarifiedQuestion"
	OpSubscriberGaveFeedback    = "SubscriberGaveFeedback"
	OpSubscriberDownloadMedia   = "SubscriberDownloadMedia"
	OpOperatorDownloadMedia     = "OperatorDownloadMedia"
	OpSessionEndingByTrigger    = "SessionEndingByTrigger"
)

// --- Value Object keys ---

const (
	VoRoot     = "Root"
	VoMessage  = "Messages"
	VoActor    = "Actor"
	VoFeedback = "Feedback"
)
