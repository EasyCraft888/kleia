package ports

import (
	"context"
	"errors"
	"time"
)

// NoteStore is the port of the user's notes (E8-6): Kleia's own Markdown
// notes, kept locally by the first adapter (one file per note). Another
// store (an encrypted one, a notes app of the system) is another adapter of
// the same port; the tools of the notes module do not change.
//
// An unknown id is an error wrapping ErrNoteNotFound, an invalid title or
// update one wrapping ErrNoteInvalid, an update whose IfUpdated is stale one
// wrapping ErrNoteConflict.
type NoteStore interface {
	// Create adds a note, attached to project ("" for none), and returns it
	// with its new id.
	Create(ctx context.Context, title, body string, project ProjectID) (Note, error)
	// Get returns a note.
	Get(ctx context.Context, id string) (Note, error)
	// Update applies a change to a note and returns it as it now is.
	Update(ctx context.Context, id string, change NoteUpdate) (Note, error)
	// List returns the notes the filter admits, the most recently updated
	// first.
	List(ctx context.Context, filter ProjectFilter) ([]Note, error)
	// Search returns the notes the filter admits whose title or body
	// contains the query, whatever its case: the title matches first, then
	// the most recently updated.
	Search(ctx context.Context, query string, filter ProjectFilter) ([]NoteHit, error)
	// Delete removes a note for good and returns it as it was. A note the
	// filter does not admit is not found.
	Delete(ctx context.Context, id string, within ProjectFilter) (Note, error)
}

// Note is one note: a title on one line and a Markdown body.
type Note struct {
	ID      string // short, stable, URL-safe; never reused
	Title   string
	Body    string // Markdown, as stored
	Created time.Time
	Updated time.Time
	// Project is the project the note is attached to, "" for none (ADR
	// 0082). Only the user changes it; the tools never show it.
	Project ProjectID
}

// NoteUpdate is a change of a note: the fields set change. Body replaces the
// body, Append adds a paragraph at its end; they cannot be set together.
// Project, set, attaches the note to another project ("" for none).
//
// Within, if set, makes a note it does not admit not found: a tool inside
// a project cannot change another project's note (ADR 0082).
//
// IfUpdated, if set, makes the change conditional: it applies only when the
// note's Updated is still that date (the one an editor loaded), checked and
// written in one step; otherwise nothing is written (ErrNoteConflict). Every
// write gives the note a later Updated than the one it had, so a date names
// one version of the note.
type NoteUpdate struct {
	Title     *string
	Body      *string
	Append    *string
	Project   *ProjectID
	IfUpdated *time.Time
	Within    *ProjectFilter
}

// NoteHit is a note matching a search, with an extract of its body around
// the first match (the start of the body when only the title matches).
type NoteHit struct {
	Note    Note
	Snippet string
}

var (
	// ErrNoteNotFound refuses an id no note has.
	ErrNoteNotFound = errors.New("no note has the id")
	// ErrNoteInvalid refuses an invalid title or update.
	ErrNoteInvalid = errors.New("invalid note")
	// ErrNoteConflict refuses a conditional update of a note that changed
	// since the version it was based on.
	ErrNoteConflict = errors.New("the note changed since it was loaded")
)
