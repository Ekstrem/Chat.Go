package messages

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// MaxTextBytes is the maximum UTF-8 payload size accepted by SendMessage.
const MaxTextBytes = 32 * 1024

// MessageRoot is the domain identity/content stamp: sender product, author role
// and timestamp. Product is not the recipient routing key.
type MessageRoot struct {
	Product   string `json:"product"`
	Role      string `json:"role"`
	Timestamp int64  `json:"timestamp"`
}

// MessageText is the exact message text. Validation preserves all runes and
// newlines except the explicitly forbidden leading BOM and replacement rune.
type MessageText struct {
	Value string `json:"value"`
}

// AddresseeItem identifies a recipient in the recipient's own product.
// Role is either @role or the broadcast marker ALL.
type AddresseeItem struct {
	Product string `json:"product"`
	Role    string `json:"role"`
}

// Addressee is the ordered, case-insensitively deduplicated recipient list.
type Addressee struct {
	Items []AddresseeItem `json:"items"`
	// To is accepted only for the active .NET legacy Event Store shape.
	// Rehydration materializes it into Items and clears it from canonical snapshots.
	To []string `json:"to,omitempty"`
}

// AttachmentList is the ordered set of attachment identifiers.
type AttachmentList struct {
	Items []uuid.UUID `json:"items"`
}

// Reply is the optional source-message reference.
type Reply struct {
	To *uuid.UUID `json:"to"`
}

// ExtendedFields is an opaque channel dictionary. The domain does not interpret
// its keys or values.
type ExtendedFields struct {
	Items map[string]string `json:"items"`
}

// ReadReceipt records the concrete recipient and the corrected command moment.
type ReadReceipt struct {
	Product string `json:"product"`
	Role    string `json:"role"`
	Moment  int64  `json:"moment"`
	// Addressee is the active .NET legacy Event Store property. Canonical
	// snapshots use Product and Role and leave Addressee empty.
	Addressee string `json:"addressee,omitempty"`
}

// ReadReceiptList contains at most one receipt per case-insensitive
// (Product, Role) pair.
type ReadReceiptList struct {
	Items []ReadReceipt `json:"items"`
}

func newMessageText(value string) (MessageText, error) {
	if err := validateMessageText(value); err != nil {
		return MessageText{}, err
	}
	return MessageText{Value: value}, nil
}

func validateMessageText(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("text: пустой текст сообщения")
	}
	if strings.HasPrefix(value, "\uFEFF") {
		return errors.New("text: BOM в начале текста запрещён (UTF-8 без BOM)")
	}
	if strings.ContainsRune(value, '\uFFFD') {
		return errors.New("text: обнаружены символы-заменители (нарушена кодировка UTF-8)")
	}
	if !utf8.ValidString(value) {
		return errors.New("text: нарушена кодировка UTF-8")
	}
	if len(value) > MaxTextBytes {
		return fmt.Errorf("text: превышен предел %d байт UTF-8", MaxTextBytes)
	}
	return nil
}

func parseAddressee(value, senderProduct string) (Addressee, error) {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(senderProduct) == "" {
		return Addressee{}, errors.New("to: адресат и product отправителя обязательны")
	}

	rawTokens := strings.Split(value, "+")
	tokens := make([]string, 0, len(rawTokens))
	for _, rawToken := range rawTokens {
		if token := strings.TrimSpace(rawToken); token != "" {
			tokens = append(tokens, token)
		}
	}
	if len(tokens) == 0 {
		return Addressee{}, errors.New("to: адресат обязателен")
	}

	items := make([]AddresseeItem, 0, len(tokens))
	for _, token := range tokens {
		if containsWhitespace(token) {
			return Addressee{}, fmt.Errorf("to: невалидный адресат '%s' — пробелы внутри токена запрещены", token)
		}

		var role, product string
		if equalFold(token, "ALL") || hasPrefixFold(token, "ALL@") {
			parts := strings.Split(token, "@")
			if len(parts) > 2 || (len(parts) == 2 && strings.TrimSpace(parts[1]) == "") {
				return Addressee{}, fmt.Errorf("to: невалидный адресат '%s'", token)
			}
			role = "ALL"
			product = senderProduct
			if len(parts) == 2 {
				product = parts[1]
			}
		} else {
			parts := strings.Split(token, "@")
			if len(parts) < 2 || len(parts) > 3 || parts[0] != "" ||
				strings.TrimSpace(parts[1]) == "" || (len(parts) == 3 && strings.TrimSpace(parts[2]) == "") {
				return Addressee{}, fmt.Errorf("to: невалидный адресат '%s' — ожидается @роль[@product] или ALL[@product]", token)
			}
			role = "@" + parts[1]
			product = senderProduct
			if len(parts) == 3 {
				product = parts[2]
			}
		}

		if strings.TrimSpace(product) == "" || strings.Contains(product, "@") || strings.Contains(role[1:], "@") {
			return Addressee{}, fmt.Errorf("to: невалидный адресат '%s'", token)
		}

		item := AddresseeItem{Product: product, Role: role}
		duplicate := false
		for _, existing := range items {
			if equalFold(existing.Product, item.Product) && equalFold(existing.Role, item.Role) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			items = append(items, item)
		}
	}

	addressee := Addressee{Items: items}
	if err := validateAddressee(addressee); err != nil {
		return Addressee{}, err
	}
	return addressee, nil
}

func validateAddressee(addressee Addressee) error {
	if len(addressee.Items) == 0 {
		return errors.New("to: адресат обязателен")
	}
	for _, item := range addressee.Items {
		if strings.TrimSpace(item.Product) == "" || strings.TrimSpace(item.Role) == "" ||
			containsWhitespace(item.Product) || containsWhitespace(item.Role) ||
			strings.Contains(item.Product, "@") || (len(item.Role) > 0 && strings.Contains(item.Role[1:], "@")) {
			return errors.New("to: product и role обязаны быть непустыми, без @ и пробелов внутри")
		}
	}

	for _, all := range addressee.Items {
		if !isAll(all.Role) {
			continue
		}
		for _, item := range addressee.Items {
			if equalFold(item.Product, all.Product) && !isAll(item.Role) {
				return errors.New("to: ALL нельзя совмещать с конкретной ролью того же product")
			}
		}
	}
	return nil
}

func newAttachmentList(items []uuid.UUID) AttachmentList {
	unique := make([]uuid.UUID, 0, len(items))
	seen := make(map[uuid.UUID]struct{}, len(items))
	for _, item := range items {
		if _, exists := seen[item]; exists {
			continue
		}
		seen[item] = struct{}{}
		unique = append(unique, item)
	}
	return AttachmentList{Items: unique}
}

func newExtendedFields(items map[string]string) ExtendedFields {
	cloned := cloneStrings(items)
	if cloned == nil {
		cloned = make(map[string]string)
	}
	return ExtendedFields{Items: cloned}
}

func (a Addressee) clone() Addressee {
	return Addressee{Items: cloneSlice(a.Items), To: cloneSlice(a.To)}
}

func (a AttachmentList) clone() AttachmentList {
	return AttachmentList{Items: cloneSlice(a.Items)}
}

func (r Reply) clone() Reply {
	return Reply{To: cloneUUID(r.To)}
}

func (e ExtendedFields) clone() ExtendedFields {
	return ExtendedFields{Items: cloneStrings(e.Items)}
}

func (r ReadReceiptList) clone() ReadReceiptList {
	return ReadReceiptList{Items: cloneSlice(r.Items)}
}

func cloneSlice[T any](items []T) []T {
	if items == nil {
		return nil
	}
	cloned := make([]T, len(items))
	copy(cloned, items)
	return cloned
}

func cloneStrings(items map[string]string) map[string]string {
	if items == nil {
		return nil
	}
	cloned := make(map[string]string, len(items))
	for key, value := range items {
		cloned[key] = value
	}
	return cloned
}

func cloneUUID(id *uuid.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	cloned := *id
	return &cloned
}

func containsWhitespace(value string) bool {
	return strings.IndexFunc(value, unicode.IsSpace) >= 0
}

func equalFold(left, right string) bool {
	return strings.EqualFold(left, right)
}

func hasPrefixFold(value, prefix string) bool {
	return len(value) >= len(prefix) && strings.EqualFold(value[:len(prefix)], prefix)
}

func isAll(role string) bool {
	return strings.EqualFold(role, "ALL")
}
