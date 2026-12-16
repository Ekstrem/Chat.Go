package messages_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	seedserialization "github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/serialization"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

func newMessageSerializer(t *testing.T) *seedserialization.JSONEnvelopeSerializer {
	t.Helper()
	serializer, err := messages.NewJSONEnvelopeSerializer()
	if err != nil {
		t.Fatalf("NewJSONEnvelopeSerializer() error = %v", err)
	}
	return serializer
}

func TestValueObjectRegistryUsesCurrentDotNetAliases(t *testing.T) {
	serializer := newMessageSerializer(t)
	values := map[string]any{
		"Root":           messages.MessageRoot{Product: "Chat", Role: "@BE", Timestamp: 100},
		"Text":           messages.MessageText{Value: "text"},
		"To":             messages.Addressee{Items: []messages.AddresseeItem{{Product: "Chat", Role: "@DO"}}},
		"AddresseeItem":  messages.AddresseeItem{Product: "Chat", Role: "@DO"},
		"Attachments":    messages.AttachmentList{Items: []uuid.UUID{}},
		"Reply":          messages.Reply{},
		"ExtendedFields": messages.ExtendedFields{Items: map[string]string{}},
		"ReadReceipts":   messages.ReadReceiptList{Items: []messages.ReadReceipt{}},
		"ReadReceipt":    messages.ReadReceipt{Product: "Chat", Role: "@DO", Moment: 100},
	}
	wantAliases := map[string]string{
		"Root":           "MessageRoot",
		"Text":           "MessageText",
		"To":             "MessageAddressee",
		"AddresseeItem":  "MessageAddresseeItem",
		"Attachments":    "MessageAttachments",
		"Reply":          "MessageReply",
		"ExtendedFields": "MessageExtendedFields",
		"ReadReceipts":   "MessageReceipts",
		"ReadReceipt":    "MessageReadReceipt",
	}

	data, err := serializer.Serialize(values)
	if err != nil {
		t.Fatalf("Serialize() error = %v", err)
	}
	var envelopes []struct {
		Key  string `json:"key"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &envelopes); err != nil {
		t.Fatalf("json.Unmarshal(envelopes) error = %v", err)
	}
	if len(envelopes) != len(wantAliases) {
		t.Fatalf("envelope count = %d, want %d: %s", len(envelopes), len(wantAliases), data)
	}
	for _, envelope := range envelopes {
		if want := wantAliases[envelope.Key]; envelope.Type != want {
			t.Errorf("key %q alias = %q, want %q", envelope.Key, envelope.Type, want)
		}
	}

	decoded, err := serializer.Deserialize(data)
	if err != nil {
		t.Fatalf("Deserialize() error = %v", err)
	}
	for key, want := range values {
		if gotType, wantType := reflect.TypeOf(decoded[key]), reflect.TypeOf(want); gotType != wantType {
			t.Errorf("decoded %q type = %v, want %v", key, gotType, wantType)
		}
		if !reflect.DeepEqual(decoded[key], want) {
			t.Errorf("decoded %q = %#v, want %#v", key, decoded[key], want)
		}
	}
}

func TestJSONEnvelopeSerializerRoundTripIsDeterministicAndLossless(t *testing.T) {
	serializer := newMessageSerializer(t)
	const version int64 = 9_007_199_254_740_993 // Above JavaScript's exact-integer range.
	text := "Первая строка\n第二行 — Žluťoučký 世界 🙂"
	operation := messages.NewAggregate(messages.NewDefaultAnemicModel(uuid.New())).SendMessage(
		command(messages.CommandSendMessage, version),
		"Chat",
		"@BE",
		"@DO + @TE@XDiary",
		text,
		nil,
		nil,
		nil,
	)
	requireStatus(t, operation, result.Success)
	model := modelFrom(t, operation)
	original := model.GetValueObjects()

	var first []byte
	for iteration := 0; iteration < 25; iteration++ {
		data, err := serializer.Serialize(original)
		if err != nil {
			t.Fatalf("Serialize() iteration %d error = %v", iteration, err)
		}
		if iteration == 0 {
			first = append([]byte(nil), data...)
		} else if !bytes.Equal(data, first) {
			t.Fatalf("Serialize() iteration %d is nondeterministic\n got: %s\nwant: %s", iteration, data, first)
		}
	}

	// Domain-required empty collections stay []/{}, while the optional reply is null.
	for _, fragment := range []string{
		`"type":"MessageAttachments","payload":{"items":[]}`,
		`"type":"MessageExtendedFields","payload":{"items":{}}`,
		`"type":"MessageReceipts","payload":{"items":[]}`,
		`"type":"MessageReply","payload":{"to":null}`,
	} {
		if !strings.Contains(string(first), fragment) {
			t.Errorf("serialized envelope lacks %s: %s", fragment, first)
		}
	}

	decoded, err := serializer.Deserialize(first)
	if err != nil {
		t.Fatalf("Deserialize() error = %v", err)
	}
	if !reflect.DeepEqual(decoded, original) {
		t.Fatalf("round trip = %#v, want %#v", decoded, original)
	}
	root := decoded["Root"].(messages.MessageRoot)
	if root.Timestamp != version || decoded["Text"].(messages.MessageText).Value != text {
		t.Fatalf("round trip lost int64/Unicode: root=%#v text=%q", root, decoded["Text"].(messages.MessageText).Value)
	}
	if decoded["Attachments"].(messages.AttachmentList).Items == nil ||
		decoded["ExtendedFields"].(messages.ExtendedFields).Items == nil ||
		decoded["ReadReceipts"].(messages.ReadReceiptList).Items == nil {
		t.Fatal("round trip turned domain-required empty collections into null")
	}

	receiptValues := map[string]any{
		"ReadReceipts": messages.ReadReceiptList{Items: []messages.ReadReceipt{{
			Product: "Chat", Role: "@DO", Moment: 9_223_372_036_854_775_806,
		}}},
	}
	receiptJSON, err := serializer.Serialize(receiptValues)
	if err != nil {
		t.Fatalf("Serialize(receipt) error = %v", err)
	}
	receiptDecoded, err := serializer.Deserialize(receiptJSON)
	if err != nil {
		t.Fatalf("Deserialize(receipt) error = %v", err)
	}
	if got := receiptDecoded["ReadReceipts"].(messages.ReadReceiptList).Items[0].Moment; got != 9_223_372_036_854_775_806 {
		t.Fatalf("receipt Moment = %d, want int64 value preserved", got)
	}
}

func TestJSONEnvelopeSerializerPropagatesDecodeFailures(t *testing.T) {
	serializer := newMessageSerializer(t)
	tests := []struct {
		name    string
		payload string
		want    error
	}{
		{name: "malformed JSON", payload: `[`, want: seedserialization.ErrInvalidPayload},
		{name: "wrong payload field", payload: `[{"key":"Root","type":"MessageRoot","payload":{"product":"Chat","role":"@BE","timestamp":"100"}}]`},
		{name: "unknown alias", payload: `[{"key":"Root","type":"Not.Registered","payload":{"product":"Chat","role":"@BE","timestamp":100}}]`, want: seedserialization.ErrUnknownAlias},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decoded, err := serializer.Deserialize([]byte(test.payload))
			if err == nil || (test.want != nil && !errors.Is(err, test.want)) {
				t.Fatalf("Deserialize() error = %v, want non-nil matching %v", err, test.want)
			}
			if decoded != nil {
				t.Fatalf("Deserialize() values = %#v, want nil on failure", decoded)
			}
		})
	}
}

func TestJSONEnvelopeSerializerSnapshotsDoNotAliasInputsOrLaterDecodes(t *testing.T) {
	serializer := newMessageSerializer(t)
	replyTo := uuid.New()
	original := map[string]any{
		"To":             messages.Addressee{Items: []messages.AddresseeItem{{Product: "Chat", Role: "@DO"}}},
		"Attachments":    messages.AttachmentList{Items: []uuid.UUID{uuid.New()}},
		"ExtendedFields": messages.ExtendedFields{Items: map[string]string{"priority": "high"}},
		"Reply":          messages.Reply{To: &replyTo},
		"ReadReceipts":   messages.ReadReceiptList{Items: []messages.ReadReceipt{{Product: "Chat", Role: "@DO", Moment: 100}}},
	}
	data, err := serializer.Serialize(original)
	if err != nil {
		t.Fatalf("Serialize() error = %v", err)
	}

	to := original["To"].(messages.Addressee)
	to.Items[0].Role = "@MUTATED"
	attachments := original["Attachments"].(messages.AttachmentList)
	attachments.Items[0] = uuid.Nil
	fields := original["ExtendedFields"].(messages.ExtendedFields)
	fields.Items["priority"] = "changed"
	*original["Reply"].(messages.Reply).To = uuid.Nil
	receipts := original["ReadReceipts"].(messages.ReadReceiptList)
	receipts.Items[0].Moment = 999

	first, err := serializer.Deserialize(data)
	if err != nil {
		t.Fatalf("first Deserialize() error = %v", err)
	}
	if got := first["To"].(messages.Addressee).Items[0].Role; got != "@DO" {
		t.Fatalf("serialized bytes aliased input addressee: %q", got)
	}
	if got := first["ExtendedFields"].(messages.ExtendedFields).Items["priority"]; got != "high" {
		t.Fatalf("serialized bytes aliased input fields: %q", got)
	}

	firstTo := first["To"].(messages.Addressee)
	firstTo.Items[0].Role = "@CHANGED_DECODE"
	firstFields := first["ExtendedFields"].(messages.ExtendedFields)
	firstFields.Items["priority"] = "changed-decode"
	second, err := serializer.Deserialize(data)
	if err != nil {
		t.Fatalf("second Deserialize() error = %v", err)
	}
	if got := second["To"].(messages.Addressee).Items[0].Role; got != "@DO" {
		t.Fatalf("second decode shared addressee with first: %q", got)
	}
	if got := second["ExtendedFields"].(messages.ExtendedFields).Items["priority"]; got != "high" {
		t.Fatalf("second decode shared fields with first: %q", got)
	}
}

var _ messages.ValueObjectSerializer = (*seedserialization.JSONEnvelopeSerializer)(nil)
