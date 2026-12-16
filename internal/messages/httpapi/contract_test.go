package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestSemanticCommandValidationUsesExactResultDTO(t *testing.T) {
	validToken := uuid.New()
	validMessage := uuid.New()
	tests := []struct {
		name string
		path string
		body string
	}{
		{
			name: "Nil correlation token",
			path: "/messages/send",
			body: `{"correlationToken":"00000000-0000-0000-0000-000000000000","product":"Chat","role":"@BE","to":"@DO","text":"text"}`,
		},
		{
			name: "required product",
			path: "/messages/send",
			body: fmt.Sprintf(`{"correlationToken":%q,"role":"@BE","to":"@DO","text":"text"}`, validToken),
		},
		{
			name: "required attachment role",
			path: "/messages/" + validMessage.String() + "/attachments",
			body: fmt.Sprintf(`{"correlationToken":%q,"attachmentId":%q}`, validToken, uuid.New()),
		},
		{
			name: "required attachment ID",
			path: "/messages/" + validMessage.String() + "/attachments",
			body: fmt.Sprintf(`{"correlationToken":%q,"attachmentId":"00000000-0000-0000-0000-000000000000","role":"@BE"}`, validToken),
		},
		{
			name: "required addressee",
			path: "/messages/" + validMessage.String() + "/read",
			body: fmt.Sprintf(`{"correlationToken":%q}`, validToken),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newHandlerFixture(t)
			response := performRequest(fixture.handler, http.MethodPost, test.path, test.body, nil)
			assertStatusAndJSON(t, response, http.StatusBadRequest)
			var payload map[string]json.RawMessage
			decodeResponse(t, response, &payload)
			if len(payload) != 3 || string(payload["success"]) != "false" ||
				string(payload["messageId"]) != `"00000000-0000-0000-0000-000000000000"` || payload["reasons"] == nil {
				t.Fatalf("semantic validation must use command Result DTO: %s", response.Body.String())
			}
			if fixture.cmd.calls != 0 {
				t.Fatalf("invalid semantic command reached application service %d times", fixture.cmd.calls)
			}
		})
	}
}
