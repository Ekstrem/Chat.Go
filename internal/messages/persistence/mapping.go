package persistence

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

// BoundedContextName is the published current BC-Messages context.
const BoundedContextName = "Chat"

// ErrInvalidDomainEvent reports an event that lacks the checked command/result
// data required by the typed Event Store mapping.
var ErrInvalidDomainEvent = errors.New("messages persistence: invalid domain event")

// MapDomainEvent maps the current framework event to its PostgreSQL row using
// the BC-Messages typed value-object serializer. DomainEvent.Ver is the acted-on
// version and is deliberately NOT stored in DomainEventEntry.Version: the row's
// Version is the resulting event.Command.Version. CreatedAt is left for the
// repository's UTC append-time default.
func MapDomainEvent(
	serializer messages.ValueObjectSerializer,
	event *events.DomainEvent,
) (commandpostgres.DomainEventEntry, error) {
	if isNilPersistenceValue(serializer) {
		return commandpostgres.DomainEventEntry{}, errors.New("messages persistence: value object serializer is nil")
	}
	if event == nil || event.Command == nil {
		return commandpostgres.DomainEventEntry{}, fmt.Errorf("%w: event or command is nil", ErrInvalidDomainEvent)
	}
	if event.AggregateID == uuid.Nil {
		return commandpostgres.DomainEventEntry{}, fmt.Errorf("%w: aggregate ID is nil", ErrInvalidDomainEvent)
	}
	if event.Command.Version() <= 0 {
		return commandpostgres.DomainEventEntry{}, fmt.Errorf("%w: resulting version must be positive", ErrInvalidDomainEvent)
	}
	if event.ContextName == "" {
		return commandpostgres.DomainEventEntry{}, fmt.Errorf("%w: published context name is empty", ErrInvalidDomainEvent)
	}
	if event.ResultStatus != result.Success && event.ResultStatus != result.WithWarnings {
		return commandpostgres.DomainEventEntry{}, fmt.Errorf("%w: result status %d is not publishable", ErrInvalidDomainEvent, event.ResultStatus)
	}
	changed, err := serializer.Serialize(event.ChangedValueObjects)
	if err != nil {
		return commandpostgres.DomainEventEntry{}, fmt.Errorf("messages persistence: serialize changed value objects: %w", err)
	}
	return commandpostgres.DomainEventEntry{
		ID:                      event.AggregateID,
		Version:                 event.Command.Version(),
		CorrelationToken:        event.Command.CorrelationToken(),
		BoundedContext:          event.ContextName,
		CommandName:             event.Command.CommandName(),
		SubjectName:             event.Command.SubjectName(),
		ChangedValueObjectsJSON: string(changed),
		Result:                  event.ResultStatus.String(),
	}, nil
}

// ProjectionApplier is the single incremental/rebuild projection capability.
type ProjectionApplier interface {
	Apply(ctx context.Context, entry commandpostgres.DomainEventEntry) error
}

// DurableEventBus is the durable DomainEventHandler for current BC-Messages.
// Register it with events.DurableEventBus.SubscribeDurable. It does not replace
// the bus itself and adds no asynchronous delivery or outbox behavior.
type DurableEventBus struct {
	store      commandpostgres.ExpectedVersionEventStoreRepository
	serializer messages.ValueObjectSerializer
	projector  ProjectionApplier
}

// NewDurableEventBus validates the append, serialization, and shared projection
// dependencies. The concrete store is normally FullEventSourcingRepository.
func NewDurableEventBus(
	store commandpostgres.ExpectedVersionEventStoreRepository,
	serializer messages.ValueObjectSerializer,
	projector ProjectionApplier,
) (*DurableEventBus, error) {
	if isNilPersistenceValue(store) {
		return nil, errors.New("messages persistence: expected-version event store is nil")
	}
	if isNilPersistenceValue(serializer) {
		return nil, errors.New("messages persistence: value object serializer is nil")
	}
	if isNilPersistenceValue(projector) {
		return nil, errors.New("messages persistence: projection applier is nil")
	}
	return &DurableEventBus{store: store, serializer: serializer, projector: projector}, nil
}

// HandleEvent first commits SaveEventExpected with event.Version (the acted-on
// model version), then calls Projector.Apply with the committed row. An append
// error prevents Apply. An Apply error is returned but cannot erase the already
// committed event; the two operations do not share a database transaction.
func (b *DurableEventBus) HandleEvent(ctx context.Context, event *events.DomainEvent) error {
	if b == nil {
		return errors.New("messages persistence: durable event bus is nil")
	}
	if ctx == nil {
		return errors.New("messages persistence: context is nil")
	}
	entry, err := MapDomainEvent(b.serializer, event)
	if err != nil {
		return err
	}
	if err := b.store.SaveEventExpected(ctx, &entry, event.Version()); err != nil {
		return fmt.Errorf("messages persistence: append aggregate %s at resulting version %d with expected acted-on version %d: %w",
			entry.ID, entry.Version, event.Version(), err)
	}
	if err := b.projector.Apply(ctx, entry); err != nil {
		return fmt.Errorf("messages persistence: project committed aggregate %s event at version %d: %w", entry.ID, entry.Version, err)
	}
	return nil
}

func isNilPersistenceValue(value any) bool {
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

var _ events.DomainEventHandler = (*DurableEventBus)(nil)
