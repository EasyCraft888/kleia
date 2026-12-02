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
	directory := t.TempDir()
	database, err := sqlite.Open(ctx, filepath.Join(directory, "kleia.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	date := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	if err := database.CreateProject(ctx, ports.Project{ID: "reno", Name: "Renovation", CreatedAt: date, UpdatedAt: date}); err != nil {
		t.Fatal(err)
	}
	notes := notesfs.New(notesfs.Deps{Dir: filepath.Join(directory, "notes")})
	tasks := todo.NewStore(todo.Deps{Path: filepath.Join(directory, "tasks.md")})
	changed := 0
	service := wails.NewProjectItemsService(wails.ProjectItemsDeps{
		Projects: database, Notes: notes, Tasks: tasks, Memories: database, NotesChanged: func() { changed++ },
	})
	note, _ := notes.Create(ctx, "Plumbing quotes", "", "")
	task, _ := tasks.Add(todo.Draft{Title: "Call the plumber"})
	memoryID, _ := database.SaveMemory(ctx, ports.Memory{Text: "The plumber is Marc", CreatedAt: date})
	empty, err := service.Items(ctx, "reno")
	if err != nil || len(empty.Notes)+len(empty.Tasks)+len(empty.Memories) != 0 {
		t.Fatalf("before = %+v, %v", empty, err)
	}
	if err := service.MoveNote(ctx, note.ID, "reno"); err != nil {
		t.Fatal(err)
	}
	if err := service.MoveTask(ctx, task.ID, "reno"); err != nil {
		t.Fatal(err)
	}
	if err := service.MoveMemory(ctx, string(memoryID), "reno"); err != nil {
		t.Fatal(err)
	}
	items, err := service.Items(ctx, "reno")
	if err != nil || len(items.Notes) != 1 || items.Notes[0].Project != "reno" || len(items.Tasks) != 1 ||
		len(items.Memories) != 1 || items.Memories[0].Project != "reno" || changed != 1 {
		t.Errorf("after = %+v, %v (%d changes)", items, err, changed)
	}
	code := func(err error) errcode.Code { return wails.Classify(err).Code }
	if _, err := service.Items(ctx, "gone"); code(err) != errcode.ProjectNotFound {
		t.Errorf("an unknown project: %v", err)
	}
	for _, testCase := range []struct {
		err  error
		want errcode.Code
	}{
		{service.MoveNote(ctx, note.ID, "gone"), errcode.ProjectNotFound},
		{service.MoveNote(ctx, "nope", ""), errcode.NotesNotFound},
		{service.MoveTask(ctx, "t9", ""), errcode.TasksNotFound},
		{service.MoveMemory(ctx, "99", ""), errcode.MemoryNotFound},
	} {
		if code(testCase.err) != testCase.want {
			t.Errorf("%v, want %s", testCase.err, testCase.want)
		}
	}
	if err := service.MoveTask(ctx, task.ID, ""); err != nil {
		t.Error(err)
	}
}
