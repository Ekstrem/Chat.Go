package messages

import (
	"fmt"
	"math"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/characteristics"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/definition"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/tacticalpatterns"
	"github.com/google/uuid"
)

// Aggregate command names are also the domain event operation names.
const (
	CommandSendMessage   = "SendMessage"
	CommandAddAttachment = "AddAttachment"
	CommandReadMessage   = "ReadMessage"
)

var boundedContext = definition.NewBoundedContextDescription("Chat", 1)

// Aggregate executes current BC-Messages operations against one immutable model.
// Create a new Aggregate with the latest returned model for every next step.
type Aggregate struct {
	model *AnemicModel
}

// NewAggregate creates a Message aggregate facade. A nil model is a programmer
// error; use NewDefaultAnemicModel for a new message.
func NewAggregate(model *AnemicModel) *Aggregate {
	if model == nil {
		panic("messages: model is nil")
	}
	return &Aggregate{model: model}
}

// SendMessage validates and creates a MessageSent transition. Text, recipients,
// initial attachments, reply and extended fields are snapshotted, not aliased.
func (a *Aggregate) SendMessage(
	command characteristics.CommandToAggregate,
	product string,
	role string,
	to string,
	text string,
	attachments []uuid.UUID,
	replyTo *uuid.UUID,
	extendedFields map[string]string,
) *result.AggregateResult {
	messageText, err := newMessageText(text)
	if err != nil {
		return reject(a.model, err.Error())
	}
	addressee, err := parseAddressee(to, product)
	if err != nil {
		return reject(a.model, err.Error())
	}

	version, warning := resolveVersion(a.model.version, command)
	id := a.model.id
	if id == uuid.Nil {
		id = uuid.New()
	}
	candidate := &AnemicModel{
		id:               id,
		version:          version,
		commandName:      command.CommandName(),
		subjectName:      command.SubjectName(),
		correlationToken: command.CorrelationToken(),
		initialized:      true,
		root:             MessageRoot{Product: product, Role: role, Timestamp: version},
		text:             messageText,
		addressee:        addressee.clone(),
		attachments:      newAttachmentList(attachments),
		replyTo:          cloneUUID(replyTo),
		extendedFields:   newExtendedFields(extendedFields),
		readReceipts:     ReadReceiptList{Items: make([]ReadReceipt, 0)},
	}

	builder := tacticalpatterns.Commit(a.model, candidate, boundedContext).
		ValidateCommand(messageRootRule()).
		ValidateCommand(messageTextRule()).
		ValidateCommand(addresseeRule()).
		ValidateCommand(newMessageRule()).
		ValidateCommand(secretFreeRule())
	return finishCommand(builder, warning)
}

// AddAttachment creates an AttachmentAdded transition. A duplicate UUID is not
// appended twice but still produces a new version, as in the active .NET code.
func (a *Aggregate) AddAttachment(command characteristics.CommandToAggregate, attachmentID uuid.UUID) *result.AggregateResult {
	if len(a.model.text.Value) == 0 {
		return reject(a.model, "message: сообщение не найдено")
	}
	if attachmentID == uuid.Nil {
		return reject(a.model, "attachmentId: идентификатор вложения обязателен")
	}

	version, warning := resolveVersion(a.model.version, command)
	candidate := a.model.next(command, version)
	duplicate := false
	for _, existing := range candidate.attachments.Items {
		if existing == attachmentID {
			duplicate = true
			break
		}
	}
	if !duplicate {
		candidate.attachments.Items = append(candidate.attachments.Items, attachmentID)
	}

	builder := tacticalpatterns.Commit(a.model, candidate, boundedContext).
		ValidateCommand(existingMessageRule()).
		ValidateCommand(exceptionRule{
			check:  func(*result.OperationData) bool { return attachmentID != uuid.Nil },
			reason: "attachmentId: идентификатор вложения обязателен",
		})
	return finishCommand(builder, warning)
}

// ReadMessage creates a MessageRead transition for one concrete recipient. ALL
// and multi-recipient expressions are rejected. A case-insensitive recipient
// match replaces its previous receipt and moves it to the end.
func (a *Aggregate) ReadMessage(command characteristics.CommandToAggregate, addressee string) *result.AggregateResult {
	if len(a.model.text.Value) == 0 {
		return reject(a.model, "message: сообщение не найдено")
	}
	readerValue, err := parseAddressee(addressee, a.model.root.Product)
	if err != nil {
		return reject(a.model, err.Error())
	}
	if len(readerValue.Items) != 1 || isAll(readerValue.Items[0].Role) {
		return reject(a.model, "addressee: требуется один конкретный адресат @role[@product]")
	}
	reader := readerValue.Items[0]

	moment, warning := resolveVersion(a.model.version, command)
	candidate := a.model.next(command, moment)
	receipts := make([]ReadReceipt, 0, len(candidate.readReceipts.Items)+1)
	for _, receipt := range candidate.readReceipts.Items {
		if equalFold(receipt.Product, reader.Product) && equalFold(receipt.Role, reader.Role) {
			continue
		}
		receipts = append(receipts, receipt)
	}
	receipts = append(receipts, ReadReceipt{Product: reader.Product, Role: reader.Role, Moment: moment})
	candidate.readReceipts = ReadReceiptList{Items: receipts}

	builder := tacticalpatterns.Commit(a.model, candidate, boundedContext).
		ValidateCommand(existingMessageRule())
	return finishCommand(builder, warning)
}

func reject(model *AnemicModel, reason string) *result.AggregateResult {
	return tacticalpatterns.Commit(model, model, boundedContext).
		ValidateCommand(rejectionRule(reason)).
		WithoutStateAssertions()
}

func finishCommand(builder tacticalpatterns.CommandValidationBuilder, warning string) *result.AggregateResult {
	if warning != "" {
		builder = builder.ValidateCommand(versionWarningRule(warning))
	}
	return builder.WithoutStateAssertions()
}

func resolveVersion(previous int64, command characteristics.CommandToAggregate) (int64, string) {
	requested := command.Version()
	if requested <= 0 {
		requested = time.Now().UTC().UnixMilli()
	}
	if previous == 0 || requested > previous {
		return requested, ""
	}
	if previous == math.MaxInt64 {
		panic("version: достигнут максимум DTF Version, previous+1 невозможен")
	}
	adjusted := previous + 1
	return adjusted, fmt.Sprintf("version: входная метка %d не монотонна; использована %d (previous+1)", requested, adjusted)
}
