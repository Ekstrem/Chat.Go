package messages

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/google/uuid"
)

const snapshotSchemaVersion = 1

// ErrInvalidSnapshot reports malformed, unsupported, or semantically invalid
// full Message snapshot JSON.
var ErrInvalidSnapshot = errors.New("messages: invalid full snapshot")

// snapshotDocument is the versioned persistence representation of every field
// in AnemicModel. It contains full state, not a changed-value-object diff.
type snapshotDocument struct {
	SchemaVersion    int             `json:"schemaVersion"`
	ID               uuid.UUID       `json:"id"`
	Version          int64           `json:"version"`
	CommandName      string          `json:"commandName"`
	SubjectName      string          `json:"subjectName"`
	CorrelationToken uuid.UUID       `json:"correlationToken"`
	Initialized      bool            `json:"initialized"`
	Root             MessageRoot     `json:"root"`
	Text             MessageText     `json:"text"`
	Addressee        Addressee       `json:"addressee"`
	Attachments      AttachmentList  `json:"attachments"`
	ReplyTo          *uuid.UUID      `json:"replyTo"`
	ExtendedFields   ExtendedFields  `json:"extendedFields"`
	ReadReceipts     ReadReceiptList `json:"readReceipts"`
}

// MarshalSnapshot encodes the complete immutable model state for a durable
// projection. The result is independent of the model's slices, maps, and reply
// pointer. It is not an Event Store snapshot or a replacement for event history.
func MarshalSnapshot(model *AnemicModel) ([]byte, error) {
	if model == nil {
		return nil, fmt.Errorf("%w: model is nil", ErrInvalidSnapshot)
	}
	document := snapshotDocument{
		SchemaVersion:    snapshotSchemaVersion,
		ID:               model.id,
		Version:          model.version,
		CommandName:      model.commandName,
		SubjectName:      model.subjectName,
		CorrelationToken: model.correlationToken,
		Initialized:      model.initialized,
		Root:             model.root,
		Text:             model.text,
		Addressee:        model.addressee.clone(),
		Attachments:      model.attachments.clone(),
		ReplyTo:          cloneUUID(model.replyTo),
		ExtendedFields:   model.extendedFields.clone(),
		ReadReceipts:     model.readReceipts.clone(),
	}
	data, err := json.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("messages: marshal full snapshot: %w", err)
	}
	return data, nil
}

// RestoreSnapshot reconstructs one complete model without reading Event Store.
// The versioned document uses the same canonical value-object and legacy-shape
// normalization as event replay.
func RestoreSnapshot(data []byte) (*AnemicModel, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var document snapshotDocument
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}
	if err := ensureSnapshotJSONEnd(decoder); err != nil {
		return nil, err
	}
	if document.SchemaVersion != snapshotSchemaVersion {
		return nil, fmt.Errorf("%w: schemaVersion=%d, want %d", ErrInvalidSnapshot, document.SchemaVersion, snapshotSchemaVersion)
	}

	model := &AnemicModel{
		id:               document.ID,
		version:          document.Version,
		commandName:      document.CommandName,
		subjectName:      document.SubjectName,
		correlationToken: document.CorrelationToken,
		initialized:      document.Initialized,
		root:             document.Root,
		text:             document.Text,
		addressee:        document.Addressee.clone(),
		attachments:      document.Attachments.clone(),
		replyTo:          cloneUUID(document.ReplyTo),
		extendedFields:   document.ExtendedFields.clone(),
		readReceipts:     document.ReadReceipts.clone(),
	}
	if !model.initialized {
		return model, nil
	}

	if len(model.addressee.Items) == 0 && len(model.addressee.To) > 0 {
		parsed, err := parseAddressee(strings.Join(model.addressee.To, " + "), model.root.Product)
		if err != nil {
			return nil, fmt.Errorf("%w: legacy addressee: %v", ErrInvalidSnapshot, err)
		}
		model.addressee.Items = parsed.Items
	}
	model.addressee.To = nil
	model.addressee.Items = nonNilSlice(model.addressee.Items)
	model.attachments = newAttachmentList(model.attachments.Items)
	model.extendedFields.Items = nonNilMap(model.extendedFields.Items)
	model.readReceipts.Items = nonNilSlice(model.readReceipts.Items)
	for index := range model.readReceipts.Items {
		receipt := &model.readReceipts.Items[index]
		if receipt.Product == "" && receipt.Addressee != "" {
			receipt.Product = model.root.Product
			receipt.Role = receipt.Addressee
		}
		receipt.Addressee = ""
	}
	if model.text.Value != "" {
		if err := validateMessageText(model.text.Value); err != nil {
			return nil, fmt.Errorf("%w: Text: %v", ErrInvalidSnapshot, err)
		}
	}
	return model, nil
}

// ApplyDomainEvent folds exactly one typed changed-value-object entry into a
// full snapshot. It performs no I/O and never reads prior events. Callers must
// handle duplicate/stale suppression appropriate to their delivery boundary.
func ApplyDomainEvent(
	serializer ValueObjectSerializer,
	state *AnemicModel,
	entry commandpostgres.DomainEventEntry,
) (*AnemicModel, error) {
	if serializer == nil {
		return nil, errors.New("messages: value object serializer is nil")
	}
	if state == nil {
		return nil, errors.New("messages: snapshot state is nil")
	}
	return applyDomainEvent(serializer, state, entry)
}

func ensureSnapshotJSONEnd(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("%w: multiple JSON values", ErrInvalidSnapshot)
		}
		return fmt.Errorf("%w: trailing data: %v", ErrInvalidSnapshot, err)
	}
	return nil
}
