package wails_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/notesfs"
	"github.com/easycraft/kleia/internal/adapters/wails"
)

func TestNotesServiceRefusals(t *testing.T) {
	changes := 0
	service := wails.NewNotesService(notesfs.New(notesfs.Deps{Dir: t.TempDir()}), func() { changes++ })
	if _, err := service.Search(" "); sentCode(t, err) != "notes.invalid" {
		t.Fatalf("Search: %v", err)
	}
	body := "x"
	if _, err := service.Update("n1", nil, &body, "yesterday"); sentCode(t, err) != "notes.invalid" {
		t.Fatalf("Update with a bad base: %v", err)
	}
	if _, err := service.Update("n1", nil, &body, "2026-11-22T09:30:00Z"); sentCode(t, err) != "notes.not_found" {
		t.Fatalf("Update: %v", err)
	}
	if err := service.Delete("n1"); sentCode(t, err) != "notes.not_found" {
		t.Fatalf("Delete: %v", err)
	}
	if changes != 0 {
		t.Fatalf("%d changes, want 0", changes)
	}
}

func TestNotesServiceDelete(t *testing.T) {
	changes := 0
	service := wails.NewNotesService(notesfs.New(notesfs.Deps{Dir: t.TempDir()}), func() { changes++ })
	note, err := service.Create("Gone", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(note.ID); err != nil {
		t.Fatal(err)
	}
	if all, err := service.List(); err != nil || len(all) != 0 || changes != 2 {
		t.Fatalf("after delete: %v, %v, %d changes", all, err, changes)
	}
}

// An unreadable notes folder stays internal: its text never reaches the
// interface.
func TestNotesServiceUnexpectedError(t *testing.T) {
	directory := filepath.Join(t.TempDir(), notesfs.FolderName)
	if err := os.WriteFile(directory, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := wails.NewNotesService(notesfs.New(notesfs.Deps{Dir: directory}), nil)
	if _, err := service.List(); sentCode(t, err) != "internal" {
		t.Fatalf("List: %v", err)
	}
	if _, err := service.Search("x"); sentCode(t, err) != "internal" {
		t.Fatalf("Search: %v", err)
	}
	if _, err := service.Create("x", ""); sentCode(t, err) != "internal" {
		t.Fatalf("Create: %v", err)
	}
}
