package wails

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/ports"
)

// NotesChangedEvent tells the frontend that a note changed, through the
// notes view or a tool of the assistant: every notes view reloads.
const NotesChangedEvent = "notes:changed"

// NotesService is the notes view of the interface, on the store the tools of
// the notes module share. Opening, creating or saving a note is a direct
// action of the user: no agent, no security core, no journal.
type NotesService struct {
	store   ports.NoteStore
	changed func()
}

// NewNotesService creates the service on the notes store; changed, if set,
// is called after every successful write, as the tools call
// notes.Deps.Changed.
func NewNotesService(store ports.NoteStore, changed func()) *NotesService {
	return &NotesService{store: store, changed: changed}
}

// List returns every note without its body, with its project (ADR 0082),
// the most recently updated first.
func (s *NotesService) List() ([]notes.Summary, error) {
	all, err := s.store.List(context.Background(), ports.AnyProject)
	if err != nil {
		return nil, fail(notesError(err, ""))
	}
	out := make([]notes.Summary, 0, len(all))
	for _, n := range all {
		out = append(out, notes.ViewOf(n))
	}
	return out, nil
}

// Search returns the notes whose title or body contains the query, whatever
// its case. An empty query is refused with notes.invalid.
func (s *NotesService) Search(query string) ([]notes.Hit, error) {
	found, err := s.store.Search(context.Background(), query, ports.AnyProject)
	if err != nil {
		return nil, fail(notesError(err, ""))
	}
	out := make([]notes.Hit, 0, len(found))
	for _, h := range found {
		hit := notes.HitOf(h)
		hit.Project = string(h.Note.Project)
		out = append(out, hit)
	}
	return out, nil
}

// Get returns a note. An unknown id is refused with notes.not_found.
func (s *NotesService) Get(id string) (notes.Note, error) {
	n, err := s.store.Get(context.Background(), id)
	if err != nil {
		return notes.Note{}, fail(notesError(err, id))
	}
	return notes.NoteOf(n), nil
}

// Create adds a note. An empty title is refused with notes.invalid.
func (s *NotesService) Create(title, body string) (notes.Note, error) {
	n, err := s.store.Create(context.Background(), title, body, "")
	if err != nil {
		return notes.Note{}, fail(notesError(err, ""))
	}
	s.written()
	return notes.NoteOf(n), nil
}

// Update saves the title and body the editor sets (nil keeps them). base is
// the updated date of the note the editor loaded (RFC 3339): when the note
// changed since, the save is refused with notes.conflict and nothing is
// written.
func (s *NotesService) Update(id string, title, body *string, base string) (notes.Note, error) {
	at, err := time.Parse(time.RFC3339, base)
	if err != nil {
		return notes.Note{}, fail(errcode.Wrap(errcode.NotesInvalid, fmt.Errorf("base %q: %w", base, err)))
	}
	n, err := s.store.Update(context.Background(), id, ports.NoteUpdate{Title: title, Body: body, IfUpdated: &at})
	if err != nil {
		return notes.Note{}, fail(notesError(err, id))
	}
	s.written()
	return notes.NoteOf(n), nil
}

// Delete removes a note for good. An unknown id is refused with
// notes.not_found.
func (s *NotesService) Delete(id string) error {
	if _, err := s.store.Delete(context.Background(), id, ports.AnyProject); err != nil {
		return fail(notesError(err, id))
	}
	s.written()
	return nil
}

func (s *NotesService) written() {
	if s.changed != nil {
		s.changed()
	}
}

// notesError gives a refused call its code; any other error (an unreadable
// notes folder…) stays internal.
func notesError(err error, id string) error {
	switch {
	case errors.Is(err, ports.ErrNoteNotFound):
		return errcode.Wrap(errcode.NotesNotFound, err, "id", id)
	case errors.Is(err, ports.ErrNoteConflict):
		return errcode.Wrap(errcode.NotesConflict, err, "id", id)
	case errors.Is(err, ports.ErrNoteInvalid):
		return errcode.Wrap(errcode.NotesInvalid, err)
	}
	return err
}
