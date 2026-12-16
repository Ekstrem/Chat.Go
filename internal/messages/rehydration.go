package messages

import (
	"errors"
	"fmt"
	"strings"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/google/uuid"
)

var (
	// ErrInvalidChangedValueObjects reports an unknown event key, a key/type
	// mismatch, or a decoded value that cannot be applied to a Message.
	ErrInvalidChangedValueObjects = errors.New("messages: invalid changed value objects")
	// ErrDuplicateEventVersion rejects duplicate resulting versions instead of
	// applying the same transition twice or silently choosing one of them.
	ErrDuplicateEventVersion = errors.New("messages: duplicate domain event resulting version")
	// ErrAggregateIDMismatch prevents events from another stream being folded
	// into the requested Message.
	ErrAggregateIDMismatch = errors.New("messages: domain event aggregate ID mismatch")
)

// NewRehydrator constructs the domain fold on top of the current generic
// command-repository Rehydrator. The generic implementation sorts a copy of
// entries by resulting Version; this callback applies every event and returns
// all decode/semantic errors to that generic layer unchanged through wrapping.
func NewRehydrator(serializer ValueObjectSerializer) (*commandpostgres.Rehydrator[*AnemicModel], error) {
	if serializer == nil {
		return nil, errors.New("messages: value object serializer is nil")
	}
	return commandpostgres.NewRehydrator[*AnemicModel](
		func(id uuid.UUID) (*AnemicModel, error) {
			return NewDefaultAnemicModel(id), nil
		},
		func(state *AnemicModel, entry commandpostgres.DomainEventEntry) (*AnemicModel, error) {
			return applyDomainEvent(serializer, state, entry)
		},
	)
}

func applyDomainEvent(
	serializer ValueObjectSerializer,
	state *AnemicModel,
	entry commandpostgres.DomainEventEntry,
) (*AnemicModel, error) {
	if state == nil {
		return nil, errors.New("messages: rehydration state is nil")
	}
	if entry.ID != state.id {
		return nil, fmt.Errorf("%w: event has %s, stream has %s", ErrAggregateIDMismatch, entry.ID, state.id)
	}
	if state.initialized && entry.Version == state.version {
		return nil, fmt.Errorf("%w: %d", ErrDuplicateEventVersion, entry.Version)
	}

	changed := make(map[string]any)
	if strings.TrimSpace(entry.ChangedValueObjectsJSON) != "" {
		decoded, err := serializer.Deserialize([]byte(entry.ChangedValueObjectsJSON))
		if err != nil {
			return nil, fmt.Errorf("messages: decode changed value objects: %w", err)
		}
		changed = decoded
	}

	// Validate and snapshot every decoded value before changing any state. This
	// also avoids the active .NET fold's silent key/type mismatches.
	var root *MessageRoot
	var text *MessageText
	var addressee *Addressee
	var attachments *AttachmentList
	var reply *Reply
	var extendedFields *ExtendedFields
	var readReceipts *ReadReceiptList
	for key, raw := range changed {
		switch key {
		case "Root":
			value, ok := raw.(MessageRoot)
			if !ok {
				return nil, invalidChangedType(key, "MessageRoot", raw)
			}
			root = &value
		case "Text":
			value, ok := raw.(MessageText)
			if !ok {
				return nil, invalidChangedType(key, "MessageText", raw)
			}
			text = &value
		case "To":
			value, ok := raw.(Addressee)
			if !ok {
				return nil, invalidChangedType(key, "MessageAddressee", raw)
			}
			value = value.clone()
			addressee = &value
		case "Attachments":
			value, ok := raw.(AttachmentList)
			if !ok {
				return nil, invalidChangedType(key, "MessageAttachments", raw)
			}
			value = value.clone()
			attachments = &value
		case "Reply":
			value, ok := raw.(Reply)
			if !ok {
				return nil, invalidChangedType(key, "MessageReply", raw)
			}
			value = value.clone()
			reply = &value
		case "ExtendedFields":
			value, ok := raw.(ExtendedFields)
			if !ok {
				return nil, invalidChangedType(key, "MessageExtendedFields", raw)
			}
			value = value.clone()
			extendedFields = &value
		case "ReadReceipts":
			value, ok := raw.(ReadReceiptList)
			if !ok {
				return nil, invalidChangedType(key, "MessageReceipts", raw)
			}
			value = value.clone()
			readReceipts = &value
		default:
			return nil, fmt.Errorf("%w: unknown event key %q with payload type %T", ErrInvalidChangedValueObjects, key, raw)
		}
	}

	next := state.replaySnapshot(entry)
	if root != nil {
		next.root = *root
	}
	if text != nil {
		next.text = *text
	}
	if addressee != nil {
		next.addressee = *addressee
	}
	if attachments != nil {
		next.attachments = *attachments
	}
	if reply != nil {
		next.replyTo = cloneUUID(reply.To)
	}
	if extendedFields != nil {
		next.extendedFields = *extendedFields
	}
	if readReceipts != nil {
		next.readReceipts = *readReceipts
	}

	// Match MessageEventSerializer's final materialization: legacy addressee
	// strings and receipt identities use the current root product, while the
	// returned snapshot contains only the canonical concrete-recipient shape.
	if len(next.addressee.Items) == 0 && len(next.addressee.To) > 0 {
		parsed, err := parseAddressee(strings.Join(next.addressee.To, " + "), next.root.Product)
		if err != nil {
			return nil, fmt.Errorf("%w: legacy To: %v", ErrInvalidChangedValueObjects, err)
		}
		next.addressee.Items = parsed.Items
	}
	next.addressee.To = nil
	for index := range next.readReceipts.Items {
		receipt := &next.readReceipts.Items[index]
		if strings.TrimSpace(receipt.Product) == "" && strings.TrimSpace(receipt.Addressee) != "" {
			receipt.Product = next.root.Product
			receipt.Role = receipt.Addressee
		}
		receipt.Addressee = ""
	}

	// .NET CreateInstance calls normalize required empty collections and
	// deduplicate attachments. Empty text is the one permitted empty text state;
	// non-empty historical text retains the active MessageText invariants.
	next.addressee.Items = nonNilSlice(next.addressee.Items)
	next.attachments = newAttachmentList(next.attachments.Items)
	next.extendedFields.Items = nonNilMap(next.extendedFields.Items)
	next.readReceipts.Items = nonNilSlice(next.readReceipts.Items)
	if next.text.Value != "" {
		if err := validateMessageText(next.text.Value); err != nil {
			return nil, fmt.Errorf("%w: Text: %v", ErrInvalidChangedValueObjects, err)
		}
	}
	return next, nil
}

func (m *AnemicModel) replaySnapshot(entry commandpostgres.DomainEventEntry) *AnemicModel {
	return &AnemicModel{
		id:               m.id,
		version:          entry.Version,
		commandName:      entry.CommandName,
		subjectName:      entry.SubjectName,
		correlationToken: entry.CorrelationToken,
		initialized:      true,
		root:             m.root,
		text:             m.text,
		addressee:        m.addressee.clone(),
		attachments:      m.attachments.clone(),
		replyTo:          cloneUUID(m.replyTo),
		extendedFields:   m.extendedFields.clone(),
		readReceipts:     m.readReceipts.clone(),
	}
}

func invalidChangedType(key, want string, actual any) error {
	return fmt.Errorf("%w: key %q requires %s, got %T", ErrInvalidChangedValueObjects, key, want, actual)
}

func nonNilSlice[T any](items []T) []T {
	if items == nil {
		return make([]T, 0)
	}
	return items
}

func nonNilMap(items map[string]string) map[string]string {
	if items == nil {
		return make(map[string]string)
	}
	return items
}
