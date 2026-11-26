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

func openTest(t testing.TB) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kleia.db")
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func sample() ports.Conversation {
	at := time.Date(2026, 11, 21, 9, 18, 0, 0, time.UTC)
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
		Summary:      &ports.Summary{Text: "L'utilisateur prépare un comité.", Covers: 2, CreatedAt: at},
		Contaminated: true,
		CreatedAt:    at,
		UpdatedAt:    at.Add(time.Minute),
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	want := sample()
	if err := s.Save(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(ctx, want.ID)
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
	s, path := openTest(t)
	ctx := context.Background()
	want := sample()
	if err := s.Save(ctx, want); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s2.Close() }()
	got, err := s2.Load(ctx, want.ID)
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
	s, _ := openTest(t)
	ctx := context.Background()
	c := sample()
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Contaminated = false
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load(ctx, c.ID)
	if !got.Contaminated {
		t.Error("the tainted marking was lifted")
	}
}

// A conversation created with incognito on and persisted (History switch
// off) stays incognito, in Load and List, whatever a later Save says.
func TestIncognitoIsPersistedAndSticky(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	c := sample()
	c.Incognito = true
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Incognito = false
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load(ctx, c.ID)
	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Incognito || len(list) != 1 || !list[0].Incognito {
		t.Errorf("the incognito status is lost: %v, %+v", got.Incognito, list)
	}
}

func TestSaveAppendsAndTruncates(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	c := sample()
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	c.Messages = append(c.Messages, ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Fini"}}})
	c.Summary = nil
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load(ctx, c.ID)
	if len(got.Messages) != 5 || got.Summary != nil {
		t.Fatalf("%d messages, summary %v; want 5 and none", len(got.Messages), got.Summary)
	}
	c.Messages = c.Messages[:1]
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Load(ctx, c.ID)
	if len(got.Messages) != 1 {
		t.Fatalf("%d messages, want 1", len(got.Messages))
	}
}

func TestLoadUnknown(t *testing.T) {
	s, _ := openTest(t)
	if _, err := s.Load(context.Background(), "absent"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("error = %v, want ErrConversationNotFound", err)
	}
	if err := s.SetPinned(context.Background(), "absent", true); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("error = %v, want ErrConversationNotFound", err)
	}
}

func TestListPinnedFirst(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []ports.ConversationID{"a", "b", "c"} {
		c := ports.Conversation{ID: id, Title: string(id), CreatedAt: base, UpdatedAt: base.Add(time.Duration(i) * time.Hour)}
		if err := s.Save(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetPinned(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	// A new save does not unpin.
	if err := s.Save(ctx, ports.Conversation{ID: "a", Title: "a", CreatedAt: base, UpdatedAt: base}); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []ports.ConversationID
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	if !reflect.DeepEqual(ids, []ports.ConversationID{"a", "c", "b"}) || !list[0].Pinned {
		t.Fatalf("order = %v (pinned: %v), want [a c b]", ids, list[0].Pinned)
	}
}

func TestMigrationsAreVersioned(t *testing.T) {
	s, path := openTest(t)
	ctx := context.Background()
	v, err := schemaVersion(ctx, s.db)
	if err != nil || v != len(migrations) {
		t.Fatalf("version = %d, %v; want %d", v, err, len(migrations))
	}
	_ = s.Close()

	// Reopening: nothing is replayed.
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s2.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil || n != len(migrations) {
		t.Fatalf("%d migrations recorded, %v; want %d", n, err, len(migrations))
	}
	// Database from a future version: refused, untouched.
	if _, err := s2.db.ExecContext(ctx, `INSERT INTO schema_migrations VALUES (?, 'future', 0)`, len(migrations)+1); err != nil {
		t.Fatal(err)
	}
	_ = s2.Close()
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
	db, err := open(ctx, path, first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO a VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	db, err = open(ctx, path, append(first, migration{name: "b", sql: `ALTER TABLE a ADD COLUMN y INTEGER DEFAULT 2`}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var x, y int
	if err := db.QueryRowContext(ctx, `SELECT x, y FROM a`).Scan(&x, &y); err != nil || x != 1 || y != 2 {
		t.Fatalf("row = %d, %d, %v", x, y, err)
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
	db, err := open(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var n int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'ok'`).Scan(&n)
	if v, _ := schemaVersion(ctx, db); v != 0 || n != 0 {
		t.Fatalf("version %d, table created: %v", v, n == 1)
	}
}
