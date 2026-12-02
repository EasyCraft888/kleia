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
func (service *NotesService) List() ([]notes.Summary, error) {
	all, err := service.store.List(context.Background(), ports.AnyProject)
	if err != nil {
		return nil, fail(notesError(err, ""))
	}
	out := make([]notes.Summary, 0, len(all))
	for _, note := range all {
		out = append(out, notes.ViewOf(note))
	}
	return out, nil
}

// Search returns the notes whose title or body contains the query, whatever
// its case. An empty query is refused with notes.invalid.
func (service *NotesService) Search(query string) ([]notes.Hit, error) {
	found, err := service.store.Search(context.Background(), query, ports.AnyProject)
	if err != nil {
		return nil, fail(notesError(err, ""))
	}
	out := make([]notes.Hit, 0, len(found))
	for _, match := range found {
		hit := notes.HitOf(match)
		hit.Project = string(match.Note.Project)
		out = append(out, hit)
	}
	return out, nil
}

// Get returns a note. An unknown id is refused with notes.not_found.
func (service *NotesService) Get(id string) (notes.Note, error) {
	note, err := service.store.Get(context.Background(), id)
	if err != nil {
		return notes.Note{}, fail(notesError(err, id))
	}
	return notes.NoteOf(note), nil
}

// Create adds a note. An empty title is refused with notes.invalid.
func (service *NotesService) Create(title, body string) (notes.Note, error) {
	note, err := service.store.Create(context.Background(), title, body, "")
	if err != nil {
		return notes.Note{}, fail(notesError(err, ""))
	}
	service.written()
	return notes.NoteOf(note), nil
}

// Update saves the title and body the editor sets (nil keeps them). base is
// the updated date of the note the editor loaded (RFC 3339): when the note
// changed since, the save is refused with notes.conflict and nothing is
// written.
func (service *NotesService) Update(id string, title, body *string, base string) (notes.Note, error) {
	updatedAt, err := time.Parse(time.RFC3339, base)
	if err != nil {
		return notes.Note{}, fail(errcode.Wrap(errcode.NotesInvalid, fmt.Errorf("base %q: %w", base, err)))
	}
	note, err := service.store.Update(context.Background(), id, ports.NoteUpdate{Title: title, Body: body, IfUpdated: &updatedAt})
	if err != nil {
		return notes.Note{}, fail(notesError(err, id))
	}
	service.written()
	return notes.NoteOf(note), nil
}

// Delete removes a note for good. An unknown id is refused with
// notes.not_found.
func (service *NotesService) Delete(id string) error {
	if _, err := service.store.Delete(context.Background(), id, ports.AnyProject); err != nil {
		return fail(notesError(err, id))
	}
	service.written()
	return nil
}

func (service *NotesService) written() {
	if service.changed != nil {
		service.changed()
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
