package messages

import (
	"fmt"

	seedserialization "github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
)

// ValueObjectSerializer is the current Go JSON-envelope capability used by
// Message event persistence and replay. It is satisfied by
// *serialization.JSONEnvelopeSerializer.
type ValueObjectSerializer interface {
	Serialize(valueObjects map[string]any) ([]byte, error)
	Deserialize(data []byte) (map[string]any, error)
}

// NewValueObjectRegistry registers the exact aliases used by the active .NET
// ChatValueObjectRegistry. Value factories make decoded values have the same
// concrete shapes as AnemicModel.GetValueObjects instead of pointer shapes.
func NewValueObjectRegistry() (*seedserialization.Registry, error) {
	registry := seedserialization.NewRegistry()
	registrations := []struct {
		alias   string
		factory seedserialization.Factory
	}{
		{alias: "MessageRoot", factory: func() any { return MessageRoot{} }},
		{alias: "MessageText", factory: func() any { return MessageText{} }},
		{alias: "MessageAddressee", factory: func() any { return Addressee{} }},
		{alias: "MessageAddresseeItem", factory: func() any { return AddresseeItem{} }},
		{alias: "MessageAttachments", factory: func() any { return AttachmentList{} }},
		{alias: "MessageReply", factory: func() any { return Reply{} }},
		{alias: "MessageExtendedFields", factory: func() any { return ExtendedFields{} }},
		{alias: "MessageReceipts", factory: func() any { return ReadReceiptList{} }},
		{alias: "MessageReadReceipt", factory: func() any { return ReadReceipt{} }},
	}
	for _, registration := range registrations {
		if err := registry.Register(registration.alias, registration.factory); err != nil {
			return nil, fmt.Errorf("messages: register value object alias %q: %w", registration.alias, err)
		}
	}
	return registry, nil
}

// NewJSONEnvelopeSerializer constructs the current library v1 serializer.
// It deterministically sorts envelope keys; encoding/json also sorts string
// map keys. Compatibility here is semantic: no generated .NET golden payload
// or shared .NET/Go database round-trip is claimed.
func NewJSONEnvelopeSerializer() (*seedserialization.JSONEnvelopeSerializer, error) {
	registry, err := NewValueObjectRegistry()
	if err != nil {
		return nil, err
	}
	return seedserialization.NewJSONEnvelopeSerializer(registry), nil
}
