//go:build integration

package runtime_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/messages"
	"github.com/Ekstrem/Chat.Go/internal/messages/commands"
	"github.com/Ekstrem/Chat.Go/internal/messages/httpapi"
	"github.com/Ekstrem/Chat.Go/internal/messages/queries"
)

type runtimeHTTPResponse struct {
	Status int
	Header http.Header
	Body   []byte
}

func TestSelfHostedAPIContract(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool := newRuntimeIntegrationPostgres(t)
	runtime := newComposedRuntimeBeforeMigration(t, ctx, pool)
	initializeRuntimeIntegrationSchema(t, ctx, pool)
	server := httptest.NewServer(runtime.Handler)
	t.Cleanup(server.Close)

	sendToken := uuid.New()
	initialAttachment := uuid.New()
	additionalAttachment := uuid.New()
	replyTo := uuid.New()
	beforeSend := time.Now().UTC().UnixMilli()
	sendBody := fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO + @TE","text":"integration hello 世界","attachments":[%q],"replyTo":%q,"extendedFields":{"priority":"high"}}`,
		sendToken, initialAttachment, replyTo)
	response := doRuntimeRequest(t, server, http.MethodPost, "/messages/send", sendBody, "request-header")
	sent := requireRuntimeCommand(t, response, http.StatusOK)
	if sent.MessageID == uuid.Nil || sent.Reasons == nil || response.Header.Get(httpapi.CorrelationHeader) != sendToken.String() {
		t.Fatalf("Send response/header = %#v / %q", sent, response.Header.Get(httpapi.CorrelationHeader))
	}
	assertExactRuntimeResultProperties(t, response.Body)
	messageID := sent.MessageID

	var eventID, eventToken uuid.UUID
	var sendVersion int64
	var commandName, subjectName string
	if err := pool.QueryRow(ctx, `SELECT "Id", "Version", "CorrelationToken", "CommandName", "SubjectName"
		FROM "Commands"."DomainEvents" WHERE "CorrelationToken" = $1`, sendToken).
		Scan(&eventID, &sendVersion, &eventToken, &commandName, &subjectName); err != nil {
		t.Fatalf("read first durable event: %v", err)
	}
	if eventID == uuid.Nil || eventID != messageID || eventToken != sendToken || commandName != messages.CommandSendMessage || subjectName != "@BE" {
		t.Fatalf("first durable event = ID %s token %s command %s subject %s", eventID, eventToken, commandName, subjectName)
	}
	if sendVersion < beforeSend || sendVersion > time.Now().UTC().UnixMilli() {
		t.Fatalf("Send version %d outside UTC current-millisecond range beginning %d", sendVersion, beforeSend)
	}
	var projectedText string
	if err := pool.QueryRow(ctx, `SELECT text FROM "ReadModel"."messages" WHERE id = $1`, messageID).Scan(&projectedText); err != nil {
		t.Fatalf("read incremental Send projection: %v", err)
	}
	if projectedText != "integration hello 世界" {
		t.Fatalf("projected text = %q", projectedText)
	}
	replayed, err := runtime.Models.GetByID(ctx, messageID)
	if err != nil || len(replayed) != 1 || replayed[0].ID() != messageID || replayed[0].Version() != sendVersion {
		t.Fatalf("replayed Send = %#v, %v", replayed, err)
	}

	// A second and third real command exercise the same executor, durable rows,
	// replay, and incremental projection path with monotonic versions.
	addToken := uuid.New()
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/"+messageID.String()+"/attachments",
		fmt.Sprintf(`{"correlationToken":%q,"attachmentId":%q,"role":"@AR"}`, addToken, additionalAttachment), "")
	added := requireRuntimeCommand(t, response, http.StatusOK)
	if added.MessageID != messageID || added.Reasons == nil {
		t.Fatalf("AddAttachment response = %#v", added)
	}
	readToken := uuid.New()
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/"+messageID.String()+"/read",
		fmt.Sprintf(`{"correlationToken":%q,"addressee":"@DO"}`, readToken), "")
	read := requireRuntimeCommand(t, response, http.StatusOK)
	if read.MessageID != messageID || read.Reasons == nil {
		t.Fatalf("Read response = %#v", read)
	}
	entries, err := runtime.EventStore.GetByID(ctx, messageID)
	if err != nil || len(entries) != 3 {
		t.Fatalf("durable event stream = %#v, %v; want three rows", entries, err)
	}
	if entries[0].Version != sendVersion || entries[1].Version <= entries[0].Version || entries[2].Version <= entries[1].Version ||
		entries[1].CommandName != messages.CommandAddAttachment || entries[1].SubjectName != "@AR" ||
		entries[2].CommandName != messages.CommandReadMessage || entries[2].SubjectName != "@DO" {
		t.Fatalf("event versions/metadata = %#v", entries)
	}
	readVersion := entries[2].Version
	var projectionVersion int64
	var attachmentsJSON, fieldsJSON, receiptsJSON []byte
	if err := pool.QueryRow(ctx, `SELECT version, attachments, extended_fields, read_receipts
		FROM "ReadModel"."messages" WHERE id = $1`, messageID).
		Scan(&projectionVersion, &attachmentsJSON, &fieldsJSON, &receiptsJSON); err != nil {
		t.Fatalf("read full lifecycle projection: %v", err)
	}
	var attachments []uuid.UUID
	var fields map[string]string
	var receipts []messages.ReadReceipt
	mustRuntimeUnmarshal(t, attachmentsJSON, &attachments)
	mustRuntimeUnmarshal(t, fieldsJSON, &fields)
	mustRuntimeUnmarshal(t, receiptsJSON, &receipts)
	if projectionVersion != readVersion || !reflect.DeepEqual(attachments, []uuid.UUID{initialAttachment, additionalAttachment}) ||
		!reflect.DeepEqual(fields, map[string]string{"priority": "high"}) || len(receipts) != 1 ||
		receipts[0].Role != "@DO" || receipts[0].Product != "Chat" || receipts[0].Moment != readVersion {
		t.Fatalf("full lifecycle projection = version %d attachments %v fields %v receipts %#v", projectionVersion, attachments, fields, receipts)
	}
	replayed, err = runtime.Models.GetByID(ctx, messageID)
	if err != nil || len(replayed) != 1 || replayed[0].Version() != readVersion || len(replayed[0].Attachments().Items) != 2 {
		t.Fatalf("replayed full lifecycle = %#v, %v", replayed, err)
	}

	// Same-token retries return the original ID and never append/project another
	// transition, even when their payload or target attachment differs.
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/send",
		fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"changed retry payload"}`, sendToken), "")
	retried := requireRuntimeCommand(t, response, http.StatusOK)
	if retried.MessageID != messageID || runtimeEventCount(t, ctx, pool) != 3 {
		t.Fatalf("same-token Send retry = %#v, event count %d", retried, runtimeEventCount(t, ctx, pool))
	}
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/"+messageID.String()+"/attachments",
		fmt.Sprintf(`{"correlationToken":%q,"attachmentId":%q,"role":"@AR"}`, addToken, uuid.New()), "")
	retried = requireRuntimeCommand(t, response, http.StatusOK)
	if retried.MessageID != messageID || runtimeEventCount(t, ctx, pool) != 3 {
		t.Fatalf("same-token Add retry = %#v, event count %d", retried, runtimeEventCount(t, ctx, pool))
	}

	// Domain rejection and missing aggregates are not infrastructure failures and
	// produce no event. The internal not-found marker never enters JSON.
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/"+messageID.String()+"/read",
		fmt.Sprintf(`{"correlationToken":%q,"addressee":"ALL"}`, uuid.New()), "")
	rejected := requireRuntimeCommand(t, response, http.StatusBadRequest)
	if rejected.Success || len(rejected.Reasons) == 0 || runtimeEventCount(t, ctx, pool) != 3 {
		t.Fatalf("negative Read = %#v, event count %d", rejected, runtimeEventCount(t, ctx, pool))
	}
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/send",
		fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"   "}`, uuid.New()), "")
	requireRuntimeCommand(t, response, http.StatusBadRequest)
	if runtimeEventCount(t, ctx, pool) != 3 {
		t.Fatal("negative Send appended an event")
	}
	missingID := uuid.New()
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/"+missingID.String()+"/attachments",
		fmt.Sprintf(`{"correlationToken":%q,"attachmentId":%q,"role":"@BE"}`, uuid.New(), uuid.New()), "")
	missing := requireRuntimeCommand(t, response, http.StatusNotFound)
	if missing.Success || len(missing.Reasons) == 0 {
		t.Fatalf("missing Add result = %#v", missing)
	}
	assertExactRuntimeResultProperties(t, response.Body)
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/"+missingID.String()+"/read",
		fmt.Sprintf(`{"correlationToken":%q,"addressee":"@DO"}`, uuid.New()), "")
	requireRuntimeCommand(t, response, http.StatusNotFound)
	if runtimeEventCount(t, ctx, pool) != 3 {
		t.Fatal("missing-ID command appended an event")
	}

	// All five queries use only the current query services and projection.
	response = doRuntimeRequest(t, server, http.MethodGet, "/messages/search?text=integration&to=%40do&from=%40BE&product=Chat&limit=10&timestamp="+fmt.Sprint(sendVersion), "", "")
	var found []queries.MessageView
	requireRuntimeJSON(t, response, http.StatusOK, &found)
	if len(found) != 1 || found[0].ID != messageID || found[0].Attachments == nil || len(found[0].Attachments) != 2 ||
		found[0].ExtendedFields == nil || found[0].ReadReceipts == nil || len(found[0].ReadReceipts) != 1 || found[0].To == nil {
		t.Fatalf("Search DTO = %#v", found)
	}
	response = doRuntimeRequest(t, server, http.MethodGet, "/messages/search?text=no-such-message", "", "")
	requireRuntimeJSON(t, response, http.StatusOK, &found)
	if found == nil || len(found) != 0 {
		t.Fatalf("empty Search DTO = %#v, want []", found)
	}
	response = doRuntimeRequest(t, server, http.MethodGet, "/messages/recent?since=0&limit=10&product=Chat", "", "")
	var recent queries.SummaryView
	requireRuntimeJSON(t, response, http.StatusOK, &recent)
	if recent.Messages == nil || len(recent.Messages) != 1 || recent.Messages[0].MessageID != messageID || recent.Messages[0].To == nil || len(recent.Messages[0].To) != 2 {
		t.Fatalf("Recent DTO = %#v", recent)
	}
	response = doRuntimeRequest(t, server, http.MethodGet, "/messages/last-timestamp", "", "")
	var lastTimestamp int64
	requireRuntimeJSON(t, response, http.StatusOK, &lastTimestamp)
	if lastTimestamp != sendVersion {
		t.Fatalf("LastTimestamp = %d, want original message timestamp %d", lastTimestamp, sendVersion)
	}
	response = doRuntimeRequest(t, server, http.MethodGet, "/messages/read-cursor?role=%40DO&product=Chat", "", "")
	var cursor queries.ReadCursorView
	requireRuntimeJSON(t, response, http.StatusOK, &cursor)
	if cursor.LastReadAt == nil || *cursor.LastReadAt != readVersion {
		t.Fatalf("ReadCursor = %#v, want %d", cursor, readVersion)
	}
	response = doRuntimeRequest(t, server, http.MethodGet, "/messages/inbox?role=%40TE&product=Chat", "", "")
	var inbox queries.InboxView
	requireRuntimeJSON(t, response, http.StatusOK, &inbox)
	if inbox.Messages == nil || len(inbox.Messages) != 1 || inbox.Messages[0].MessageID != messageID {
		t.Fatalf("Inbox(@TE) = %#v", inbox)
	}
	response = doRuntimeRequest(t, server, http.MethodGet, "/messages/inbox?role=%40DO&product=Chat", "", "")
	requireRuntimeJSON(t, response, http.StatusOK, &inbox)
	if inbox.Messages == nil || len(inbox.Messages) != 0 || inbox.Since == nil || *inbox.Since != readVersion {
		t.Fatalf("empty Inbox(@DO) = %#v, want [] after read cursor", inbox)
	}
	response = doRuntimeRequest(t, server, http.MethodGet, "/hc", "", "")
	var health map[string]string
	requireRuntimeJSON(t, response, http.StatusOK, &health)
	if health["status"] != "ok" {
		t.Fatalf("health = %#v", health)
	}

	// Rebuild uses the same Apply path. JSONB rows and operational cursors must be
	// identical after clean replay; the existing persistence integration test also
	// exercises retry and stale/duplicate suppression in greater detail.
	beforeRebuild := readRuntimeProjectionFingerprint(t, ctx, pool)
	if err := runtime.RebuildService.RebuildAsync(ctx); err != nil {
		t.Fatalf("RebuildAsync() error = %v", err)
	}
	afterRebuild := readRuntimeProjectionFingerprint(t, ctx, pool)
	if !bytes.Equal(beforeRebuild, afterRebuild) {
		t.Fatalf("incremental projection differs from rebuild\nbefore: %s\nafter:  %s", beforeRebuild, afterRebuild)
	}
	if runtimeEventCount(t, ctx, pool) != 3 {
		t.Fatal("rebuild changed Event Store contents")
	}
}

func TestIntegrationPostCompletionRecheckAnd5xxCorrelationHeader(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool := newRuntimeIntegrationPostgres(t)
	runtime := newComposedRuntimeBeforeMigration(t, ctx, pool)
	initializeRuntimeIntegrationSchema(t, ctx, pool)
	server := httptest.NewServer(runtime.Handler)
	t.Cleanup(server.Close)

	// SaveEventExpected commits before the separate projection transaction. The
	// trigger forces only projection to fail; command recovery must find the event.
	mustRuntimeExec(t, ctx, pool, `
CREATE FUNCTION "ReadModel"."reject_message_projection_for_http_test"() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'forced post-append projection failure'; END;
$$;
CREATE TRIGGER "reject_message_projection_for_http_test" BEFORE INSERT ON "ReadModel"."messages"
FOR EACH ROW EXECUTE FUNCTION "ReadModel"."reject_message_projection_for_http_test"();`)
	committedToken := uuid.New()
	response := doRuntimeRequest(t, server, http.MethodPost, "/messages/send",
		fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"committed before projection failure"}`, committedToken), "")
	committed := requireRuntimeCommand(t, response, http.StatusOK)
	if committed.MessageID == uuid.Nil || response.Header.Get(httpapi.CorrelationHeader) != committedToken.String() || runtimeEventCount(t, ctx, pool) != 1 {
		t.Fatalf("post-completion recovery = %#v header %q event count %d", committed, response.Header.Get(httpapi.CorrelationHeader), runtimeEventCount(t, ctx, pool))
	}
	mustRuntimeExec(t, ctx, pool, `
DROP TRIGGER "reject_message_projection_for_http_test" ON "ReadModel"."messages";
DROP FUNCTION "ReadModel"."reject_message_projection_for_http_test"();`)
	entries, err := runtime.EventStore.GetByID(ctx, committed.MessageID)
	if err != nil || len(entries) != 1 || entries[0].ID != committed.MessageID || entries[0].CorrelationToken != committedToken {
		t.Fatalf("committed event = %#v, %v", entries, err)
	}
	if err := runtime.Projector.Apply(ctx, entries[0]); err != nil {
		t.Fatalf("retry committed projection Apply() error = %v", err)
	}
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/send",
		fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"retry after recovery"}`, committedToken), "")
	retried := requireRuntimeCommand(t, response, http.StatusOK)
	if retried.MessageID != committed.MessageID || runtimeEventCount(t, ctx, pool) != 1 {
		t.Fatalf("retry recovered Send = %#v, event count %d", retried, runtimeEventCount(t, ctx, pool))
	}

	// An append failure with no correlated event remains a real 500. The command
	// token overrides a conflicting request header and is retained in the response.
	mustRuntimeExec(t, ctx, pool, `
CREATE FUNCTION "Commands"."reject_message_append_for_http_test"() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'forced durable append failure'; END;
$$;
CREATE TRIGGER "reject_message_append_for_http_test" BEFORE INSERT ON "Commands"."DomainEvents"
FOR EACH ROW EXECUTE FUNCTION "Commands"."reject_message_append_for_http_test"();`)
	failedToken := uuid.New()
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/send",
		fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"must not commit"}`, failedToken), "request-header")
	if response.Status != http.StatusInternalServerError {
		t.Fatalf("append failure status = %d, want 500; body=%s", response.Status, response.Body)
	}
	if response.Header.Get(httpapi.CorrelationHeader) != failedToken.String() {
		t.Fatalf("append failure X-Correlation-Id = %q, want %s", response.Header.Get(httpapi.CorrelationHeader), failedToken)
	}
	var errorPayload struct {
		Reasons []string `json:"reasons"`
	}
	requireRuntimeJSON(t, response, http.StatusInternalServerError, &errorPayload)
	if len(errorPayload.Reasons) == 0 || runtimeEventCount(t, ctx, pool) != 1 {
		t.Fatalf("append failure payload/event count = %#v/%d", errorPayload, runtimeEventCount(t, ctx, pool))
	}
	mustRuntimeExec(t, ctx, pool, `
DROP TRIGGER "reject_message_append_for_http_test" ON "Commands"."DomainEvents";
DROP FUNCTION "Commands"."reject_message_append_for_http_test"();`)

	// Normal domain validation still maps to 400, not the infrastructure 500 path.
	domainToken := uuid.New()
	response = doRuntimeRequest(t, server, http.MethodPost, "/messages/send",
		fmt.Sprintf(`{"correlationToken":%q,"product":"Chat","role":"@BE","to":"@DO","text":"  "}`, domainToken), "")
	requireRuntimeCommand(t, response, http.StatusBadRequest)
	if response.Header.Get(httpapi.CorrelationHeader) != domainToken.String() || runtimeEventCount(t, ctx, pool) != 1 {
		t.Fatalf("domain rejection header/event count = %q/%d", response.Header.Get(httpapi.CorrelationHeader), runtimeEventCount(t, ctx, pool))
	}
}

func doRuntimeRequest(t *testing.T, server *httptest.Server, method, path, body, requestCorrelation string) runtimeHTTPResponse {
	t.Helper()
	request, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if requestCorrelation != "" {
		request.Header.Set(httpapi.CorrelationHeader, requestCorrelation)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("%s %s error = %v", method, path, err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s %s response: %v", method, path, err)
	}
	return runtimeHTTPResponse{Status: response.StatusCode, Header: response.Header.Clone(), Body: payload}
}

func requireRuntimeCommand(t *testing.T, response runtimeHTTPResponse, status int) commands.Result {
	t.Helper()
	var result commands.Result
	requireRuntimeJSON(t, response, status, &result)
	if result.Reasons == nil {
		t.Fatalf("command reasons are null: %s", response.Body)
	}
	return result
}

func requireRuntimeJSON(t *testing.T, response runtimeHTTPResponse, status int, target any) {
	t.Helper()
	if response.Status != status {
		t.Fatalf("HTTP status = %d, want %d; body = %s", response.Status, status, response.Body)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("Content-Type = %q; body = %s", contentType, response.Body)
	}
	if err := json.Unmarshal(response.Body, target); err != nil {
		t.Fatalf("invalid JSON response: %v; body = %s", err, response.Body)
	}
}

func assertExactRuntimeResultProperties(t *testing.T, body []byte) {
	t.Helper()
	var payload map[string]json.RawMessage
	mustRuntimeUnmarshal(t, body, &payload)
	if len(payload) != 3 || payload["success"] == nil || payload["messageId"] == nil || payload["reasons"] == nil {
		t.Fatalf("command JSON properties = %v; body = %s", payload, body)
	}
}

func runtimeEventCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Commands"."DomainEvents"`).Scan(&count); err != nil {
		t.Fatalf("count durable events: %v", err)
	}
	return count
}

func readRuntimeProjectionFingerprint(t *testing.T, ctx context.Context, pool *pgxpool.Pool) []byte {
	t.Helper()
	statements := []string{
		`SELECT COALESCE(jsonb_agg(to_jsonb(m) ORDER BY m.id), '[]'::jsonb) FROM "ReadModel"."messages" AS m`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(i) ORDER BY i.product, i.role, i.message_id), '[]'::jsonb) FROM "ReadModel"."inbox" AS i`,
		`SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY r.product, r.role), '[]'::jsonb) FROM "ReadModel"."last_read" AS r`,
	}
	var fingerprint []byte
	for _, statement := range statements {
		var part []byte
		if err := pool.QueryRow(ctx, statement).Scan(&part); err != nil {
			t.Fatalf("read projection fingerprint: %v", err)
		}
		fingerprint = append(fingerprint, part...)
		fingerprint = append(fingerprint, '\n')
	}
	return fingerprint
}

func mustRuntimeExec(t *testing.T, ctx context.Context, pool *pgxpool.Pool, query string) {
	t.Helper()
	if _, err := pool.Exec(ctx, query); err != nil {
		t.Fatalf("execute disposable failure fixture: %v", err)
	}
}

func mustRuntimeUnmarshal(t *testing.T, data []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("unmarshal JSON %s: %v", data, err)
	}
}
