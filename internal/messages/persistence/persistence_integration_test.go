//go:build integration

package persistence_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository"
	commandpostgres "github.com/Ekstrem/DigiTFactory.Go.Libraries/commandrepository/postgres"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/eventbus/inmemory"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/messages"
	"github.com/Ekstrem/Chat.Go/internal/messages/persistence"
)

const defaultMessagesIntegrationPostgres = "postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable"

type integrationEnvironment struct {
	pool       *pgxpool.Pool
	repository *commandpostgres.FullEventSourcingRepository
	models     *commandpostgres.AggregateModelRepository[*messages.AnemicModel]
	projector  *persistence.Projector
	appender   *integrationRecordingAppender
	operations *persistence.AggregateOperations
	reader     *commandpostgres.PostgresBatchEventReader
}

type integrationRecordingAppender struct {
	repository *commandpostgres.FullEventSourcingRepository
	expected   map[uuid.UUID][]int64
}

func (a *integrationRecordingAppender) SaveEventExpected(ctx context.Context, entry *commandpostgres.DomainEventEntry, expectedVersion int64) error {
	if err := a.repository.SaveEventExpected(ctx, entry, expectedVersion); err != nil {
		return err
	}
	a.expected[entry.ID] = append(a.expected[entry.ID], expectedVersion)
	return nil
}

func TestIncrementalEqualsCleanRebuild(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	env := newIntegrationEnvironment(t, ctx)
	idA := uuid.New()
	idB := uuid.New()
	initialAttachment := uuid.New()
	additionalAttachment := uuid.New()
	replyTo := uuid.New()

	sendA, err := env.operations.SendMessage(ctx, idA,
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "author-a", 100),
		persistence.SendMessageInput{
			Product: "Chat", Role: "@BE", To: "@DO + @TE@XDiary", Text: "first 世界 🙂",
			Attachments: []uuid.UUID{initialAttachment}, ReplyTo: &replyTo,
			ExtendedFields: map[string]string{"priority": "high"},
		},
	)
	requirePersistenceStatus(t, sendA, result.Success)
	if err != nil {
		t.Fatalf("SendMessage(A) error = %v", err)
	}
	addA, err := env.operations.AddAttachment(ctx, idA,
		events.NewCommandToAggregate(uuid.New(), messages.CommandAddAttachment, "editor-a", 200), additionalAttachment)
	requirePersistenceStatus(t, addA, result.Success)
	if err != nil {
		t.Fatalf("AddAttachment(A) error = %v", err)
	}
	readA, err := env.operations.ReadMessage(ctx, idA,
		events.NewCommandToAggregate(uuid.New(), messages.CommandReadMessage, "reader-a", 300), "@DO")
	requirePersistenceStatus(t, readA, result.Success)
	if err != nil {
		t.Fatalf("ReadMessage(A) error = %v", err)
	}
	sendB, err := env.operations.SendMessage(ctx, idB,
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "author-b", 150),
		persistence.SendMessageInput{Product: "XDiary", Role: "@AR", To: "@BE@Chat + @TE", Text: "second message"},
	)
	requirePersistenceStatus(t, sendB, result.Success)
	if err != nil {
		t.Fatalf("SendMessage(B) error = %v", err)
	}

	if got, want := env.appender.expected[idA], []int64{0, 100, 200}; !reflect.DeepEqual(got, want) {
		t.Fatalf("A SaveEventExpected acted-on versions = %v, want %v", got, want)
	}
	if got, want := env.appender.expected[idB], []int64{0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("B SaveEventExpected acted-on versions = %v, want %v", got, want)
	}
	assertIntegrationEventVersions(t, ctx, env.repository, idA, 100, 200, 300)
	assertIntegrationEventVersions(t, ctx, env.repository, idB, 150)

	replayedA, err := env.models.GetByID(ctx, idA)
	if err != nil || len(replayedA) != 1 {
		t.Fatalf("replay A = %#v, %v; want one model", replayedA, err)
	}
	modelA := replayedA[0]
	if modelA.Version() != 300 || modelA.Text().Value != "first 世界 🙂" ||
		!reflect.DeepEqual(modelA.Attachments().Items, []uuid.UUID{initialAttachment, additionalAttachment}) ||
		!reflect.DeepEqual(modelA.ReadReceipts().Items, []messages.ReadReceipt{{Product: "Chat", Role: "@DO", Moment: 300}}) {
		t.Fatalf("replayed A content = %#v", modelA.GetValueObjects())
	}
	if modelA.CommandName() != messages.CommandReadMessage || modelA.SubjectName() != "reader-a" {
		t.Fatalf("replayed A metadata = %q/%q", modelA.CommandName(), modelA.SubjectName())
	}
	replayedB, err := env.models.GetByID(ctx, idB)
	if err != nil || len(replayedB) != 1 || replayedB[0].Version() != 150 || replayedB[0].Root().Product != "XDiary" {
		t.Fatalf("replay B = %#v, %v", replayedB, err)
	}

	beforeNegative := readIntegrationProjection(t, ctx, env.pool)
	assertLifecycleProjection(t, beforeNegative, idA, idB, initialAttachment, additionalAttachment, replyTo)
	rejected, err := env.operations.ReadMessage(ctx, idA,
		events.NewCommandToAggregate(uuid.New(), messages.CommandReadMessage, "reader-a", 400), "ALL")
	if err != nil || rejected == nil || rejected.Result() != result.Exception {
		t.Fatalf("ReadMessage(ALL) = %#v, %v; want domain Exception", rejected, err)
	}
	if got := integrationEventCount(t, ctx, env.pool); got != 4 {
		t.Fatalf("event count after Exception = %d, want 4", got)
	}
	requireIntegrationProjectionEqual(t, beforeNegative, readIntegrationProjection(t, ctx, env.pool))

	// These values deliberately cannot be reconstructed from the four events.
	// Rebuild must preserve both the advanced cursor and a cursor with no receipt.
	setIntegrationCursor(t, ctx, env.pool, "Chat", "@DO", 9_000)
	setIntegrationCursor(t, ctx, env.pool, "XDiary", "@TE", 4_242)
	incremental := readIntegrationProjection(t, ctx, env.pool)
	assertIntegrationCursor(t, incremental, "Chat", "@DO", 9_000)
	assertIntegrationCursor(t, incremental, "XDiary", "@TE", 4_242)

	entriesA, err := env.repository.GetByID(ctx, idA)
	if err != nil {
		t.Fatalf("GetByID(A) error = %v", err)
	}
	entriesB, err := env.repository.GetByID(ctx, idB)
	if err != nil {
		t.Fatalf("GetByID(B) error = %v", err)
	}
	for _, entry := range []commandpostgres.DomainEventEntry{entriesA[2], entriesA[2], entriesA[1], entriesA[0], entriesB[0]} {
		if err := env.projector.Apply(ctx, entry); err != nil {
			t.Fatalf("duplicate/stale Apply(%s/%d) error = %v", entry.ID, entry.Version, err)
		}
	}
	requireIntegrationProjectionEqual(t, incremental, readIntegrationProjection(t, ctx, env.pool))

	// A failed rebuild can leave a partial projection, but never reports success
	// and never clears operational cursors. Retry starts with Reset and succeeds.
	flaky := &failOnceIntegrationProjector{delegate: env.projector, id: idA, version: 200, err: errors.New("forced rebuild apply failure")}
	rebuild, err := commandpostgres.NewRebuildService(env.reader, flaky, commandpostgres.RebuildConfig{BatchSize: 1, BoundedContext: "Chat"})
	if err != nil {
		t.Fatalf("NewRebuildService(flaky) error = %v", err)
	}
	if err := rebuild.RebuildAsync(ctx); err == nil || !strings.Contains(err.Error(), "forced rebuild apply failure") {
		t.Fatalf("failed RebuildAsync() error = %v, want forced apply failure", err)
	}
	afterFailedRebuild := readIntegrationProjection(t, ctx, env.pool)
	if !reflect.DeepEqual(afterFailedRebuild.LastRead, incremental.LastRead) {
		t.Fatalf("failed rebuild changed operational cursors\n got: %#v\nwant: %#v", afterFailedRebuild.LastRead, incremental.LastRead)
	}
	if err := rebuild.RebuildAsync(ctx); err != nil {
		t.Fatalf("retry RebuildAsync() error = %v", err)
	}
	firstCleanRebuild := readIntegrationProjection(t, ctx, env.pool)
	requireIntegrationProjectionEqual(t, incremental, firstCleanRebuild)

	secondRebuild, err := commandpostgres.NewRebuildService(env.reader, env.projector, commandpostgres.RebuildConfig{BatchSize: 2, BoundedContext: "Chat"})
	if err != nil {
		t.Fatalf("NewRebuildService(second) error = %v", err)
	}
	if err := secondRebuild.RebuildAsync(ctx); err != nil {
		t.Fatalf("second clean RebuildAsync() error = %v", err)
	}
	secondCleanRebuild := readIntegrationProjection(t, ctx, env.pool)
	requireIntegrationProjectionEqual(t, incremental, secondCleanRebuild)
	requireIntegrationProjectionEqual(t, firstCleanRebuild, secondCleanRebuild)
	assertIntegrationCursor(t, secondCleanRebuild, "Chat", "@DO", 9_000)
	assertIntegrationCursor(t, secondCleanRebuild, "XDiary", "@TE", 4_242)
}

func TestIntegrationDurableFailureAndProjectionRollbackPreserveCorrectOutcomes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	env := newIntegrationEnvironment(t, ctx)
	id := uuid.New()
	attachment := uuid.New()
	send, err := env.operations.SendMessage(ctx, id,
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "author", 100),
		persistence.SendMessageInput{Product: "Chat", Role: "@BE", To: "@DO", Text: "durable lifecycle"},
	)
	requirePersistenceStatus(t, send, result.Success)
	if err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}
	beforeDurableFailure := readIntegrationProjection(t, ctx, env.pool)

	mustIntegrationExec(t, ctx, env.pool, `
CREATE FUNCTION "Commands"."reject_message_event_for_test"() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'forced durable failure'; END;
$$;
CREATE TRIGGER "reject_message_event_for_test" BEFORE INSERT ON "Commands"."DomainEvents"
FOR EACH ROW EXECUTE FUNCTION "Commands"."reject_message_event_for_test"();`)
	addCommand := events.NewCommandToAggregate(uuid.New(), messages.CommandAddAttachment, "editor", 200)
	failedAdd, err := env.operations.AddAttachment(ctx, id, addCommand, attachment)
	if err == nil || !strings.Contains(err.Error(), "forced durable failure") || failedAdd != nil {
		t.Fatalf("forced durable failure result = %#v, %v; want nil result and durable error", failedAdd, err)
	}
	assertIntegrationEventVersions(t, ctx, env.repository, id, 100)
	requireIntegrationProjectionEqual(t, beforeDurableFailure, readIntegrationProjection(t, ctx, env.pool))
	mustIntegrationExec(t, ctx, env.pool, `
DROP TRIGGER "reject_message_event_for_test" ON "Commands"."DomainEvents";
DROP FUNCTION "Commands"."reject_message_event_for_test"();`)

	// Retrying after the rolled-back durable failure succeeds from the same base.
	added, err := env.operations.AddAttachment(ctx, id, addCommand, attachment)
	requirePersistenceStatus(t, added, result.Success)
	if err != nil {
		t.Fatalf("AddAttachment(retry) error = %v", err)
	}
	beforeProjectionFailure := readIntegrationProjection(t, ctx, env.pool)

	// SaveEventExpected commits first. The last_read trigger then forces the
	// separate projection transaction to fail after messages/inbox writes.
	mustIntegrationExec(t, ctx, env.pool, `
CREATE FUNCTION "ReadModel"."reject_last_read_for_test"() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'forced projection failure'; END;
$$;
CREATE TRIGGER "reject_last_read_for_test" BEFORE INSERT OR UPDATE ON "ReadModel"."last_read"
FOR EACH ROW EXECUTE FUNCTION "ReadModel"."reject_last_read_for_test"();`)
	failedRead, err := env.operations.ReadMessage(ctx, id,
		events.NewCommandToAggregate(uuid.New(), messages.CommandReadMessage, "reader", 300), "@DO")
	if err == nil || !strings.Contains(err.Error(), "forced projection failure") || failedRead != nil {
		t.Fatalf("forced projection failure result = %#v, %v; want nil result and projection error", failedRead, err)
	}
	// The durable event remains committed, while every projection write rolls back.
	assertIntegrationEventVersions(t, ctx, env.repository, id, 100, 200, 300)
	requireIntegrationProjectionEqual(t, beforeProjectionFailure, readIntegrationProjection(t, ctx, env.pool))
	mustIntegrationExec(t, ctx, env.pool, `
DROP TRIGGER "reject_last_read_for_test" ON "ReadModel"."last_read";
DROP FUNCTION "ReadModel"."reject_last_read_for_test"();`)

	committedRead, err := env.repository.GetByIDAndVersion(ctx, id, 300)
	if err != nil {
		t.Fatalf("GetByIDAndVersion(committed read) error = %v", err)
	}
	if err := env.projector.Apply(ctx, *committedRead); err != nil {
		t.Fatalf("retry committed projection Apply() error = %v", err)
	}
	afterRetry := readIntegrationProjection(t, ctx, env.pool)
	if len(afterRetry.Messages) != 1 || afterRetry.Messages[0].Version != 300 || len(afterRetry.Inbox) != 1 ||
		afterRetry.Inbox[0].ReadAt == nil || *afterRetry.Inbox[0].ReadAt != 300 {
		t.Fatalf("projection after retry = %#v", afterRetry)
	}
	assertIntegrationCursor(t, afterRetry, "Chat", "@DO", 300)
}

func newIntegrationEnvironment(t *testing.T, ctx context.Context) *integrationEnvironment {
	t.Helper()
	pool := newDisposableMessagesPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eventOptions := commandpostgres.DefaultOptions()
	eventOptions.Strategy = commandrepository.FullEventSourcing
	eventOptions.NamingMode = commandpostgres.DotNetV1
	eventOptions.SchemaName = "Commands"
	if err := commandpostgres.InitializeSchema(ctx, pool, eventOptions, logger); err != nil {
		t.Fatalf("InitializeSchema(DotNetV1) error = %v", err)
	}
	projectionOptions := persistence.ProjectionOptions{SchemaName: "ReadModel"}
	if err := persistence.InitializeProjectionSchema(ctx, pool, projectionOptions); err != nil {
		t.Fatalf("InitializeProjectionSchema() error = %v", err)
	}
	serializer := newPersistenceSerializer(t)
	repository := commandpostgres.NewFullEventSourcingRepository(pool, eventOptions, logger)
	rehydrator, err := messages.NewRehydrator(serializer)
	if err != nil {
		t.Fatalf("NewRehydrator() error = %v", err)
	}
	models := commandpostgres.NewAggregateModelRepository(repository, rehydrator)
	projector, err := persistence.NewProjector(pool, projectionOptions, serializer)
	if err != nil {
		t.Fatalf("NewProjector() error = %v", err)
	}
	appender := &integrationRecordingAppender{repository: repository, expected: make(map[uuid.UUID][]int64)}
	durable, err := persistence.NewDurableEventBus(appender, serializer, projector)
	if err != nil {
		t.Fatalf("NewDurableEventBus() error = %v", err)
	}
	bus := inmemory.New(logger)
	bus.SubscribeDurable("Chat", durable)
	operations, err := persistence.NewAggregateOperations(models, bus.Publish)
	if err != nil {
		t.Fatalf("NewAggregateOperations() error = %v", err)
	}
	reader, err := commandpostgres.NewPostgresBatchEventReader(repository)
	if err != nil {
		t.Fatalf("NewPostgresBatchEventReader() error = %v", err)
	}
	return &integrationEnvironment{
		pool: pool, repository: repository, models: models, projector: projector,
		appender: appender, operations: operations, reader: reader,
	}
}

func newDisposableMessagesPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("DTF_TEST_POSTGRES")
	if dsn == "" {
		dsn = defaultMessagesIntegrationPostgres
	}
	adminConfig, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse DTF_TEST_POSTGRES: %v", err)
	}
	if strings.EqualFold(adminConfig.Database, "Chat") {
		t.Fatal("refusing to use the existing Chat database as an integration admin connection")
	}
	admin, err := pgx.ConnectConfig(context.Background(), adminConfig)
	if err != nil {
		t.Fatalf("real PostgreSQL is required for integration tests (no skip): %v", err)
	}
	databaseName := "chat_go_messages_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quotedDatabase := pgx.Identifier{databaseName}.Sanitize()
	createCtx, createCancel := context.WithTimeout(context.Background(), 20*time.Second)
	_, err = admin.Exec(createCtx, "CREATE DATABASE "+quotedDatabase)
	createCancel()
	if err != nil {
		_ = admin.Close(context.Background())
		t.Fatalf("create unique disposable database %s: %v", databaseName, err)
	}
	var exists bool
	if err := admin.QueryRow(context.Background(), "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", databaseName).Scan(&exists); err != nil || !exists {
		_ = admin.Close(context.Background())
		t.Fatalf("verify created disposable database %s: exists=%v error=%v", databaseName, exists, err)
	}

	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if pool != nil {
			pool.Close()
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, "DROP DATABASE "+quotedDatabase+" WITH (FORCE)"); err != nil {
			t.Errorf("force-drop disposable database %s: %v", databaseName, err)
			_ = admin.Close(cleanupCtx)
			return
		}
		var remains bool
		if err := admin.QueryRow(cleanupCtx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", databaseName).Scan(&remains); err != nil {
			t.Errorf("verify disposable database cleanup for %s: %v", databaseName, err)
		} else if remains {
			t.Errorf("disposable database %s still exists after DROP DATABASE WITH (FORCE)", databaseName)
		} else {
			t.Logf("dropped and verified disposable database %s", databaseName)
		}
		if err := admin.Close(cleanupCtx); err != nil {
			t.Errorf("close integration admin connection: %v", err)
		}
	})

	poolConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse integration pool DSN: %v", err)
	}
	poolConfig.ConnConfig.Database = databaseName
	poolConfig.MaxConns = 8
	pool, err = pgxpool.NewWithConfig(context.Background(), poolConfig)
	if err != nil {
		t.Fatalf("create integration pool: %v", err)
	}
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = pool.Ping(pingCtx)
	pingCancel()
	if err != nil {
		t.Fatalf("ping disposable database %s (no skip): %v", databaseName, err)
	}
	t.Logf("using unique disposable database %s", databaseName)
	return pool
}

type integrationProjectionSnapshot struct {
	Messages []integrationMessageRow
	Inbox    []integrationInboxRow
	LastRead []integrationLastReadRow
}

type integrationMessageRow struct {
	ID               uuid.UUID
	Version          int64
	Product          string
	Role             string
	Timestamp        int64
	To               []messages.AddresseeItem
	Text             string
	Attachments      []uuid.UUID
	ReplyTo          *uuid.UUID
	ExtendedFields   map[string]string
	ReadReceipts     []messages.ReadReceipt
	Snapshot         any
	CommandName      string
	SubjectName      string
	CorrelationToken uuid.UUID
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type integrationInboxRow struct {
	Product       string
	SourceProduct string
	Role          string
	MessageID     uuid.UUID
	From          string
	Text          string
	Timestamp     int64
	Version       int64
	ReadAt        *int64
}

type integrationLastReadRow struct {
	Product    string
	Role       string
	LastReadAt int64
}

func readIntegrationProjection(t *testing.T, ctx context.Context, pool *pgxpool.Pool) integrationProjectionSnapshot {
	t.Helper()
	snapshot := integrationProjectionSnapshot{
		Messages: make([]integrationMessageRow, 0), Inbox: make([]integrationInboxRow, 0), LastRead: make([]integrationLastReadRow, 0),
	}
	rows, err := pool.Query(ctx, `SELECT id, version, product, role, "timestamp", "to", text,
		attachments, reply_to, extended_fields, read_receipts, snapshot, command_name,
		subject_name, correlation_token, created_at, updated_at
		FROM "ReadModel"."messages" ORDER BY id`)
	if err != nil {
		t.Fatalf("query messages projection: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var row integrationMessageRow
		var toJSON, attachmentsJSON, fieldsJSON, receiptsJSON, snapshotJSON []byte
		if err := rows.Scan(&row.ID, &row.Version, &row.Product, &row.Role, &row.Timestamp, &toJSON,
			&row.Text, &attachmentsJSON, &row.ReplyTo, &fieldsJSON, &receiptsJSON, &snapshotJSON,
			&row.CommandName, &row.SubjectName, &row.CorrelationToken, &row.CreatedAt, &row.UpdatedAt); err != nil {
			t.Fatalf("scan messages projection: %v", err)
		}
		unmarshalIntegrationJSON(t, toJSON, &row.To)
		unmarshalIntegrationJSON(t, attachmentsJSON, &row.Attachments)
		unmarshalIntegrationJSON(t, fieldsJSON, &row.ExtendedFields)
		unmarshalIntegrationJSON(t, receiptsJSON, &row.ReadReceipts)
		decoder := json.NewDecoder(strings.NewReader(string(snapshotJSON)))
		decoder.UseNumber()
		if err := decoder.Decode(&row.Snapshot); err != nil {
			t.Fatalf("decode full snapshot JSONB: %v", err)
		}
		row.CreatedAt = row.CreatedAt.UTC()
		row.UpdatedAt = row.UpdatedAt.UTC()
		snapshot.Messages = append(snapshot.Messages, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate messages projection: %v", err)
	}

	inboxRows, err := pool.Query(ctx, `SELECT product, source_product, role, message_id, "from", text, "timestamp", version, read_at
		FROM "ReadModel"."inbox" ORDER BY product, role, message_id`)
	if err != nil {
		t.Fatalf("query inbox projection: %v", err)
	}
	defer inboxRows.Close()
	for inboxRows.Next() {
		var row integrationInboxRow
		if err := inboxRows.Scan(&row.Product, &row.SourceProduct, &row.Role, &row.MessageID, &row.From, &row.Text, &row.Timestamp, &row.Version, &row.ReadAt); err != nil {
			t.Fatalf("scan inbox projection: %v", err)
		}
		snapshot.Inbox = append(snapshot.Inbox, row)
	}
	if err := inboxRows.Err(); err != nil {
		t.Fatalf("iterate inbox projection: %v", err)
	}

	cursorRows, err := pool.Query(ctx, `SELECT product, role, last_read_at
		FROM "ReadModel"."last_read" ORDER BY product, role`)
	if err != nil {
		t.Fatalf("query last_read projection: %v", err)
	}
	defer cursorRows.Close()
	for cursorRows.Next() {
		var row integrationLastReadRow
		if err := cursorRows.Scan(&row.Product, &row.Role, &row.LastReadAt); err != nil {
			t.Fatalf("scan last_read projection: %v", err)
		}
		snapshot.LastRead = append(snapshot.LastRead, row)
	}
	if err := cursorRows.Err(); err != nil {
		t.Fatalf("iterate last_read projection: %v", err)
	}
	return snapshot
}

func assertLifecycleProjection(t *testing.T, snapshot integrationProjectionSnapshot, idA, idB, initialAttachment, additionalAttachment, replyTo uuid.UUID) {
	t.Helper()
	if len(snapshot.Messages) != 2 || len(snapshot.Inbox) != 4 {
		t.Fatalf("projection row counts messages/inbox = %d/%d, want 2/4: %#v", len(snapshot.Messages), len(snapshot.Inbox), snapshot)
	}
	var a *integrationMessageRow
	for index := range snapshot.Messages {
		if snapshot.Messages[index].ID == idA {
			a = &snapshot.Messages[index]
		}
	}
	if a == nil {
		t.Fatalf("message A %s absent from projection", idA)
	}
	if a.Version != 300 || a.Timestamp != 100 || a.Product != "Chat" || a.Role != "@BE" || a.Text != "first 世界 🙂" ||
		!reflect.DeepEqual(a.Attachments, []uuid.UUID{initialAttachment, additionalAttachment}) ||
		a.ReplyTo == nil || *a.ReplyTo != replyTo ||
		!reflect.DeepEqual(a.ExtendedFields, map[string]string{"priority": "high"}) ||
		!reflect.DeepEqual(a.To, []messages.AddresseeItem{{Product: "Chat", Role: "@DO"}, {Product: "XDiary", Role: "@TE"}}) ||
		!reflect.DeepEqual(a.ReadReceipts, []messages.ReadReceipt{{Product: "Chat", Role: "@DO", Moment: 300}}) || a.Snapshot == nil {
		t.Fatalf("full message A row = %#v", a)
	}
	assertIntegrationInboxRow(t, snapshot, "Chat", "@DO", idA, 100, 300)
	assertIntegrationInboxRow(t, snapshot, "XDiary", "@TE", idA, 100, 0)
	assertIntegrationInboxRow(t, snapshot, "Chat", "@BE", idB, 150, 0)
	assertIntegrationInboxRow(t, snapshot, "XDiary", "@TE", idB, 150, 0)
	assertIntegrationCursor(t, snapshot, "Chat", "@DO", 300)
}

func assertIntegrationInboxRow(t *testing.T, snapshot integrationProjectionSnapshot, product, role string, id uuid.UUID, timestamp int64, readAt int64) {
	t.Helper()
	for _, row := range snapshot.Inbox {
		if row.Product == product && row.Role == role && row.MessageID == id {
			if row.Timestamp != timestamp || (readAt == 0 && row.ReadAt != nil) || (readAt != 0 && (row.ReadAt == nil || *row.ReadAt != readAt)) {
				t.Fatalf("inbox row = %#v, want timestamp=%d readAt=%d", row, timestamp, readAt)
			}
			for _, message := range snapshot.Messages {
				if message.ID == id && (row.SourceProduct != message.Product || row.From != message.Role || row.Text != message.Text || row.Version != timestamp) {
					t.Fatalf("extended inbox row = %#v, want source/from/text from message and send version %d", row, timestamp)
				}
			}
			return
		}
	}
	t.Fatalf("inbox row %s/%s/%s absent: %#v", product, role, id, snapshot.Inbox)
}

func assertIntegrationCursor(t *testing.T, snapshot integrationProjectionSnapshot, product, role string, want int64) {
	t.Helper()
	for _, row := range snapshot.LastRead {
		if row.Product == product && row.Role == role {
			if row.LastReadAt != want {
				t.Fatalf("last_read %s/%s = %d, want %d", product, role, row.LastReadAt, want)
			}
			return
		}
	}
	t.Fatalf("last_read row %s/%s absent: %#v", product, role, snapshot.LastRead)
}

func requireIntegrationProjectionEqual(t *testing.T, want, got integrationProjectionSnapshot) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("projection snapshots differ\n got: %#v\nwant: %#v", got, want)
	}
}

func setIntegrationCursor(t *testing.T, ctx context.Context, pool *pgxpool.Pool, product, role string, value int64) {
	t.Helper()
	_, err := pool.Exec(ctx, `INSERT INTO "ReadModel"."last_read" (product, role, last_read_at) VALUES ($1, $2, $3)
		ON CONFLICT (product, role) DO UPDATE SET last_read_at = EXCLUDED.last_read_at`, product, role, value)
	if err != nil {
		t.Fatalf("set operational cursor %s/%s: %v", product, role, err)
	}
}

func assertIntegrationEventVersions(t *testing.T, ctx context.Context, repository *commandpostgres.FullEventSourcingRepository, id uuid.UUID, want ...int64) {
	t.Helper()
	entries, err := repository.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID(%s) error = %v", id, err)
	}
	got := make([]int64, len(entries))
	for index, entry := range entries {
		got[index] = entry.Version
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("event versions for %s = %v, want %v", id, got, want)
	}
}

func integrationEventCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM "Commands"."DomainEvents"`).Scan(&count); err != nil {
		t.Fatalf("count domain events: %v", err)
	}
	return count
}

func mustIntegrationExec(t *testing.T, ctx context.Context, pool *pgxpool.Pool, query string) {
	t.Helper()
	if _, err := pool.Exec(ctx, query); err != nil {
		t.Fatalf("execute test failure fixture: %v", err)
	}
}

func unmarshalIntegrationJSON(t *testing.T, data []byte, target any) {
	t.Helper()
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("unmarshal projection JSONB %s: %v", data, err)
	}
}

type failOnceIntegrationProjector struct {
	delegate *persistence.Projector
	id       uuid.UUID
	version  int64
	err      error
	failed   bool
}

func (p *failOnceIntegrationProjector) Reset(ctx context.Context) error {
	return p.delegate.Reset(ctx)
}

func (p *failOnceIntegrationProjector) Apply(ctx context.Context, entry commandpostgres.DomainEventEntry) error {
	if !p.failed && entry.ID == p.id && entry.Version == p.version {
		p.failed = true
		return p.err
	}
	return p.delegate.Apply(ctx, entry)
}
