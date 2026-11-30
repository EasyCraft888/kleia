package notesfs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestNotesOfProjects(t *testing.T) {
	store, directory := newStore(t)
	ctx := context.Background()
	renovation, err := store.Create(ctx, "Plumbing quotes", "Marc", "reno")
	if err != nil {
		t.Fatal(err)
	}
	loose, err := store.Create(ctx, "Pasta recipes", "Marc", "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(directory, "plumbing-quotes.md"))
	if err != nil || !strings.Contains(string(data), "\nproject: reno\n") {
		t.Errorf("file = %s, %v", data, err)
	}
	if got, _ := store.Get(ctx, renovation.ID); got.Project != "reno" {
		t.Errorf("read back: %+v", got)
	}
	only := ports.ProjectFilter{Project: "reno"}
	if list, _ := store.List(ctx, only); len(list) != 1 || list[0].ID != renovation.ID {
		t.Errorf("list = %+v", list)
	}
	if hits, _ := store.Search(ctx, "marc", ports.ProjectFilter{}); len(hits) != 1 || hits[0].Note.ID != loose.ID {
		t.Errorf("search = %+v", hits)
	}
	// Another project's note is not found inside a project.
	title := "Changed"
	if _, err := store.Update(ctx, loose.ID, ports.NoteUpdate{Title: &title, Within: &only}); !errors.Is(err, ports.ErrNoteNotFound) {
		t.Errorf("update: %v", err)
	}
	if _, err := store.Delete(ctx, loose.ID, only); !errors.Is(err, ports.ErrNoteNotFound) {
		t.Errorf("delete: %v", err)
	}
	// The user moves a note out of its project: the key leaves the file.
	none := ports.ProjectID("")
	moved, err := store.Update(ctx, renovation.ID, ports.NoteUpdate{Project: &none})
	if err != nil || moved.Project != "" || moved.Title != "Plumbing quotes" {
		t.Fatalf("move = %+v, %v", moved, err)
	}
	data, _ = os.ReadFile(filepath.Join(directory, "plumbing-quotes.md"))
	if strings.Contains(string(data), "project:") {
		t.Errorf("file = %s", data)
	}
}
