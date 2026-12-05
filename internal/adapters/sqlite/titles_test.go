package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// A title once stored changes through SetTitle and ReplaceTitle alone: a
// later Save of the messages keeps it (F15-5).
func TestTitleChangesThroughItsOwnMethods(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	conversation := sample()
	conversation.Title = ""
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	conversation.Title = "Derived"
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	if replaced, err := store.ReplaceTitle(ctx, conversation.ID, "Other", "Generated"); err != nil || replaced {
		t.Fatalf("replaced a title that is no longer from: %v, %v", replaced, err)
	}
	if replaced, err := store.ReplaceTitle(ctx, conversation.ID, "Derived", "Generated"); err != nil || !replaced {
		t.Fatalf("replaced = %v, %v", replaced, err)
	}
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(ctx, conversation.ID)
	if err != nil || loaded.Title != "Generated" || loaded.TitleByUser {
		t.Fatalf("loaded %q by user %v, %v", loaded.Title, loaded.TitleByUser, err)
	}
	if err := store.SetTitle(ctx, conversation.ID, "Mine"); err != nil {
		t.Fatal(err)
	}
	if replaced, err := store.ReplaceTitle(ctx, conversation.ID, "Mine", "Generated"); err != nil || replaced {
		t.Fatalf("replaced the user's title: %v, %v", replaced, err)
	}
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.Load(ctx, conversation.ID)
	if err != nil || loaded.Title != "Mine" || !loaded.TitleByUser {
		t.Fatalf("loaded %q by user %v, %v", loaded.Title, loaded.TitleByUser, err)
	}
	if found, err := store.Search(ctx, "mine"); err != nil || len(found) != 1 {
		t.Fatalf("search %v, %v", found, err)
	}
}

func TestTitleOfAnUnknownConversation(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	if err := store.SetTitle(ctx, "nope", "x"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("SetTitle: %v", err)
	}
	if _, err := store.ReplaceTitle(ctx, "nope", "", "x"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("ReplaceTitle: %v", err)
	}
	_ = store.Close()
	if err := store.SetTitle(ctx, "nope", "x"); err == nil {
		t.Fatal("SetTitle on a closed database")
	}
	if _, err := store.ReplaceTitle(ctx, "nope", "", "x"); err == nil {
		t.Fatal("ReplaceTitle on a closed database")
	}
}

// The conversations saved before the migration have a title the user did
// not choose.
func TestTitleByUserMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kleia.db")
	database, err := open(ctx, path, migrations[:migrationIndex(t, "title by user")])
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
	loaded, err := store.Load(ctx, sample().ID)
	if err != nil || loaded.Title != sample().Title || loaded.TitleByUser {
		t.Fatalf("loaded %q by user %v, %v", loaded.Title, loaded.TitleByUser, err)
	}
}
