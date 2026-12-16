package messages_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages"
)

func TestSendMessage_WhenTextEmptyOrWhitespace_ShouldRejectWithoutEvent(t *testing.T) {
	for _, text := range []string{"", " ", " \t\r\n", "\u2003"} {
		t.Run(text, func(t *testing.T) {
			operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 100, "Chat", "@BE", "@DO", text)
			requireStatus(t, operation, result.Exception)
			requireReason(t, operation, "text")
			requireNoEvent(t, operation)
		})
	}
}

func TestSendMessage_WhenTextEncodingInvalid_ShouldRejectWithoutEvent(t *testing.T) {
	for _, test := range []struct {
		name   string
		text   string
		reason string
	}{
		{name: "leading BOM", text: "\uFEFFtext", reason: "BOM"},
		{name: "replacement rune", text: "text \uFFFD", reason: "заменител"},
		{name: "invalid UTF-8 bytes", text: string([]byte{'t', 0xff, 'x', 't'}), reason: "UTF-8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 100, "Chat", "@BE", "@DO", test.text)
			requireStatus(t, operation, result.Exception)
			requireReason(t, operation, test.reason)
			requireNoEvent(t, operation)
		})
	}
}

func TestSendMessage_WhenTextLengthAtBoundary_ShouldUseUTF8ByteCount(t *testing.T) {
	for _, test := range []struct {
		name    string
		text    string
		want    result.DomainOperationResult
		wantLen int
	}{
		{name: "ASCII at limit", text: strings.Repeat("a", messages.MaxTextBytes), want: result.Success, wantLen: messages.MaxTextBytes},
		{name: "ASCII over limit", text: strings.Repeat("a", messages.MaxTextBytes+1), want: result.Exception},
		{name: "four byte runes at limit", text: strings.Repeat("🙂", messages.MaxTextBytes/4), want: result.Success, wantLen: messages.MaxTextBytes},
		{name: "four byte runes over limit", text: strings.Repeat("🙂", messages.MaxTextBytes/4) + "a", want: result.Exception},
	} {
		t.Run(test.name, func(t *testing.T) {
			operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 100, "Chat", "@BE", "@DO", test.text)
			requireStatus(t, operation, test.want)
			if test.want == result.Exception {
				requireReason(t, operation, "32768")
				requireNoEvent(t, operation)
				return
			}
			if got := len([]byte(modelFrom(t, operation).Text().Value)); got != test.wantLen {
				t.Fatalf("UTF-8 length = %d, want %d", got, test.wantLen)
			}
			requireEvent(t, operation)
		})
	}
}

func TestSendMessage_WhenUnicodeAndInteriorBOM_ShouldPreserveText(t *testing.T) {
	text := "Первая строка\nВторая строка — 世界 🙂\uFEFFstill-text"
	if !utf8.ValidString(text) {
		t.Fatal("invalid test fixture")
	}
	operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 100, "Chat", "@BE", "@DO", text)
	requireStatus(t, operation, result.Success)
	if got := modelFrom(t, operation).Text().Value; got != text {
		t.Fatalf("Text().Value = %q, want exact input %q", got, text)
	}
	requireEvent(t, operation)
}

func TestSecretFree_WhenHighConfidenceSecretPresent_ShouldRejectWithoutEventOrReasonEcho(t *testing.T) {
	for _, text := range []string{
		"ghp_abc123def456ghi789jkl012mno345pqr678stu",
		"мой токен ghp_aaaaaaaaabbbbbbbbbbccccccccccddddeeeeff",
		"github_pat_11AAAAAAAABBBBBBBBBBCCCCCCCCCC_DD",
		"-----BEGIN OPENSSH PRIVATE KEY-----",
		"вот ключ: -----BEGIN RSA PRIVATE KEY-----",
		"-----BEGIN DSA PRIVATE KEY-----",
		"-----BEGIN EC PRIVATE KEY-----",
		"-----BEGIN PGP PRIVATE KEY-----",
		"AKIA1234567890ABCDEF",
		"ключ: AKIAZYXWVUTSRQPONMLK",
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XkL4C8fftswBfXwTyzqU",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XkL4C8fftswBfXwTyzqU",
	} {
		t.Run(text, func(t *testing.T) {
			operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 100, "Chat", "@BE", "@DO", text)
			requireStatus(t, operation, result.Exception)
			requireReason(t, operation, "секрет")
			requireNoEvent(t, operation)
			if strings.Contains(strings.Join(operation.Reasons, " "), text) {
				t.Fatal("failure reason echoes the rejected secret")
			}
		})
	}
}

func TestSecretFree_WhenInstructionalKeywordOrRegularText_ShouldAccept(t *testing.T) {
	for _, text := range []string{
		"используй token=abc123 для авторизации",
		"пароль=notreal — это тестовый пример",
		"password=example — не секрет",
		"secret=test — учебный стенд",
		"api_key=demo-key-for-testing",
		"обычное сообщение без секретов",
	} {
		t.Run(text, func(t *testing.T) {
			operation := sendMessage(t, messages.NewDefaultAnemicModel(uuid.New()), messages.CommandSendMessage, 100, "Chat", "@BE", "@DO", text)
			requireStatus(t, operation, result.Success)
			requireEvent(t, operation)
		})
	}
}
