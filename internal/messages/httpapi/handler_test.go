package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Ekstrem/Chat.Go/internal/messages/commands"
	"github.com/Ekstrem/Chat.Go/internal/messages/httpapi"
	"github.com/Ekstrem/Chat.Go/internal/messages/queries"
)

type fakeCommands struct {
	send  func(context.Context, commands.SendMessageCommand) (commands.Result, error)
	add   func(context.Context, commands.AddAttachmentCommand) (commands.Result, error)
	read  func(context.Context, commands.ReadMessageCommand) (commands.Result, error)
	calls int
}

func (f *fakeCommands) Send(ctx context.Context, request commands.SendMessageCommand) (commands.Result, error) {
	f.calls++
	if f.send == nil {
		return commands.Result{}, errors.New("unexpected Send")
	}
	return f.send(ctx, request)
}

func (f *fakeCommands) AddAttachment(ctx context.Context, request commands.AddAttachmentCommand) (commands.Result, error) {
	f.calls++
	if f.add == nil {
		return commands.Result{}, errors.New("unexpected AddAttachment")
	}
	return f.add(ctx, request)
}

func (f *fakeCommands) Read(ctx context.Context, request commands.ReadMessageCommand) (commands.Result, error) {
	f.calls++
	if f.read == nil {
		return commands.Result{}, errors.New("unexpected Read")
	}
	return f.read(ctx, request)
}

type fakeInbox struct {
	query func(context.Context, queries.InboxQuery) (queries.InboxView, error)
}

func (f *fakeInbox) Query(ctx context.Context, query queries.InboxQuery) (queries.InboxView, error) {
	if f.query == nil {
		return queries.InboxView{Messages: []queries.InboxItemView{}}, nil
	}
	return f.query(ctx, query)
}

type fakeCursor struct {
	query func(context.Context, queries.ReadCursorQuery) (queries.ReadCursorView, error)
}

func (f *fakeCursor) Query(ctx context.Context, query queries.ReadCursorQuery) (queries.ReadCursorView, error) {
	if f.query == nil {
		return queries.ReadCursorView{}, nil
	}
	return f.query(ctx, query)
}

type fakeRecent struct {
	query func(context.Context, queries.RecentQuery) (queries.SummaryView, error)
}

func (f *fakeRecent) Query(ctx context.Context, query queries.RecentQuery) (queries.SummaryView, error) {
	if f.query == nil {
		return queries.SummaryView{Messages: []queries.SummaryItemView{}}, nil
	}
	return f.query(ctx, query)
}

type fakeSearch struct {
	query func(context.Context, queries.SearchQuery) ([]queries.MessageView, error)
}

func (f *fakeSearch) Query(ctx context.Context, query queries.SearchQuery) ([]queries.MessageView, error) {
	if f.query == nil {
		return []queries.MessageView{}, nil
	}
	return f.query(ctx, query)
}

type fakeLastTimestamp struct {
	query func(context.Context) (int64, error)
}

func (f *fakeLastTimestamp) Query(ctx context.Context) (int64, error) {
	if f.query == nil {
		return 0, nil
	}
	return f.query(ctx)
}

type handlerFixture struct {
	handler *httpapi.Handler
	cmd     *fakeCommands
	inbox   *fakeInbox
	cursor  *fakeCursor
	recent  *fakeRecent
	search  *fakeSearch
	last    *fakeLastTimestamp
}

func TestSendRouteDecodesDOTRequestAndWritesExactResultContract(t *testing.T) {
	fixture := newHandlerFixture(t)
	token := uuid.New()
	messageID := uuid.New()
	attachment := uuid.New()
	replyTo := uuid.New()
	fixture.cmd.send = func(_ context.Context, request commands.SendMessageCommand) (commands.Result, error) {
		if request.CorrelationToken != token || request.Product != "Chat" || request.Role != "@BE" ||
			request.To != "@DO + @TE@XDiary" || request.Text != "hello 世界" ||
			!reflect.DeepEqual(request.Attachments, []uuid.UUID{attachment}) || request.ReplyTo == nil || *request.ReplyTo != replyTo ||
			!reflect.DeepEqual(request.ExtendedFields, map[string]string{"priority": "high"}) {
			t.Fatalf("Send request = %#v", request)
		}
		return commands.NewSuccess(messageID, []string{"corrected"}), nil
	}
	body := fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO + @TE@XDiary","text":"hello 世界","attachments":[%q],"replyTo":%q,"extendedFields":{"priority":"high"}}`,
		token, attachment, replyTo)
	response := performRequest(fixture.handler, http.MethodPost, "/messages/send", body, nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if got := response.Header().Get("X-Correlation-Id"); got != token.String() {
		t.Fatalf("X-Correlation-Id = %q, want command token %s", got, token)
	}
	var payload map[string]json.RawMessage
	decodeResponse(t, response, &payload)
	if len(payload) != 3 || payload["success"] == nil || payload["messageId"] == nil || payload["reasons"] == nil {
		t.Fatalf("command JSON properties = %v", payload)
	}
	if string(payload["success"]) != "true" || string(payload["messageId"]) != fmt.Sprintf("%q", messageID) || string(payload["reasons"]) != `["corrected"]` {
		t.Fatalf("command JSON = %s", response.Body.String())
	}

	// Omitted .NET nullable collections cross the HTTP boundary as [] and {}.
	fixture.cmd.send = func(_ context.Context, request commands.SendMessageCommand) (commands.Result, error) {
		if request.Attachments == nil || request.ExtendedFields == nil {
			t.Fatalf("omitted collections became nil: attachments=%#v extendedFields=%#v", request.Attachments, request.ExtendedFields)
		}
		return commands.NewSuccess(messageID, nil), nil
	}
	body = fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"empty collections"}`, token)
	response = performRequest(fixture.handler, http.MethodPost, "/messages/send", body, nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"reasons":[]`) {
		t.Fatalf("empty reasons are not []: %s", response.Body.String())
	}
}

func TestAddAttachmentAndReadRoutesParsePathAndBody(t *testing.T) {
	messageID := uuid.New()
	attachmentID := uuid.New()
	token := uuid.New()
	t.Run("attachment", func(t *testing.T) {
		fixture := newHandlerFixture(t)
		fixture.cmd.add = func(_ context.Context, request commands.AddAttachmentCommand) (commands.Result, error) {
			if request.CorrelationToken != token || request.MessageID != messageID || request.AttachmentID != attachmentID || request.Role != "@BE" {
				t.Fatalf("AddAttachment request = %#v", request)
			}
			return commands.NewSuccess(messageID, nil), nil
		}
		body := fmt.Sprintf(`{"correlationToken":%q,"attachmentId":%q,"role":"@BE"}`, token, attachmentID)
		response := performRequest(fixture.handler, http.MethodPost, "/messages/"+messageID.String()+"/attachments", body, nil)
		assertStatusAndJSON(t, response, http.StatusOK)
		if fixture.cmd.calls != 1 {
			t.Fatalf("command calls = %d", fixture.cmd.calls)
		}
	})
	t.Run("read", func(t *testing.T) {
		fixture := newHandlerFixture(t)
		fixture.cmd.read = func(_ context.Context, request commands.ReadMessageCommand) (commands.Result, error) {
			if request.CorrelationToken != token || request.MessageID != messageID || request.Addressee != "@DO@Chat" {
				t.Fatalf("Read request = %#v", request)
			}
			return commands.NewSuccess(messageID, nil), nil
		}
		body := fmt.Sprintf(`{"correlationToken":%q,"addressee":"@DO@Chat"}`, token)
		response := performRequest(fixture.handler, http.MethodPost, "/messages/"+messageID.String()+"/read", body, nil)
		assertStatusAndJSON(t, response, http.StatusOK)
		if fixture.cmd.calls != 1 {
			t.Fatalf("command calls = %d", fixture.cmd.calls)
		}
	})
}

func TestCommandResultStatusMapping(t *testing.T) {
	token := uuid.New()
	messageID := uuid.New()
	tests := []struct {
		name   string
		result commands.Result
		status int
	}{
		{name: "success", result: commands.NewSuccess(messageID, nil), status: http.StatusOK},
		{name: "warnings remain success", result: commands.NewSuccess(messageID, []string{"warning"}), status: http.StatusOK},
		{name: "domain exception", result: commands.NewFailure([]string{"invalid text"}), status: http.StatusBadRequest},
		{name: "missing aggregate", result: commands.NewNotFound("missing"), status: http.StatusNotFound},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newHandlerFixture(t)
			fixture.cmd.send = func(context.Context, commands.SendMessageCommand) (commands.Result, error) { return test.result, nil }
			body := fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"text"}`, token)
			response := performRequest(fixture.handler, http.MethodPost, "/messages/send", body, nil)
			assertStatusAndJSON(t, response, test.status)
			if strings.Contains(response.Body.String(), "NotFound") || strings.Contains(response.Body.String(), "notFound") {
				t.Fatalf("internal not-found marker leaked: %s", response.Body.String())
			}
		})
	}
}

func TestMalformedTrailingAndInvalidCommandRequestsReturn400(t *testing.T) {
	validID := uuid.New()
	validToken := uuid.New()
	validSend := fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"text"}`, validToken)
	validAdd := fmt.Sprintf(`{"correlationToken":%q,"attachmentId":%q,"role":"@BE"}`, validToken, uuid.New())
	validRead := fmt.Sprintf(`{"correlationToken":%q,"addressee":"@DO"}`, validToken)
	tests := []struct {
		name string
		path string
		body string
	}{
		{name: "empty body", path: "/messages/send", body: ""},
		{name: "malformed", path: "/messages/send", body: `{"correlationToken":`},
		{name: "trailing JSON value", path: "/messages/send", body: validSend + ` {}`},
		{name: "trailing garbage", path: "/messages/send", body: validSend + ` garbage`},
		{name: "invalid token UUID", path: "/messages/send", body: `{"correlationToken":"not-a-uuid","product":"Chat","role":"@BE","to":"@DO","text":"text"}`},
		{name: "Nil token", path: "/messages/send", body: `{"correlationToken":"00000000-0000-0000-0000-000000000000","product":"Chat","role":"@BE","to":"@DO","text":"text"}`},
		{name: "missing product", path: "/messages/send", body: fmt.Sprintf(`{"correlationToken":%q,"role":"@BE","to":"@DO","text":"text"}`, validToken)},
		{name: "blank role", path: "/messages/send", body: fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"  ","to":"@DO","text":"text"}`, validToken)},
		{name: "invalid reply UUID", path: "/messages/send", body: fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"text","replyTo":"bad"}`, validToken)},
		{name: "malformed attachment", path: "/messages/" + validID.String() + "/attachments", body: `{"correlationToken":`},
		{name: "trailing attachment", path: "/messages/" + validID.String() + "/attachments", body: validAdd + ` []`},
		{name: "missing attachment role", path: "/messages/" + validID.String() + "/attachments", body: fmt.Sprintf(`{"correlationToken":%q,"attachmentId":%q}`, validToken, uuid.New())},
		{name: "Nil attachment UUID", path: "/messages/" + validID.String() + "/attachments", body: fmt.Sprintf(`{"correlationToken":%q,"attachmentId":"00000000-0000-0000-0000-000000000000","role":"@BE"}`, validToken)},
		{name: "invalid message path UUID", path: "/messages/not-a-uuid/attachments", body: validAdd},
		{name: "malformed read", path: "/messages/" + validID.String() + "/read", body: `{"correlationToken":`},
		{name: "trailing read", path: "/messages/" + validID.String() + "/read", body: validRead + ` {}`},
		{name: "missing addressee", path: "/messages/" + validID.String() + "/read", body: fmt.Sprintf(`{"correlationToken":%q}`, validToken)},
		{name: "invalid read path UUID", path: "/messages/not-a-uuid/read", body: validRead},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newHandlerFixture(t)
			response := performRequest(fixture.handler, http.MethodPost, test.path, test.body, nil)
			assertStatusAndJSON(t, response, http.StatusBadRequest)
			assertErrorReasons(t, response)
			if fixture.cmd.calls != 0 {
				t.Fatalf("invalid request reached commands %d times", fixture.cmd.calls)
			}
		})
	}
}

func TestExactRoutesWrongMethodsAndNotFoundUseJSON(t *testing.T) {
	fixture := newHandlerFixture(t)
	tests := []struct {
		method string
		path   string
		status int
	}{
		{method: http.MethodGet, path: "/messages/send", status: http.StatusMethodNotAllowed},
		{method: http.MethodPost, path: "/messages/inbox", status: http.StatusMethodNotAllowed},
		{method: http.MethodGet, path: "/messages/" + uuid.NewString() + "/read", status: http.StatusMethodNotAllowed},
		{method: http.MethodPost, path: "/hc", status: http.StatusMethodNotAllowed},
		{method: http.MethodGet, path: "/messages/unknown", status: http.StatusNotFound},
		{method: http.MethodGet, path: "/messages/scan-secrets", status: http.StatusNotFound},
		{method: http.MethodPost, path: "/messages/send/", status: http.StatusNotFound},
		{method: http.MethodGet, path: "/not-found", status: http.StatusNotFound},
	}
	for _, test := range tests {
		response := performRequest(fixture.handler, test.method, test.path, "", nil)
		if response.Code != test.status {
			t.Errorf("%s %s status = %d, want %d; body=%s", test.method, test.path, response.Code, test.status, response.Body.String())
		}
		assertStatusAndJSON(t, response, test.status)
		assertErrorReasons(t, response)
	}
}

func TestQueryRoutesCallOnlyQueryServicesAndNormalizeCollections(t *testing.T) {
	fixture := newHandlerFixture(t)
	var inboxQuery queries.InboxQuery
	fixture.inbox.query = func(_ context.Context, query queries.InboxQuery) (queries.InboxView, error) {
		inboxQuery = query
		return queries.InboxView{Messages: nil}, nil
	}
	response := performRequest(fixture.handler, http.MethodGet, "/messages/inbox?role=%40DO&product=Chat", "", nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if inboxQuery.Role != "@DO" || inboxQuery.Product != "Chat" || !strings.Contains(response.Body.String(), `"messages":[]`) {
		t.Fatalf("inbox query/response = %#v / %s", inboxQuery, response.Body.String())
	}

	var cursorQuery queries.ReadCursorQuery
	fixture.cursor.query = func(_ context.Context, query queries.ReadCursorQuery) (queries.ReadCursorView, error) {
		cursorQuery = query
		return queries.ReadCursorView{Product: query.Product, Role: query.Role}, nil
	}
	response = performRequest(fixture.handler, http.MethodGet, "/messages/read-cursor?role=%40DO&product=Chat", "", nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if cursorQuery.Role != "@DO" || cursorQuery.Product != "Chat" || !strings.Contains(response.Body.String(), `"lastReadAt":null`) {
		t.Fatalf("cursor query/response = %#v / %s", cursorQuery, response.Body.String())
	}

	var recentQuery queries.RecentQuery
	fixture.recent.query = func(_ context.Context, query queries.RecentQuery) (queries.SummaryView, error) {
		recentQuery = query
		return queries.SummaryView{Messages: []queries.SummaryItemView{{To: nil}}}, nil
	}
	response = performRequest(fixture.handler, http.MethodGet, "/messages/recent?since=-10&limit=25&product=Chat", "", nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if recentQuery.Since != -10 || recentQuery.Limit != 25 || recentQuery.Product != "Chat" ||
		!strings.Contains(response.Body.String(), `"messages":[`) || !strings.Contains(response.Body.String(), `"to":[]`) {
		t.Fatalf("recent query/response = %#v / %s", recentQuery, response.Body.String())
	}

	var searchQuery queries.SearchQuery
	fixture.search.query = func(_ context.Context, query queries.SearchQuery) ([]queries.MessageView, error) {
		searchQuery = query
		return []queries.MessageView{{}}, nil
	}
	response = performRequest(fixture.handler, http.MethodGet, "/messages/search?text=needle&to=%40DO&from=%40BE&product=Chat&limit=7&timestamp=-100", "", nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if searchQuery.Text != "needle" || searchQuery.To != "@DO" || searchQuery.From != "@BE" || searchQuery.Product != "Chat" ||
		searchQuery.Limit != 7 || searchQuery.Timestamp == nil || *searchQuery.Timestamp != -100 {
		t.Fatalf("search query = %#v", searchQuery)
	}
	for _, fragment := range []string{`"to":[]`, `"attachments":[]`, `"extendedFields":{}`, `"readReceipts":[]`} {
		if !strings.Contains(response.Body.String(), fragment) {
			t.Errorf("search response lacks %s: %s", fragment, response.Body.String())
		}
	}

	fixture.last.query = func(context.Context) (int64, error) { return 123456789, nil }
	response = performRequest(fixture.handler, http.MethodGet, "/messages/last-timestamp", "", nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if strings.TrimSpace(response.Body.String()) != "123456789" {
		t.Fatalf("last timestamp response = %q, want numeric JSON", response.Body.String())
	}

	response = performRequest(fixture.handler, http.MethodGet, "/hc", "", nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"status":"ok"`) {
		t.Fatalf("health response = %s", response.Body.String())
	}
}

func TestQueryDefaultsAndValidationFailures(t *testing.T) {
	fixture := newHandlerFixture(t)
	var recent queries.RecentQuery
	fixture.recent.query = func(_ context.Context, query queries.RecentQuery) (queries.SummaryView, error) {
		recent = query
		return queries.SummaryView{Messages: []queries.SummaryItemView{}}, nil
	}
	response := performRequest(fixture.handler, http.MethodGet, "/messages/recent", "", nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if recent.Since != 0 || recent.Limit != queries.DefaultRecentLimit || recent.Product != "" {
		t.Fatalf("Recent defaults = %#v", recent)
	}
	var search queries.SearchQuery
	fixture.search.query = func(_ context.Context, query queries.SearchQuery) ([]queries.MessageView, error) {
		search = query
		return []queries.MessageView{}, nil
	}
	response = performRequest(fixture.handler, http.MethodGet, "/messages/search", "", nil)
	assertStatusAndJSON(t, response, http.StatusOK)
	if search.Limit != queries.DefaultSearchLimit || search.Timestamp != nil {
		t.Fatalf("Search defaults = %#v", search)
	}

	invalid := []string{
		"/messages/inbox?product=Chat",
		"/messages/inbox?role=%20%20&product=Chat",
		"/messages/inbox?role=%40DO",
		"/messages/read-cursor?product=Chat",
		"/messages/read-cursor?role=%40DO",
		"/messages/recent?since=nope",
		"/messages/recent?limit=nope",
		"/messages/recent?limit=999999999999999999999999",
		"/messages/search?limit=nope",
		"/messages/search?timestamp=nope",
		"/messages/search?timestamp=999999999999999999999999",
	}
	for _, path := range invalid {
		response = performRequest(fixture.handler, http.MethodGet, path, "", nil)
		if response.Code != http.StatusBadRequest {
			t.Errorf("GET %s status = %d, want 400", path, response.Code)
		}
		assertStatusAndJSON(t, response, http.StatusBadRequest)
		assertErrorReasons(t, response)
	}
}

func TestInfrastructureErrorsAndPanicKeepCorrelationHeader(t *testing.T) {
	t.Run("command token wins over request header", func(t *testing.T) {
		fixture := newHandlerFixture(t)
		token := uuid.New()
		fixture.cmd.send = func(context.Context, commands.SendMessageCommand) (commands.Result, error) {
			return commands.Result{}, errors.New("publish unavailable")
		}
		body := fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"text"}`, token)
		response := performRequest(fixture.handler, http.MethodPost, "/messages/send", body, map[string]string{"X-Correlation-Id": "request-header"})
		assertStatusAndJSON(t, response, http.StatusInternalServerError)
		assertErrorReasons(t, response)
		if got := response.Header().Get("X-Correlation-Id"); got != token.String() {
			t.Fatalf("X-Correlation-Id = %q, want %s", got, token)
		}
	})

	t.Run("query infrastructure error uses request header", func(t *testing.T) {
		fixture := newHandlerFixture(t)
		fixture.recent.query = func(context.Context, queries.RecentQuery) (queries.SummaryView, error) {
			return queries.SummaryView{}, errors.New("read store unavailable")
		}
		response := performRequest(fixture.handler, http.MethodGet, "/messages/recent", "", map[string]string{"X-Correlation-Id": "request-header"})
		assertStatusAndJSON(t, response, http.StatusInternalServerError)
		if got := response.Header().Get("X-Correlation-Id"); got != "request-header" {
			t.Fatalf("X-Correlation-Id = %q", got)
		}
	})

	t.Run("query infrastructure error generates UUID fallback", func(t *testing.T) {
		fixture := newHandlerFixture(t)
		fixture.last.query = func(context.Context) (int64, error) { return 0, errors.New("read store unavailable") }
		response := performRequest(fixture.handler, http.MethodGet, "/messages/last-timestamp", "", nil)
		assertStatusAndJSON(t, response, http.StatusInternalServerError)
		if got := response.Header().Get("X-Correlation-Id"); got == "" || uuid.MustParse(got) == uuid.Nil {
			t.Fatalf("generated X-Correlation-Id = %q", got)
		}
	})

	t.Run("panic recovery keeps command token", func(t *testing.T) {
		fixture := newHandlerFixture(t)
		token := uuid.New()
		fixture.cmd.send = func(context.Context, commands.SendMessageCommand) (commands.Result, error) { panic("forced panic") }
		body := fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"text"}`, token)
		response := performRequest(fixture.handler, http.MethodPost, "/messages/send", body, nil)
		assertStatusAndJSON(t, response, http.StatusInternalServerError)
		assertErrorReasons(t, response)
		if got := response.Header().Get("X-Correlation-Id"); got != token.String() {
			t.Fatalf("panic X-Correlation-Id = %q, want %s", got, token)
		}
	})
}

func TestQueryDomainValidationErrorsDoNotBecome500(t *testing.T) {
	fixture := newHandlerFixture(t)
	fixture.inbox.query = func(context.Context, queries.InboxQuery) (queries.InboxView, error) {
		return queries.InboxView{}, queries.ErrRoleRequired
	}
	response := performRequest(fixture.handler, http.MethodGet, "/messages/inbox?role=%40DO&product=Chat", "", nil)
	assertStatusAndJSON(t, response, http.StatusBadRequest)
	assertErrorReasons(t, response)
}

func newHandlerFixture(t *testing.T) *handlerFixture {
	t.Helper()
	fixture := &handlerFixture{
		cmd: &fakeCommands{}, inbox: &fakeInbox{}, cursor: &fakeCursor{}, recent: &fakeRecent{}, search: &fakeSearch{}, last: &fakeLastTimestamp{},
	}
	handler, err := httpapi.NewHandler(fixture.cmd, httpapi.QueryServices{
		Inbox: fixture.inbox, ReadCursor: fixture.cursor, Recent: fixture.recent, Search: fixture.search, LastTimestamp: fixture.last,
	})
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}
	fixture.handler = handler
	return fixture
}

func performRequest(handler http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func assertStatusAndJSON(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", response.Code, status, response.Body.String())
	}
	if contentType := response.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", contentType)
	}
}

func assertErrorReasons(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	var payload struct {
		Reasons []string `json:"reasons"`
	}
	decodeResponse(t, response, &payload)
	if payload.Reasons == nil || len(payload.Reasons) == 0 {
		t.Fatalf("error reasons = %#v; body = %s", payload.Reasons, response.Body.String())
	}
}

func decodeResponse(t *testing.T, response *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), target); err != nil {
		t.Fatalf("response is not valid JSON: %v; body = %s", err, response.Body.String())
	}
}
