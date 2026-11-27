package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestConversationSettingsRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, path := openTest(t)
	c := sample()
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	if set, found, err := s.ConversationSettings(ctx, c.ID); err != nil || found || set.Permissions != nil {
		t.Fatalf("before any write: %+v, %v, %v", set, found, err)
	}
	want := ports.ConversationSettings{
		Permissions: []ports.PermissionRule{
			{Pattern: "files.*", Level: ports.LevelConfirm, Constraints: &ports.Constraints{Folders: []string{"/home/u/Projects"}, Outside: ports.LevelForbidden}},
			{Pattern: "email.send", Level: ports.LevelForbidden},
			{Pattern: "email.*", Level: ports.LevelAuto, Constraints: &ports.Constraints{Accounts: []string{"work"}, Recipients: []string{"@x.org"}, Outside: ports.LevelConfirm}},
		},
		// The dedicated grants of contaminated conversations (ADR 0079).
		ContaminatedGrants: []ports.Grant{
			{Tool: "email.send"},
			{Tool: "files.write", Constraints: &ports.Constraints{Folders: []string{"/home/me/Projects"}}},
		},
		Instructions: "Answer in French.",
		Scope:        "s-project",
	}
	if err := s.SetConversationSettings(ctx, c.ID, ports.ConversationSettings{Instructions: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetConversationSettings(ctx, c.ID, want); err != nil {
		t.Fatal(err)
	}
	// A save of the conversation (after each turn) keeps its settings.
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s2.Close() }()
	got, found, err := s2.ConversationSettings(ctx, c.ID)
	if err != nil || !found || !reflect.DeepEqual(got, want) {
		t.Fatalf("reopened: %+v, %v, %v", got, found, err)
	}
	// They go with their conversation.
	if _, err := s2.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s2.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversation_settings`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d settings left, %v", n, err)
	}
}

func TestConversationSettingsEmptyRules(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	c := sample()
	_ = s.Save(ctx, c)
	// No rule at all is still settings: the conversation follows nothing
	// but the ceiling, found true.
	if err := s.SetConversationSettings(ctx, c.ID, ports.ConversationSettings{}); err != nil {
		t.Fatal(err)
	}
	if set, found, err := s.ConversationSettings(ctx, c.ID); err != nil || !found || len(set.Permissions) != 0 {
		t.Fatalf("%+v, %v, %v", set, found, err)
	}
}

func TestConversationSettingsUnknownConversation(t *testing.T) {
	s, _ := openTest(t)
	err := s.SetConversationSettings(context.Background(), "nope", ports.ConversationSettings{})
	if !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("err = %v", err)
	}
}

// A database from before the migration keeps its conversations, which have
// no settings.
func TestConversationSettingsMigrationOnExistingBase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kleia.db")
	db, err := open(ctx, path, migrations[:migrationIndex(t, "conversation settings")])
	if err != nil {
		t.Fatal(err)
	}
	old := &Store{db: db}
	if err := old.Save(ctx, sample()); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if _, found, err := s.ConversationSettings(ctx, sample().ID); err != nil || found {
		t.Fatalf("found = %v, %v", found, err)
	}
	if err := s.SetConversationSettings(ctx, sample().ID, ports.ConversationSettings{Instructions: "x"}); err != nil {
		t.Fatal(err)
	}
}

// A row saved before the scope column existed reads an empty scope: the
// conversation searches the default scope.
func TestConversationSettingsScopeMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kleia.db")
	db, err := open(ctx, path, migrations[:migrationIndex(t, "conversation scope")])
	if err != nil {
		t.Fatal(err)
	}
	old := &Store{db: db}
	id := sample().ID
	if err := old.Save(ctx, sample()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO conversation_settings VALUES (?, '[]', 'kept', 0)`, string(id)); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	set, found, err := s.ConversationSettings(ctx, id)
	if err != nil || !found || set.Scope != "" || set.Instructions != "kept" {
		t.Fatalf("%+v, %v, %v", set, found, err)
	}
}

// migrationIndex is the position of the migration name.
func migrationIndex(t *testing.T, name string) int {
	t.Helper()
	for i, m := range migrations {
		if m.name == name {
			return i
		}
	}
	t.Fatalf("no migration %q", name)
	return 0
}

func TestConversationSettingsCorruptRow(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	c := sample()
	_ = s.Save(ctx, c)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO conversation_settings (conversation_id, permissions, instructions, updated_at) VALUES (?, 'not json', '', 0)`, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ConversationSettings(ctx, c.ID); err == nil {
		t.Fatal("a corrupt row must fail the read")
	}
}

func TestConversationSettingsClosedDatabase(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	_ = s.Close()
	if _, _, err := s.ConversationSettings(ctx, "c1"); err == nil {
		t.Fatal("read on a closed database")
	}
	if err := s.SetConversationSettings(ctx, "c1", ports.ConversationSettings{}); err == nil || errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("write on a closed database: %v", err)
	}
}
