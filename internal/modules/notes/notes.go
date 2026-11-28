// Package notes is the notes module: the tools notes.create, notes.read,
// notes.update, notes.search, notes.list and notes.delete, on the user's
// Markdown notes.
//
// The tools depend on the ports.NoteStore port only: where and how the notes
// are kept (one Markdown file per note today, see the notesfs adapter) is
// the composition root's choice.
package notes

import (
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Tool names.
const (
	CreateName = "notes.create"
	ReadName   = "notes.read"
	UpdateName = "notes.update"
	SearchName = "notes.search"
	ListName   = "notes.list"
	DeleteName = "notes.delete"
)

// Defaults are the module's permission levels when no rule of the user
// matches: every tool runs on its own (a tainted conversation still asks for
// every change, the core sees to it), except notes.delete, which cannot be
// undone and asks first.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{
		{Pattern: CreateName, Level: ports.LevelAuto},
		{Pattern: ReadName, Level: ports.LevelAuto},
		{Pattern: UpdateName, Level: ports.LevelAuto},
		{Pattern: SearchName, Level: ports.LevelAuto},
		{Pattern: ListName, Level: ports.LevelAuto},
		{Pattern: DeleteName, Level: ports.LevelConfirm},
	}
}

// Deps are the module's dependencies.
type Deps struct {
	// Store keeps the notes.
	Store ports.NoteStore
	// Changed, if set, is called after every successful write of a note:
	// the interface refreshes its views. It must not block.
	Changed func()
	// Projects tells the project of the conversation a call runs in (ADR
	// 0082): inside a project the tools see only its notes, and a note they
	// create gets it. Nil: no projects, every note is seen.
	Projects ports.ConversationProjects
}

// Handlers returns the module's tools.
func Handlers(d Deps) []command.Handler {
	t := &tools{store: d.Store, changed: d.Changed, projects: d.Projects}
	return []command.Handler{&Create{t}, &Read{t}, &Update{t}, &Search{t}, &List{t}, &Delete{t}}
}

// DeleteResult is Output.Data of notes.delete.
type DeleteResult struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Summary is a note without its body (Output.Data of notes.create and
// notes.update; an item of ListResult).
type Summary struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	// Project is the note's project, for the notes view only: SummaryOf,
	// which the tools use, leaves it empty (the model never sees a
	// project, ADR 0082); ViewOf sets it.
	Project string `json:"project,omitempty"`
}

// Note is a full note (Output.Data of notes.read).
type Note struct {
	Summary
	Body string `json:"body"` // Markdown
}

// ListResult is the structured result of notes.list (Output.Data).
type ListResult struct {
	Notes []Summary `json:"notes"`
}

// Hit is a note matching a search, with an extract of its body.
type Hit struct {
	Summary
	Snippet string `json:"snippet"`
}

// SearchResult is the structured result of notes.search (Output.Data).
type SearchResult struct {
	Hits []Hit `json:"hits"`
}

// SummaryOf is a note without its body, as the tools and the notes view
// return it.
func SummaryOf(n ports.Note) Summary {
	return Summary{ID: n.ID, Title: n.Title, Created: n.Created, Updated: n.Updated}
}

// ViewOf is a note without its body, with its project, as the notes view
// returns it.
func ViewOf(n ports.Note) Summary {
	s := SummaryOf(n)
	s.Project = string(n.Project)
	return s
}

// NoteOf is a full note, as the tools and the notes view return it.
func NoteOf(n ports.Note) Note {
	return Note{Summary: SummaryOf(n), Body: n.Body}
}

// HitOf is a note matching a search, as the tools and the notes view return
// it.
func HitOf(h ports.NoteHit) Hit {
	return Hit{Summary: SummaryOf(h.Note), Snippet: h.Snippet}
}
