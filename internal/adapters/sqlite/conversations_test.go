package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func openTest(tester testing.TB) (*Store, string) {
	tester.Helper()
	path := filepath.Join(tester.TempDir(), "kleia.db")
	store, err := Open(context.Background(), path)
	if err != nil {
		tester.Fatal(err)
	}
	tester.Cleanup(func() { _ = store.Close() })
	return store, path
}

func sample() ports.Conversation {
	when := time.Date(2026, 11, 21, 9, 18, 0, 0, time.UTC)
	return ports.Conversation{
		ID:       "c1",
		Title:    "Préparation comité",
		Provider: "anthropic",
		Model:    "claude-sonnet-5-5",
		Messages: []ports.Message{
			{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Lis mes emails"}}},
			{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{
				ports.TextPart{Text: "Je regarde."},
				ports.ToolCallPart{ID: "call-1", Name: "email.read", Args: json.RawMessage(`{"id":"42"}`)},
				ports.ProviderPart{Provider: "anthropic", Data: json.RawMessage(`[{"type":"thinking"}]`)},
			}},
			{Role: ports.RoleTool, Origin: ports.OriginExternal, Parts: []ports.Part{
				ports.ToolResultPart{CallID: "call-1", Content: "Bonjour, voici la facture", Untrusted: true, Data: json.RawMessage(`{"id":"42"}`)},
			}},
			{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.ImagePart{MediaType: "image/png", Data: []byte{1, 2, 3}}}},
		},
		Summary:      &ports.Summary{Text: "L'utilisateur prépare un comité.", Covers: 2, CreatedAt: when},
		Contaminated: true,
		CreatedAt:    when,
		UpdatedAt:    when.Add(time.Minute),
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	want := sample()
	if err := store.Save(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(ctx, want.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertSame(t, got, want)
}

func assertSame(t *testing.T, got, want ports.Conversation) {
	t.Helper()
	if !got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Errorf("dates = %v/%v, want %v/%v", got.CreatedAt, got.UpdatedAt, want.CreatedAt, want.UpdatedAt)
	}
	if (got.Summary == nil) != (want.Summary == nil) {
		t.Fatalf("summary = %+v, want %+v", got.Summary, want.Summary)
	}
	if want.Summary != nil {
		if got.Summary.Text != want.Summary.Text || got.Summary.Covers != want.Summary.Covers || !got.Summary.CreatedAt.Equal(want.Summary.CreatedAt) {
			t.Errorf("summary = %+v, want %+v", got.Summary, want.Summary)
		}
	}
	got.CreatedAt, got.UpdatedAt, got.Summary = want.CreatedAt, want.UpdatedAt, want.Summary
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reloaded conversation:\n%+v\nwant:\n%+v", got, want)
	}
}

func TestReopenedDatabaseKeepsEverything(t *testing.T) {
	store, path := openTest(t)
	ctx := context.Background()
	want := sample()
	if err := store.Save(ctx, want); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	got, err := reopened.Load(ctx, want.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertSame(t, got, want)
	if !got.Contaminated {
		t.Error("a reopened conversation must stay tainted")
	}
}

// A tainted conversation stays so, even if a later save
// forgets the marking.
func TestContaminationIsSticky(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	conversation := sample()
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	conversation.Contaminated = false
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Load(ctx, conversation.ID)
	if !got.Contaminated {
		t.Error("the tainted marking was lifted")
	}
}

// A conversation created with incognito on and persisted (History switch
// off) stays incognito, in Load and List, whatever a later Save says.
func TestIncognitoIsPersistedAndSticky(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	conversation := sample()
	conversation.Incognito = true
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	conversation.Incognito = false
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Load(ctx, conversation.ID)
	list, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Incognito || len(list) != 1 || !list[0].Incognito {
		t.Errorf("the incognito status is lost: %v, %+v", got.Incognito, list)
	}
}

func TestSaveAppendsAndTruncates(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	conversation := sample()
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	conversation.Messages = append(conversation.Messages, ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Fini"}}})
	conversation.Summary = nil
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Load(ctx, conversation.ID)
	if len(got.Messages) != 5 || got.Summary != nil {
		t.Fatalf("%d messages, summary %v; want 5 and none", len(got.Messages), got.Summary)
	}
	conversation.Messages = conversation.Messages[:1]
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	got, _ = store.Load(ctx, conversation.ID)
	if len(got.Messages) != 1 {
		t.Fatalf("%d messages, want 1", len(got.Messages))
	}
}

func TestLoadUnknown(t *testing.T) {
	store, _ := openTest(t)
	if _, err := store.Load(context.Background(), "absent"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("error = %v, want ErrConversationNotFound", err)
	}
	if err := store.SetPinned(context.Background(), "absent", true); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("error = %v, want ErrConversationNotFound", err)
	}
}

func TestListPinnedFirst(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []ports.ConversationID{"a", "b", "c"} {
		conversation := ports.Conversation{ID: id, Title: string(id), CreatedAt: base, UpdatedAt: base.Add(time.Duration(i) * time.Hour)}
		if err := store.Save(ctx, conversation); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetPinned(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	// A new save does not unpin.
	if err := store.Save(ctx, ports.Conversation{ID: "a", Title: "a", CreatedAt: base, UpdatedAt: base}); err != nil {
		t.Fatal(err)
	}
	list, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []ports.ConversationID
	for _, summary := range list {
		ids = append(ids, summary.ID)
	}
	if !reflect.DeepEqual(ids, []ports.ConversationID{"a", "c", "b"}) || !list[0].Pinned {
		t.Fatalf("order = %v (pinned: %v), want [a c b]", ids, list[0].Pinned)
	}
}

func TestMigrationsAreVersioned(t *testing.T) {
	store, path := openTest(t)
	ctx := context.Background()
	version, err := schemaVersion(ctx, store.database)
	if err != nil || version != len(migrations) {
		t.Fatalf("version = %d, %v; want %d", version, err, len(migrations))
	}
	_ = store.Close()

	// Reopening: nothing is replayed.
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := reopened.database.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil || count != len(migrations) {
		t.Fatalf("%d migrations recorded, %v; want %d", count, err, len(migrations))
	}
	// Database from a future version: refused, untouched.
	if _, err := reopened.database.ExecContext(ctx, `INSERT INTO schema_migrations VALUES (?, 'future', 0)`, len(migrations)+1); err != nil {
		t.Fatal(err)
	}
	_ = reopened.Close()
	if _, err := Open(ctx, path); !errors.Is(err, ErrTooRecent) {
		t.Fatalf("error = %v, want ErrTooRecent", err)
	}
}

// An added migration applies to an existing database, without touching the
// previous ones.
func TestNewMigrationAppliesOnExistingBase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "m.db")
	first := []migration{{name: "a", sql: `CREATE TABLE a (x INTEGER)`}}
	database, err := open(ctx, path, first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO a VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	_ = database.Close()
	database, err = open(ctx, path, append(first, migration{name: "b", sql: `ALTER TABLE a ADD COLUMN y INTEGER DEFAULT 2`}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	var columnX, columnY int
	if err := database.QueryRowContext(ctx, `SELECT x, y FROM a`).Scan(&columnX, &columnY); err != nil || columnX != 1 || columnY != 2 {
		t.Fatalf("row = %d, %d, %v", columnX, columnY, err)
	}
}

// A failing migration is rolled back entirely.
func TestFailedMigrationRollsBack(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "m.db")
	bad := []migration{{name: "broken", sql: `CREATE TABLE ok (x INTEGER); CREATE TABLE ok (x INTEGER);`}}
	if _, err := open(ctx, path, bad); err == nil {
		t.Fatal("the migration should have failed")
	}
	database, err := open(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	var count int
	_ = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'ok'`).Scan(&count)
	if version, _ := schemaVersion(ctx, database); version != 0 || count != 0 {
		t.Fatalf("version %d, table created: %v", version, count == 1)
	}
}

// A resume's save removes the marker it replaced: the store keeps the
// messages of the save, no more (ADR 0089).
func TestFailureMarkerIsReplacedByTheNextSave(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	conversation := ports.Conversation{ID: "failed", CreatedAt: time.Now(), UpdatedAt: time.Now(), Messages: []ports.Message{
		{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Summarise my week"}}},
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TurnFailurePart{Code: "model.failed"}}},
	}}
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	conversation.Messages[1] = ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Busy."}}}
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(ctx, conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 2 || len(got.Messages[1].Parts) != 1 || got.Messages[1].Parts[0] != (ports.TextPart{Text: "Busy."}) {
		t.Fatalf("saved %+v", got.Messages)
	}
}

// An edited message (ADR 0090) saves a history cut before it and extended
// with the new turn: the later rows go, and search no longer finds the text
// of the cut messages.
func TestSaveOfACutAndExtendedHistory(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	message := func(role ports.Role, origin ports.Origin, text string) ports.Message {
		return ports.Message{Role: role, Origin: origin, Parts: []ports.Part{ports.TextPart{Text: text}}}
	}
	conversation := ports.Conversation{ID: "edited", Title: "Week", CreatedAt: when, UpdatedAt: when, Messages: []ports.Message{
		message(ports.RoleUser, ports.OriginUser, "Summarise my week"),
		message(ports.RoleAssistant, ports.OriginModel, "Your week is busy."),
		message(ports.RoleUser, ports.OriginUser, "How many flamingos?"),
		message(ports.RoleAssistant, ports.OriginModel, "Seven flamingos."),
		message(ports.RoleUser, ports.OriginUser, "And penguins?"),
		message(ports.RoleAssistant, ports.OriginModel, "Two penguins."),
	}}
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	if found, err := store.Search(ctx, "penguins"); err != nil || len(found) != 1 {
		t.Fatalf("search before the edit: %v, %v", found, err)
	}
	conversation.Messages = append(conversation.Messages[:2:2],
		message(ports.RoleUser, ports.OriginUser, "How many meetings?"),
		message(ports.RoleAssistant, ports.OriginModel, "Three meetings."),
	)
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(ctx, conversation.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertSame(t, got, conversation)
	for _, cut := range []string{"penguins", "flamingos"} {
		if found, err := store.Search(ctx, cut); err != nil || len(found) != 0 {
			t.Errorf("search %q after the edit: %v, %v", cut, found, err)
		}
	}
	if found, err := store.Search(ctx, "meetings"); err != nil || len(found) != 1 {
		t.Errorf("search of the new turn: %v, %v", found, err)
	}
}
