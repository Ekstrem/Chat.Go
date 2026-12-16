package messages

import (
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"
)

// AnemicModel is an immutable old/new Message snapshot. Its fields are private;
// accessors and GetValueObjects return values with defensive collection copies.
// Commands never mutate the receiver or its nested slices, maps, or UUID pointer.
type AnemicModel struct {
	id               uuid.UUID
	version          int64
	commandName      string
	subjectName      string
	correlationToken uuid.UUID
	initialized      bool
	root             MessageRoot
	text             MessageText
	addressee        Addressee
	attachments      AttachmentList
	replyTo          *uuid.UUID
	extendedFields   ExtendedFields
	readReceipts     ReadReceiptList
}

// NewDefaultAnemicModel creates the empty provider state for a new Message.
// A Nil id is replaced with a fresh UUID by SendMessage, matching the .NET port.
func NewDefaultAnemicModel(id uuid.UUID) *AnemicModel {
	return &AnemicModel{id: id}
}

// ID returns the framework aggregate identifier.
func (m *AnemicModel) ID() uuid.UUID {
	if m == nil {
		return uuid.Nil
	}
	return m.id
}

// Version returns the corrected monotonic DTF version.
func (m *AnemicModel) Version() int64 {
	if m == nil {
		return 0
	}
	return m.version
}

// CommandName returns the command that created this model version.
func (m *AnemicModel) CommandName() string {
	if m == nil {
		return ""
	}
	return m.commandName
}

// SubjectName returns the actor that created this model version.
func (m *AnemicModel) SubjectName() string {
	if m == nil {
		return ""
	}
	return m.subjectName
}

// CorrelationToken returns the identifier of the command that created this version.
func (m *AnemicModel) CorrelationToken() uuid.UUID {
	if m == nil {
		return uuid.Nil
	}
	return m.correlationToken
}

// Root returns the sender/root value object.
func (m *AnemicModel) Root() MessageRoot {
	if m == nil {
		return MessageRoot{}
	}
	return m.root
}

// Text returns the immutable message text value object.
func (m *AnemicModel) Text() MessageText {
	if m == nil {
		return MessageText{}
	}
	return m.text
}

// Addressee returns a deep copy of the recipient list.
func (m *AnemicModel) Addressee() Addressee {
	if m == nil {
		return Addressee{}
	}
	return m.addressee.clone()
}

// Attachments returns a deep copy of the attachment list.
func (m *AnemicModel) Attachments() AttachmentList {
	if m == nil {
		return AttachmentList{}
	}
	return m.attachments.clone()
}

// ReplyTo returns a copy of the optional reply UUID pointer.
func (m *AnemicModel) ReplyTo() *uuid.UUID {
	if m == nil {
		return nil
	}
	return cloneUUID(m.replyTo)
}

// ExtendedFields returns a deep copy of the opaque field dictionary.
func (m *AnemicModel) ExtendedFields() ExtendedFields {
	if m == nil {
		return ExtendedFields{}
	}
	return m.extendedFields.clone()
}

// ReadReceipts returns a deep copy of all concrete-recipient receipts.
func (m *AnemicModel) ReadReceipts() ReadReceiptList {
	if m == nil {
		return ReadReceiptList{}
	}
	return m.readReceipts.clone()
}

// Invariants returns the same defensive value-object snapshot as GetValueObjects.
func (m *AnemicModel) Invariants() map[string]any {
	return m.GetValueObjects()
}

// GetValueObjects returns typed value objects under the current .NET keys.
// Default provider state deliberately exposes no value objects.
func (m *AnemicModel) GetValueObjects() map[string]any {
	valueObjects := make(map[string]any)
	if m == nil || !m.initialized {
		return valueObjects
	}
	valueObjects["Root"] = m.root
	valueObjects["Text"] = m.text
	valueObjects["To"] = m.addressee.clone()
	valueObjects["Attachments"] = m.attachments.clone()
	valueObjects["Reply"] = Reply{To: cloneUUID(m.replyTo)}
	valueObjects["ExtendedFields"] = m.extendedFields.clone()
	valueObjects["ReadReceipts"] = m.readReceipts.clone()
	return valueObjects
}

func (m *AnemicModel) next(command characteristics.CommandToAggregate, version int64) *AnemicModel {
	return &AnemicModel{
		id:               m.id,
		version:          version,
		commandName:      command.CommandName(),
		subjectName:      command.SubjectName(),
		correlationToken: command.CorrelationToken(),
		initialized:      m.initialized,
		root:             m.root,
		text:             m.text,
		addressee:        m.addressee.clone(),
		attachments:      m.attachments.clone(),
		replyTo:          cloneUUID(m.replyTo),
		extendedFields:   m.extendedFields.clone(),
		readReceipts:     m.readReceipts.clone(),
	}
}

var _ tacticalpatterns.AnemicModel = (*AnemicModel)(nil)
