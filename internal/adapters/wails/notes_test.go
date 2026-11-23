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
	s := wails.NewNotesService(notesfs.New(notesfs.Deps{Dir: t.TempDir()}), func() { changes++ })
	if _, err := s.Search(" "); sentCode(t, err) != "notes.invalid" {
		t.Fatalf("Search: %v", err)
	}
	body := "x"
	if _, err := s.Update("n1", nil, &body, "yesterday"); sentCode(t, err) != "notes.invalid" {
		t.Fatalf("Update with a bad base: %v", err)
	}
	if _, err := s.Update("n1", nil, &body, "2026-11-22T09:30:00Z"); sentCode(t, err) != "notes.not_found" {
		t.Fatalf("Update: %v", err)
	}
	if err := s.Delete("n1"); sentCode(t, err) != "notes.not_found" {
		t.Fatalf("Delete: %v", err)
	}
	if changes != 0 {
		t.Fatalf("%d changes, want 0", changes)
	}
}

func TestNotesServiceDelete(t *testing.T) {
	changes := 0
	s := wails.NewNotesService(notesfs.New(notesfs.Deps{Dir: t.TempDir()}), func() { changes++ })
	n, err := s.Create("Gone", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(n.ID); err != nil {
		t.Fatal(err)
	}
	if all, err := s.List(); err != nil || len(all) != 0 || changes != 2 {
		t.Fatalf("after delete: %v, %v, %d changes", all, err, changes)
	}
}

// An unreadable notes folder stays internal: its text never reaches the
// interface.
func TestNotesServiceUnexpectedError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), notesfs.FolderName)
	if err := os.WriteFile(dir, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := wails.NewNotesService(notesfs.New(notesfs.Deps{Dir: dir}), nil)
	if _, err := s.List(); sentCode(t, err) != "internal" {
		t.Fatalf("List: %v", err)
	}
	if _, err := s.Search("x"); sentCode(t, err) != "internal" {
		t.Fatalf("Search: %v", err)
	}
	if _, err := s.Create("x", ""); sentCode(t, err) != "internal" {
		t.Fatalf("Create: %v", err)
	}
}
