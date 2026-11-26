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
		Permissions:  []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelConfirm}, {Pattern: "email.send", Level: ports.LevelForbidden}},
		Instructions: "Answer in French.",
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
	db, err := open(ctx, path, migrations[:len(migrations)-1])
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

func TestConversationSettingsCorruptRow(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	c := sample()
	_ = s.Save(ctx, c)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO conversation_settings VALUES (?, 'not json', '', 0)`, string(c.ID)); err != nil {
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
