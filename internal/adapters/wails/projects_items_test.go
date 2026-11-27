package wails_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/notesfs"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/todo"
	"github.com/easycraft/kleia/internal/ports"
)

func TestProjectItemsService(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sqlite.Open(ctx, filepath.Join(dir, "kleia.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	if err := db.CreateProject(ctx, ports.Project{ID: "reno", Name: "Renovation", CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	notes := notesfs.New(notesfs.Deps{Dir: filepath.Join(dir, "notes")})
	tasks := todo.NewStore(todo.Deps{Path: filepath.Join(dir, "tasks.md")})
	changed := 0
	s := wails.NewProjectItemsService(wails.ProjectItemsDeps{
		Projects: db, Notes: notes, Tasks: tasks, Memories: db, NotesChanged: func() { changed++ },
	})
	n, _ := notes.Create(ctx, "Plumbing quotes", "", "")
	task, _ := tasks.Add(todo.Draft{Title: "Call the plumber"})
	mem, _ := db.SaveMemory(ctx, ports.Memory{Text: "The plumber is Marc", CreatedAt: at})
	empty, err := s.Items(ctx, "reno")
	if err != nil || len(empty.Notes)+len(empty.Tasks)+len(empty.Memories) != 0 {
		t.Fatalf("before = %+v, %v", empty, err)
	}
	if err := s.MoveNote(ctx, n.ID, "reno"); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveTask(ctx, task.ID, "reno"); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveMemory(ctx, string(mem), "reno"); err != nil {
		t.Fatal(err)
	}
	items, err := s.Items(ctx, "reno")
	if err != nil || len(items.Notes) != 1 || items.Notes[0].Project != "reno" || len(items.Tasks) != 1 ||
		len(items.Memories) != 1 || items.Memories[0].Project != "reno" || changed != 1 {
		t.Errorf("after = %+v, %v (%d changes)", items, err, changed)
	}
	code := func(err error) errcode.Code { return wails.Classify(err).Code }
	if _, err := s.Items(ctx, "gone"); code(err) != errcode.ProjectNotFound {
		t.Errorf("an unknown project: %v", err)
	}
	for _, tc := range []struct {
		err  error
		want errcode.Code
	}{
		{s.MoveNote(ctx, n.ID, "gone"), errcode.ProjectNotFound},
		{s.MoveNote(ctx, "nope", ""), errcode.NotesNotFound},
		{s.MoveTask(ctx, "t9", ""), errcode.TasksNotFound},
		{s.MoveMemory(ctx, "99", ""), errcode.MemoryNotFound},
	} {
		if code(tc.err) != tc.want {
			t.Errorf("%v, want %s", tc.err, tc.want)
		}
	}
	if err := s.MoveTask(ctx, task.ID, ""); err != nil {
		t.Error(err)
	}
}
