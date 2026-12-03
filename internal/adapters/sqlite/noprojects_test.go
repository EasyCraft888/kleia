package sqlite

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// A database of the last version that had projects (13) migrates (ADR
// 0086): its conversations stay, as ordinary conversations with the
// settings of their own; the same memory text in two projects becomes one
// memory, the oldest; the projects, with everything they held, are gone.
func TestNoProjectsMigrationOnExistingBase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kleia.db")
	database, err := open(ctx, path, migrations[:migrationIndex(t, "no projects")])
	if err != nil {
		t.Fatal(err)
	}
	if version, err := schemaVersion(ctx, database); err != nil || version != 13 {
		t.Fatalf("version = %d, %v; want 13", version, err)
	}
	old := &Store{database: database}
	inAcme, inGlobex, plain := sample(), sample(), sample()
	inAcme.ID, inGlobex.ID, plain.ID = "in-acme", "in-globex", "plain"
	inAcme.Title, inGlobex.Title, plain.Title = "Acme kick-off", "Globex audit", "Groceries"
	for _, conversation := range []ports.Conversation{inAcme, inGlobex, plain} {
		if err := old.Save(ctx, conversation); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		// Two projects, with rules, grants, a scope, folders, instructions
		// and a model.
		`INSERT INTO projects (id, name, permissions, contaminated_grants, scope, folders, instructions, provider, model, created_at, updated_at)
		 VALUES ('p-acme', 'Acme', '[{"pattern":"email.send","level":"forbidden"}]', '[{"tool":"files.read"}]', 's-acme', '["/home/u/Acme"]', 'Answer in French.', 'anthropic', 'opus', 1, 1),
		        ('p-globex', 'Globex', '[]', '[]', '', '[]', '', '', '', 2, 2)`,
		// Their conversations, each with settings of its own.
		`INSERT INTO conversation_settings (conversation_id, permissions, contaminated_grants, instructions, scope, project, updated_at)
		 VALUES ('in-acme', '[{"pattern":"files.*","level":"confirm"}]', '[{"tool":"notes.create"}]', 'terse', 's-own', 'p-acme', 1),
		        ('in-globex', '[]', '[]', '', '', 'p-globex', 1),
		        ('plain', '[{"pattern":"files.*","level":"auto"}]', '[]', 'kept', '', '', 1)`,
		// The same text in both projects and outside any, another one in
		// one project only, and a global one.
		`INSERT INTO memories (id, text, created_at, project) VALUES
		 (1, 'Global fact', 10, ''),
		 (2, 'Paul heads finance', 20, 'p-globex'),
		 (3, 'Paul heads finance', 30, 'p-acme'),
		 (4, 'Paul heads finance', 40, ''),
		 (5, 'The Acme deadline is in June', 50, 'p-acme')`,
	} {
		if _, err := database.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	_ = old.Close()

	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	if version, err := schemaVersion(ctx, store.database); err != nil || version != len(migrations) {
		t.Fatalf("version = %d, %v; want %d", version, err, len(migrations))
	}

	// The conversations are all there, listed like any other.
	list, err := store.List(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("conversations = %+v, %v", list, err)
	}
	loaded, err := store.Load(ctx, "in-acme")
	if err != nil || loaded.Title != "Acme kick-off" || len(loaded.Messages) != len(inAcme.Messages) {
		t.Fatalf("conversation = %+v, %v", loaded, err)
	}
	if found, err := store.Search(ctx, "globex"); err != nil || len(found) != 1 || found[0].ID != "in-globex" {
		t.Fatalf("search = %+v, %v", found, err)
	}
	// Their own settings are kept; the project's are not copied into them.
	set, found, err := store.ConversationSettings(ctx, "in-acme")
	want := ports.ConversationSettings{
		Permissions:        []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelConfirm}},
		ContaminatedGrants: []ports.Grant{{Tool: "notes.create"}},
		Instructions:       "terse",
		Scope:              "s-own",
	}
	if err != nil || !found || !reflect.DeepEqual(set, want) {
		t.Fatalf("settings = %+v, %v, %v; want %+v", set, found, err, want)
	}
	if set, found, err := store.ConversationSettings(ctx, "plain"); err != nil || !found || set.Instructions != "kept" {
		t.Fatalf("settings of a conversation of no project = %+v, %v, %v", set, found, err)
	}
	// They are written like any other from now on.
	if err := store.SetConversationSettings(ctx, "in-globex", ports.ConversationSettings{Instructions: "new"}); err != nil {
		t.Fatal(err)
	}

	// The memories are global: one per text, the lowest id of each.
	memories, err := store.ListMemories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[ports.MemoryID]string{}
	for _, memory := range memories {
		got[memory.ID] = memory.Text
	}
	if expected := (map[ports.MemoryID]string{"1": "Global fact", "2": "Paul heads finance", "5": "The Acme deadline is in June"}); !reflect.DeepEqual(got, expected) {
		t.Fatalf("memories = %v, want %v", got, expected)
	}
	// The full-text index follows: one hit, and the merged rows are gone
	// from it.
	if hits, err := store.SearchMemories(ctx, "finance", 10); err != nil || len(hits) != 1 || hits[0].ID != "2" || !hits[0].CreatedAt.Equal(time.Unix(0, 20)) {
		t.Fatalf("search = %+v, %v", hits, err)
	}
	if hits, err := store.SearchMemories(ctx, "deadline", 10); err != nil || len(hits) != 1 || hits[0].ID != "5" {
		t.Fatalf("search = %+v, %v", hits, err)
	}
	// The text is unique again: saving it keeps the one memory.
	if id, err := store.SaveMemory(ctx, ports.Memory{Text: "Paul heads finance", CreatedAt: time.Unix(0, 99)}); err != nil || id != "2" {
		t.Fatalf("save = %q, %v", id, err)
	}

	// Nothing of the projects is left in the schema.
	for name, query := range map[string]string{
		"the projects table":         `SELECT COUNT(*) FROM sqlite_master WHERE name = 'projects'`,
		"the index on the link":      `SELECT COUNT(*) FROM sqlite_master WHERE name = 'conversation_settings_project'`,
		"the link of a conversation": `SELECT COUNT(*) FROM pragma_table_info('conversation_settings') WHERE name = 'project'`,
		"the project of a memory":    `SELECT COUNT(*) FROM pragma_table_info('memories') WHERE name = 'project'`,
	} {
		var count int
		if err := store.database.QueryRowContext(ctx, query).Scan(&count); err != nil || count != 0 {
			t.Errorf("%s is still there: %d, %v", name, count, err)
		}
	}
}

// A fresh database replays the whole chain, projects created then
// removed, and ends without them.
func TestFreshDatabaseHasNoProjects(t *testing.T) {
	ctx := context.Background()
	store, _ := openTest(t)
	if version, err := schemaVersion(ctx, store.database); err != nil || version != len(migrations) || len(migrations) < 14 {
		t.Fatalf("version = %d of %d, %v; want every migration, the 14th included", version, len(migrations), err)
	}
	var count int
	if err := store.database.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'projects'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("projects table: %d, %v", count, err)
	}
	// The memories of a fresh database are unique by their text.
	first, err := store.SaveMemory(ctx, ports.Memory{Text: "Paul heads finance", CreatedAt: time.Unix(0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if again, err := store.SaveMemory(ctx, ports.Memory{Text: "Paul heads finance", CreatedAt: time.Unix(0, 2)}); err != nil || again != first {
		t.Fatalf("saved twice: %q then %q, %v", first, again, err)
	}
}
