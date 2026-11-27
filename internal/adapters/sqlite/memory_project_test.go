package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func TestMemoriesOfProjects(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	save := func(text string, p ports.ProjectID, at time.Time) ports.MemoryID {
		t.Helper()
		id, err := s.SaveMemory(ctx, ports.Memory{Text: text, CreatedAt: at, Project: p})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	none := save("The plumber is Marc", "", at)
	reno := save("The plumber is Marc", "reno", at.Add(time.Minute))
	again := save("The plumber is Marc", "reno", at.Add(time.Hour))
	if none == reno || reno != again {
		t.Errorf("the same fact in two projects: %s, %s, then %s", none, reno, again)
	}
	only, err := s.ListMemories(ctx, ports.ProjectFilter{Project: "reno"})
	if err != nil || len(only) != 1 || only[0].ID != reno || only[0].Project != "reno" {
		t.Errorf("reno = %+v, %v", only, err)
	}
	found, err := s.SearchMemories(ctx, "plumber", 5, ports.ProjectFilter{})
	if err != nil || len(found) != 1 || found[0].ID != none {
		t.Errorf("no project = %+v, %v", found, err)
	}
	// Moving into a project that holds the same text keeps it once.
	if err := s.MoveMemory(ctx, none, "reno"); err != nil {
		t.Fatal(err)
	}
	all, err := s.ListMemories(ctx, ports.AnyProject)
	if err != nil || len(all) != 1 || all[0].ID != none || all[0].Project != "reno" {
		t.Errorf("after the move = %+v, %v", all, err)
	}
	if found, _ := s.SearchMemories(ctx, "marc", 5, ports.AnyProject); len(found) != 1 {
		t.Errorf("the full-text index after the move: %+v", found)
	}
	for _, id := range []ports.MemoryID{"x", reno} {
		if err := s.MoveMemory(ctx, id, ""); !errors.Is(err, ports.ErrMemoryNotFound) {
			t.Errorf("move %s: %v", id, err)
		}
	}
}

func TestMemoryMigrationKeepsTheMemories(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "kleia.db")
	before, err := open(ctx, path, migrations[:12])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := before.ExecContext(ctx, `INSERT INTO memories (id, text, created_at) VALUES (7, 'Claire lives in Lyon', 1), (9, 'Paul runs the finance team', 2)`); err != nil {
		t.Fatal(err)
	}
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	found, err := s.SearchMemories(ctx, "lyon", 5, ports.AnyProject)
	if err != nil || len(found) != 1 || found[0].ID != "7" || found[0].Project != "" {
		t.Errorf("found = %+v, %v", found, err)
	}
	list, _ := s.ListMemories(ctx, ports.ProjectFilter{})
	if got := memoryTexts(list); !slices.Equal(got, []string{"Paul runs the finance team", "Claire lives in Lyon"}) {
		t.Errorf("list = %q", got)
	}
	if err := s.DeleteMemory(ctx, "9"); err != nil {
		t.Fatal(err)
	}
	if found, _ := s.SearchMemories(ctx, "finance", 5, ports.AnyProject); len(found) != 0 {
		t.Errorf("the full-text index kept a deleted memory: %+v", found)
	}
}
