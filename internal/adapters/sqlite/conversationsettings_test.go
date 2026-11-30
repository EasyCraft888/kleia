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
	store, path := openTest(t)
	conversation := sample()
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	if set, found, err := store.ConversationSettings(ctx, conversation.ID); err != nil || found || set.Permissions != nil {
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
	if err := store.SetConversationSettings(ctx, conversation.ID, ports.ConversationSettings{Instructions: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetConversationSettings(ctx, conversation.ID, want); err != nil {
		t.Fatal(err)
	}
	// A save of the conversation (after each turn) keeps its settings.
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	got, found, err := reopened.ConversationSettings(ctx, conversation.ID)
	if err != nil || !found || !reflect.DeepEqual(got, want) {
		t.Fatalf("reopened: %+v, %v, %v", got, found, err)
	}
	// They go with their conversation.
	if _, err := reopened.Delete(ctx, conversation.ID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := reopened.database.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversation_settings`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("%d settings left, %v", count, err)
	}
}

func TestConversationSettingsEmptyRules(t *testing.T) {
	ctx := context.Background()
	store, _ := openTest(t)
	conversation := sample()
	_ = store.Save(ctx, conversation)
	// No rule at all is still settings: the conversation follows nothing
	// but the ceiling, found true.
	if err := store.SetConversationSettings(ctx, conversation.ID, ports.ConversationSettings{}); err != nil {
		t.Fatal(err)
	}
	if set, found, err := store.ConversationSettings(ctx, conversation.ID); err != nil || !found || len(set.Permissions) != 0 {
		t.Fatalf("%+v, %v, %v", set, found, err)
	}
}

func TestConversationSettingsUnknownConversation(t *testing.T) {
	store, _ := openTest(t)
	err := store.SetConversationSettings(context.Background(), "nope", ports.ConversationSettings{})
	if !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("err = %v", err)
	}
}

// A database from before the migration keeps its conversations, which have
// no settings.
func TestConversationSettingsMigrationOnExistingBase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kleia.db")
	database, err := open(ctx, path, migrations[:migrationIndex(t, "conversation settings")])
	if err != nil {
		t.Fatal(err)
	}
	old := &Store{database: database}
	if err := old.Save(ctx, sample()); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	if _, found, err := store.ConversationSettings(ctx, sample().ID); err != nil || found {
		t.Fatalf("found = %v, %v", found, err)
	}
	if err := store.SetConversationSettings(ctx, sample().ID, ports.ConversationSettings{Instructions: "x"}); err != nil {
		t.Fatal(err)
	}
}

// A row saved before the scope column existed reads an empty scope: the
// conversation searches the default scope.
func TestConversationSettingsScopeMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kleia.db")
	database, err := open(ctx, path, migrations[:migrationIndex(t, "conversation scope")])
	if err != nil {
		t.Fatal(err)
	}
	old := &Store{database: database}
	id := sample().ID
	if err := old.Save(ctx, sample()); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx,
		`INSERT INTO conversation_settings VALUES (?, '[]', 'kept', 0)`, string(id)); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	set, found, err := store.ConversationSettings(ctx, id)
	if err != nil || !found || set.Scope != "" || set.Instructions != "kept" {
		t.Fatalf("%+v, %v, %v", set, found, err)
	}
}

// migrationIndex is the position of the migration name.
func migrationIndex(t *testing.T, name string) int {
	t.Helper()
	for i, migration := range migrations {
		if migration.name == name {
			return i
		}
	}
	t.Fatalf("no migration %q", name)
	return 0
}

func TestConversationSettingsCorruptRow(t *testing.T) {
	ctx := context.Background()
	store, _ := openTest(t)
	conversation := sample()
	_ = store.Save(ctx, conversation)
	if _, err := store.database.ExecContext(ctx,
		`INSERT INTO conversation_settings (conversation_id, permissions, instructions, updated_at) VALUES (?, 'not json', '', 0)`, string(conversation.ID)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ConversationSettings(ctx, conversation.ID); err == nil {
		t.Fatal("a corrupt row must fail the read")
	}
}

func TestConversationSettingsClosedDatabase(t *testing.T) {
	ctx := context.Background()
	store, _ := openTest(t)
	_ = store.Close()
	if _, _, err := store.ConversationSettings(ctx, "c1"); err == nil {
		t.Fatal("read on a closed database")
	}
	if err := store.SetConversationSettings(ctx, "c1", ports.ConversationSettings{}); err == nil || errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("write on a closed database: %v", err)
	}
}
