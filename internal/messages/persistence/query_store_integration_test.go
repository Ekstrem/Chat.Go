//go:build integration

package persistence_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/events"
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ekstrem/Chat.Go/internal/messages"
	"github.com/Ekstrem/Chat.Go/internal/messages/persistence"
	"github.com/Ekstrem/Chat.Go/internal/messages/queries"
)

func TestIntegrationQueryInboxProjectionAndIndependentCursors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool := newDisposableMessagesPostgres(t)

	// Start with the previous disposable shape. Initialization must add only the
	// new columns and remain safe to run again; this is not a production migration.
	mustIntegrationExec(t, ctx, pool, `
CREATE SCHEMA "ReadModel";
CREATE TABLE "ReadModel"."inbox" (
    product text NOT NULL,
    role text NOT NULL,
    message_id uuid NOT NULL,
    "timestamp" bigint NOT NULL,
    read_at bigint NULL,
    PRIMARY KEY (product, role, message_id)
);`)
	options := persistence.ProjectionOptions{SchemaName: "ReadModel"}
	if err := persistence.InitializeProjectionSchema(ctx, pool, options); err != nil {
		t.Fatalf("InitializeProjectionSchema(additive) error = %v", err)
	}
	if err := persistence.InitializeProjectionSchema(ctx, pool, options); err != nil {
		t.Fatalf("InitializeProjectionSchema(second run) error = %v", err)
	}
	assertQueryInboxColumns(t, ctx, pool)
	assertQueryNoEventStoreSchema(t, ctx, pool)

	env := newQueryIntegrationEnvironment(t, pool, options)
	idA := uuid.New()
	idB := uuid.New()
	idC := uuid.New()
	idD := uuid.New()
	idE := uuid.New()
	applyQuerySend(t, ctx, env, querySendFixture{id: idA, version: 100, product: "Chat", role: "@BE", to: "@DO", text: "first"})
	applyQuerySend(t, ctx, env, querySendFixture{id: idB, version: 200, product: "Chat", role: "@AR", to: "ALL", text: "broadcast"})
	applyQuerySend(t, ctx, env, querySendFixture{id: idC, version: 300, product: "XDiary", role: "@TE", to: "@DO", text: "other product"})
	applyQuerySend(t, ctx, env, querySendFixture{id: idD, version: 400, product: "Chat", role: "@BE", to: "@DO", text: "later"})
	applyQuerySend(t, ctx, env, querySendFixture{id: idE, version: 500, product: "XDiary", role: "@AR", to: "@DO@Chat", text: "cross source"})

	var sourceProduct, from, text string
	var version int64
	if err := pool.QueryRow(ctx, `SELECT source_product, "from", text, version FROM "ReadModel"."inbox"
		WHERE product = 'Chat' AND role = '@DO' AND message_id = $1`, idE).Scan(&sourceProduct, &from, &text, &version); err != nil {
		t.Fatalf("read extended inbox projection: %v", err)
	}
	if sourceProduct != "XDiary" || from != "@AR" || text != "cross source" || version != 500 {
		t.Fatalf("extended inbox projection = %q/%q/%q/%d", sourceProduct, from, text, version)
	}

	first, err := env.inbox.Query(ctx, queries.InboxQuery{Role: "@DO", Product: "Chat"})
	if err != nil {
		t.Fatalf("Inbox(Chat @DO) error = %v", err)
	}
	if got, want := queryInboxIDs(first.Messages), []uuid.UUID{idA, idB, idD, idE}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Inbox(Chat @DO) IDs = %v, want ascending %v", got, want)
	}
	if first.Since != nil || first.ReadUpTo != 500 || first.StoreVersion != 500 || first.Role != "@DO" || first.Product != "Chat" {
		t.Fatalf("first inbox metadata = %#v", first)
	}
	last := first.Messages[len(first.Messages)-1]
	if last.MessageID != idE || last.Product != "XDiary" || last.From != "@AR" || last.Text != "cross source" || last.Timestamp != 500 {
		t.Fatalf("cross-source inbox DTO = %#v", last)
	}
	assertQueryCursor(t, ctx, pool, "Chat", "@DO", 500)
	assertQueryCursorAbsent(t, ctx, pool, "XDiary", "@DO")

	otherProduct, err := env.inbox.Query(ctx, queries.InboxQuery{Role: "@DO", Product: "XDiary"})
	if err != nil {
		t.Fatalf("Inbox(XDiary @DO) error = %v", err)
	}
	if got, want := queryInboxIDs(otherProduct.Messages), []uuid.UUID{idC}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Inbox(XDiary @DO) IDs = %v, want %v", got, want)
	}
	if otherProduct.ReadUpTo != 300 || otherProduct.StoreVersion != 300 {
		t.Fatalf("XDiary inbox metadata = %#v", otherProduct)
	}
	assertQueryCursor(t, ctx, pool, "Chat", "@DO", 500)
	assertQueryCursor(t, ctx, pool, "XDiary", "@DO", 300)

	broadcast, err := env.inbox.Query(ctx, queries.InboxQuery{Role: "@TE", Product: "Chat"})
	if err != nil {
		t.Fatalf("Inbox(Chat @TE) error = %v", err)
	}
	if got, want := queryInboxIDs(broadcast.Messages), []uuid.UUID{idB}; !reflect.DeepEqual(got, want) {
		t.Fatalf("broadcast inbox IDs = %v, want %v", got, want)
	}
	if broadcast.StoreVersion != 200 {
		t.Fatalf("broadcast StoreVersion = %d, want MAX over recipient/ALL base rows = 200", broadcast.StoreVersion)
	}
	assertQueryCursor(t, ctx, pool, "Chat", "@DO", 500)
	assertQueryCursor(t, ctx, pool, "Chat", "@TE", 200)

	// Any attempted cursor write now fails the test. Empty Inbox and every
	// ReadCursor call must succeed without touching last_read.
	mustIntegrationExec(t, ctx, pool, `
CREATE FUNCTION "ReadModel"."reject_query_cursor_write_for_test"() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'query attempted a forbidden cursor write'; END;
$$;
CREATE TRIGGER "reject_query_cursor_write_for_test" BEFORE INSERT OR UPDATE ON "ReadModel"."last_read"
FOR EACH ROW EXECUTE FUNCTION "ReadModel"."reject_query_cursor_write_for_test"();`)

	empty, err := env.inbox.Query(ctx, queries.InboxQuery{Role: "@DO", Product: "Chat"})
	if err != nil {
		t.Fatalf("empty Inbox() attempted a write or failed: %v", err)
	}
	if empty.Messages == nil || len(empty.Messages) != 0 || empty.Since == nil || *empty.Since != 500 ||
		empty.ReadUpTo != 500 || empty.StoreVersion != 500 {
		t.Fatalf("empty inbox = %#v, want cursor retained and StoreVersion computed before cursor", empty)
	}
	cursor, err := env.cursor.Query(ctx, queries.ReadCursorQuery{Role: "@DO", Product: "Chat"})
	if err != nil || cursor.LastReadAt == nil || *cursor.LastReadAt != 500 {
		t.Fatalf("ReadCursor(existing) = %#v, %v", cursor, err)
	}
	missing, err := env.cursor.Query(ctx, queries.ReadCursorQuery{Role: "@NONE", Product: "Chat"})
	if err != nil || missing.LastReadAt != nil {
		t.Fatalf("ReadCursor(missing) = %#v, %v; want nil without insert", missing, err)
	}
	mustIntegrationExec(t, ctx, pool, `
DROP TRIGGER "reject_query_cursor_write_for_test" ON "ReadModel"."last_read";
DROP FUNCTION "ReadModel"."reject_query_cursor_write_for_test"();`)

	var cursorCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ReadModel"."last_read"`).Scan(&cursorCount); err != nil {
		t.Fatalf("count query cursors: %v", err)
	}
	if cursorCount != 3 {
		t.Fatalf("cursor count = %d, want exactly Chat/@DO, XDiary/@DO, Chat/@TE", cursorCount)
	}
	assertQueryNoEventStoreSchema(t, ctx, pool)
}

func TestIntegrationRecentSearchAndLastTimestampWithoutEventStore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool := newDisposableMessagesPostgres(t)
	options := persistence.ProjectionOptions{SchemaName: "ReadModel"}
	if err := persistence.InitializeProjectionSchema(ctx, pool, options); err != nil {
		t.Fatalf("InitializeProjectionSchema() error = %v", err)
	}
	if err := persistence.InitializeProjectionSchema(ctx, pool, options); err != nil {
		t.Fatalf("InitializeProjectionSchema(idempotent fresh run) error = %v", err)
	}
	assertQueryNoEventStoreSchema(t, ctx, pool)
	env := newQueryIntegrationEnvironment(t, pool, options)

	if got, err := env.lastTimestamp.Query(ctx); err != nil || got != 0 {
		t.Fatalf("LastTimestamp(empty) = %d, %v; want 0", got, err)
	}

	target := uuid.New()
	skipOne := uuid.New()
	skipTwo := uuid.New()
	crossProduct := uuid.New()
	broadcast := uuid.New()
	latest := uuid.New()
	attachmentOne := uuid.New()
	attachmentTwo := uuid.New()
	replyTo := uuid.New()
	targetModel := applyQuerySend(t, ctx, env, querySendFixture{
		id: target, version: 100, product: "Chat", role: "@BE", to: "@DO", text: "needle match",
		attachments: []uuid.UUID{attachmentOne}, replyTo: &replyTo, extendedFields: map[string]string{"priority": "high"},
	})
	targetModel = applyQueryAddAttachment(t, ctx, env, targetModel, 700, attachmentTwo)
	applyQueryRead(t, ctx, env, targetModel, 800, "@DO")
	applyQuerySend(t, ctx, env, querySendFixture{id: skipOne, version: 200, product: "Chat", role: "@BE", to: "@TE", text: "needle skip one"})
	applyQuerySend(t, ctx, env, querySendFixture{id: skipTwo, version: 300, product: "Chat", role: "@BE", to: "@TE", text: "needle skip two"})
	applyQuerySend(t, ctx, env, querySendFixture{id: crossProduct, version: 400, product: "XDiary", role: "@AR", to: "@DO", text: "needle cross product"})
	applyQuerySend(t, ctx, env, querySendFixture{id: broadcast, version: 500, product: "Chat", role: "@BE", to: "ALL", text: "needle broadcast"})
	applyQuerySend(t, ctx, env, querySendFixture{id: latest, version: 600, product: "Chat", role: "@BE", to: "@TE", text: "needle latest"})

	recent, err := env.recent.Query(ctx, queries.RecentQuery{Since: 100, Limit: 2, Product: "Chat"})
	if err != nil {
		t.Fatalf("Recent(Chat latest two) error = %v", err)
	}
	if got, want := queryRecentIDs(recent.Messages), []uuid.UUID{broadcast, latest}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Recent IDs = %v, want latest N returned ascending %v", got, want)
	}
	if recent.Since != 100 || recent.Product != "Chat" || recent.Messages[0].Timestamp != 500 || recent.Messages[1].Timestamp != 600 {
		t.Fatalf("Recent metadata/order = %#v", recent)
	}
	xdiaryRecent, err := env.recent.Query(ctx, queries.RecentQuery{Since: 0, Limit: 0, Product: "XDiary"})
	if err != nil || len(xdiaryRecent.Messages) != 1 || xdiaryRecent.Messages[0].MessageID != crossProduct {
		t.Fatalf("Recent(exact XDiary) = %#v, %v", xdiaryRecent, err)
	}

	// The three newer SQL candidates are non-matches. Applying LIMIT before the
	// addressee matcher would incorrectly return an empty page instead of target.
	paged, err := env.search.Query(ctx, queries.SearchQuery{
		Text: "needle", From: "@BE", Product: "Chat", To: "@do", Limit: 1,
	})
	if err != nil || len(paged) != 1 || paged[0].ID != target {
		t.Fatalf("Search(addressee before limit) = %#v, %v; want target %s", paged, err, target)
	}

	latestFirst, err := env.search.Query(ctx, queries.SearchQuery{Text: "needle", Product: "Chat", Limit: 2})
	if err != nil || len(latestFirst) != 2 || latestFirst[0].ID != latest || latestFirst[1].ID != broadcast {
		t.Fatalf("Search(latest first) = %#v, %v", latestFirst, err)
	}
	roleOnly, err := env.search.Query(ctx, queries.SearchQuery{To: "@dO"})
	gotRoleOnly, wantRoleOnly := queryMessageIDs(roleOnly), []uuid.UUID{crossProduct, target}
	if err != nil || !reflect.DeepEqual(gotRoleOnly, wantRoleOnly) {
		t.Fatalf("Search(role-only addressee) = %v, %v; want %v", gotRoleOnly, err, wantRoleOnly)
	}
	allProduct, err := env.search.Query(ctx, queries.SearchQuery{To: "ALL@chat"})
	if err != nil || len(allProduct) != 1 || allProduct[0].ID != broadcast {
		t.Fatalf("Search(ALL@product) = %#v, %v", allProduct, err)
	}
	roleProduct, err := env.search.Query(ctx, queries.SearchQuery{To: "@do@CHAT"})
	if err != nil || len(roleProduct) != 1 || roleProduct[0].ID != target {
		t.Fatalf("Search(@role@product) = %#v, %v", roleProduct, err)
	}

	exactTime := int64(100)
	full, err := env.search.Query(ctx, queries.SearchQuery{Timestamp: &exactTime})
	if err != nil || len(full) != 1 {
		t.Fatalf("Search(exact timestamp) = %#v, %v", full, err)
	}
	gotFull := full[0]
	if gotFull.ID != target || gotFull.Product != "Chat" || gotFull.Role != "@BE" || gotFull.Timestamp != 100 ||
		gotFull.Text != "needle match" || !reflect.DeepEqual(gotFull.To, []queries.AddresseeView{{Product: "Chat", Role: "@DO"}}) ||
		!reflect.DeepEqual(gotFull.Attachments, []uuid.UUID{attachmentOne, attachmentTwo}) ||
		gotFull.ReplyTo == nil || *gotFull.ReplyTo != replyTo ||
		!reflect.DeepEqual(gotFull.ExtendedFields, map[string]string{"priority": "high"}) ||
		!reflect.DeepEqual(gotFull.ReadReceipts, []queries.ReadReceiptView{{Product: "Chat", Role: "@DO", Moment: 800}}) {
		t.Fatalf("Search full DTO = %#v", gotFull)
	}

	for name, query := range map[string]queries.SearchQuery{
		"text contains is case-sensitive": {Text: "NEEDLE"},
		"from is exact":                   {From: "@be"},
		"product is exact":                {Product: "chat"},
		"timestamp excludes neighbors":    {Timestamp: &exactTime, From: "@TE"},
	} {
		t.Run(name, func(t *testing.T) {
			rows, err := env.search.Query(ctx, query)
			if err != nil || len(rows) != 0 {
				t.Fatalf("Search(%#v) = %#v, %v; want no rows", query, rows, err)
			}
		})
	}

	if got, err := env.lastTimestamp.Query(ctx); err != nil || got != 600 {
		t.Fatalf("LastTimestamp() = %d, %v; want MAX(timestamp)=600, not later aggregate version 800", got, err)
	}
	assertQueryNoEventStoreSchema(t, ctx, pool)
}

type queryIntegrationEnvironment struct {
	projector     *persistence.Projector
	inbox         *queries.InboxService
	cursor        *queries.ReadCursorService
	recent        *queries.RecentService
	search        *queries.SearchService
	lastTimestamp *queries.LastTimestampService
}

func newQueryIntegrationEnvironment(t *testing.T, pool *pgxpool.Pool, options persistence.ProjectionOptions) *queryIntegrationEnvironment {
	t.Helper()
	serializer := newPersistenceSerializer(t)
	projector, err := persistence.NewProjector(pool, options, serializer)
	if err != nil {
		t.Fatalf("NewProjector() error = %v", err)
	}
	store, err := persistence.NewQueryStore(pool, options)
	if err != nil {
		t.Fatalf("NewQueryStore() error = %v", err)
	}
	inbox, err := queries.NewInboxService(store)
	if err != nil {
		t.Fatalf("NewInboxService() error = %v", err)
	}
	cursor, err := queries.NewReadCursorService(store)
	if err != nil {
		t.Fatalf("NewReadCursorService() error = %v", err)
	}
	recent, err := queries.NewRecentService(store)
	if err != nil {
		t.Fatalf("NewRecentService() error = %v", err)
	}
	search, err := queries.NewSearchService(store)
	if err != nil {
		t.Fatalf("NewSearchService() error = %v", err)
	}
	lastTimestamp, err := queries.NewLastTimestampService(store)
	if err != nil {
		t.Fatalf("NewLastTimestampService() error = %v", err)
	}
	return &queryIntegrationEnvironment{projector: projector, inbox: inbox, cursor: cursor, recent: recent, search: search, lastTimestamp: lastTimestamp}
}

type querySendFixture struct {
	id             uuid.UUID
	version        int64
	product        string
	role           string
	to             string
	text           string
	attachments    []uuid.UUID
	replyTo        *uuid.UUID
	extendedFields map[string]string
}

func applyQuerySend(t *testing.T, ctx context.Context, env *queryIntegrationEnvironment, fixture querySendFixture) *messages.AnemicModel {
	t.Helper()
	operation := messages.NewAggregate(messages.NewDefaultAnemicModel(fixture.id)).SendMessage(
		events.NewCommandToAggregate(uuid.New(), messages.CommandSendMessage, "query-seed", fixture.version),
		fixture.product, fixture.role, fixture.to, fixture.text, fixture.attachments, fixture.replyTo, fixture.extendedFields,
	)
	requirePersistenceStatus(t, operation, result.Success)
	applyQueryOperation(t, ctx, env, operation)
	return persistenceModel(t, operation)
}

func applyQueryAddAttachment(t *testing.T, ctx context.Context, env *queryIntegrationEnvironment, model *messages.AnemicModel, version int64, attachment uuid.UUID) *messages.AnemicModel {
	t.Helper()
	operation := messages.NewAggregate(model).AddAttachment(
		events.NewCommandToAggregate(uuid.New(), messages.CommandAddAttachment, "query-seed", version), attachment,
	)
	requirePersistenceStatus(t, operation, result.Success)
	applyQueryOperation(t, ctx, env, operation)
	return persistenceModel(t, operation)
}

func applyQueryRead(t *testing.T, ctx context.Context, env *queryIntegrationEnvironment, model *messages.AnemicModel, version int64, addressee string) {
	t.Helper()
	operation := messages.NewAggregate(model).ReadMessage(
		events.NewCommandToAggregate(uuid.New(), messages.CommandReadMessage, "query-seed", version), addressee,
	)
	requirePersistenceStatus(t, operation, result.Success)
	applyQueryOperation(t, ctx, env, operation)
}

func applyQueryOperation(t *testing.T, ctx context.Context, env *queryIntegrationEnvironment, operation *result.AggregateResult) {
	t.Helper()
	event := requirePersistenceEvent(t, operation)
	entry, err := persistence.MapDomainEvent(newPersistenceSerializer(t), event)
	if err != nil {
		t.Fatalf("MapDomainEvent(query seed) error = %v", err)
	}
	entry.CreatedAt = time.UnixMilli(entry.Version).UTC()
	if err := env.projector.Apply(ctx, entry); err != nil {
		t.Fatalf("Projector.Apply(query seed %s/%d) error = %v", entry.ID, entry.Version, err)
	}
}

func assertQueryInboxColumns(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT column_name FROM information_schema.columns
		WHERE table_schema = 'ReadModel' AND table_name = 'inbox'`)
	if err != nil {
		t.Fatalf("list inbox columns: %v", err)
	}
	defer rows.Close()
	columns := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan inbox column: %v", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate inbox columns: %v", err)
	}
	for _, name := range []string{"source_product", "from", "text", "version"} {
		if !columns[name] {
			t.Errorf("additive inbox schema lacks %s; columns = %v", name, columns)
		}
	}
}

func assertQueryNoEventStoreSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'Commands')`).Scan(&exists); err != nil {
		t.Fatalf("check Event Store absence: %v", err)
	}
	if exists {
		t.Fatal("query integration database unexpectedly contains an Event Store Commands schema")
	}
}

func assertQueryCursor(t *testing.T, ctx context.Context, pool *pgxpool.Pool, product, role string, want int64) {
	t.Helper()
	var got int64
	if err := pool.QueryRow(ctx, `SELECT last_read_at FROM "ReadModel"."last_read" WHERE product = $1 AND role = $2`, product, role).Scan(&got); err != nil {
		t.Fatalf("read cursor %s/%s: %v", product, role, err)
	}
	if got != want {
		t.Fatalf("cursor %s/%s = %d, want %d", product, role, got, want)
	}
}

func assertQueryCursorAbsent(t *testing.T, ctx context.Context, pool *pgxpool.Pool, product, role string) {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM "ReadModel"."last_read" WHERE product = $1 AND role = $2`, product, role).Scan(&count); err != nil {
		t.Fatalf("count cursor %s/%s: %v", product, role, err)
	}
	if count != 0 {
		t.Fatalf("cursor %s/%s unexpectedly exists", product, role)
	}
}

func queryInboxIDs(rows []queries.InboxItemView) []uuid.UUID {
	ids := make([]uuid.UUID, len(rows))
	for index, row := range rows {
		ids[index] = row.MessageID
	}
	return ids
}

func queryRecentIDs(rows []queries.SummaryItemView) []uuid.UUID {
	ids := make([]uuid.UUID, len(rows))
	for index, row := range rows {
		ids[index] = row.MessageID
	}
	return ids
}

func queryMessageIDs(rows []queries.MessageView) []uuid.UUID {
	ids := make([]uuid.UUID, len(rows))
	for index, row := range rows {
		ids[index] = row.ID
	}
	return ids
}
