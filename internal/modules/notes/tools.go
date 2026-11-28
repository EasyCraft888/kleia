package notes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/ports"
)

// Default and maximum number of results of notes.search and notes.list.
const (
	defaultLimit = 20
	maxLimit     = 100
)

const idProperty = `"id": {"type": "string", "minLength": 1, "description": "Id of the note, as notes.list or notes.search returns it."}`

const createSchema = `{
  "type": "object",
  "required": ["title"],
  "properties": {
    "title": {"type": "string", "minLength": 1, "pattern": "^[^\\r\\n]*$", "description": "Title of the note, on one line."},
    "content": {"type": "string", "description": "Body of the note, in Markdown."}
  },
  "additionalProperties": false
}`

const readSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {` + idProperty + `},
  "additionalProperties": false
}`

const updateSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {
    ` + idProperty + `,
    "title": {"type": "string", "minLength": 1, "pattern": "^[^\\r\\n]*$", "description": "New title, on one line."},
    "content": {"type": "string", "description": "New body, in Markdown: replaces the whole body. Not with append."},
    "append": {"type": "string", "minLength": 1, "description": "Markdown paragraph added at the end of the body. Not with content."}
  },
  "additionalProperties": false
}`

const searchSchema = `{
  "type": "object",
  "required": ["query"],
  "properties": {
    "query": {"type": "string", "minLength": 1, "description": "Text to look for in the titles and bodies, whatever its case."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 100, "default": 20, "description": "Maximum number of results (default 20)."}
  },
  "additionalProperties": false
}`

const listSchema = `{
  "type": "object",
  "properties": {
    "limit": {"type": "integer", "minimum": 1, "maximum": 100, "default": 20, "description": "Maximum number of notes (default 20)."}
  },
  "additionalProperties": false
}`

func spec(name, description, schema string) command.Spec {
	return command.Spec{Name: name, Description: description, InputSchema: json.RawMessage(schema)}
}

var (
	readOnly = command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
	changes  = command.Effects{Impact: command.SideEffect, Output: command.Trusted}
)

// tools is what the tools share: the store, the change notification and
// the projects' lookup.
type tools struct {
	store    ports.NoteStore
	changed  func()
	projects ports.ConversationProjects
}

// within is the filter of the notes a call sees (ADR 0082).
func (t *tools) within(ctx context.Context, name string) (ports.ProjectFilter, error) {
	f, err := project.Items(ctx, t.projects)
	if err != nil {
		return f, fmt.Errorf("%s: %w", name, err)
	}
	return f, nil
}

func (t *tools) written() {
	if t.changed != nil {
		t.changed()
	}
}

// Create is the notes.create tool.
type Create struct{ *tools }

// Spec implements command.Handler.
func (c *Create) Spec() command.Spec {
	return spec(CreateName, "Create a Markdown note in the user's notes. Returns its id.", createSchema)
}

// Effects implements command.Handler.
func (c *Create) Effects() command.Effects { return changes }

// Run implements command.Handler.
func (c *Create) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if err := decode(ctx, CreateName, args, &in); err != nil {
		return command.Output{}, err
	}
	within, err := c.within(ctx, CreateName)
	if err != nil {
		return command.Output{}, err
	}
	n, err := c.store.Create(ctx, in.Title, in.Content, project.Of(within))
	if err != nil {
		return command.Output{}, failure(CreateName, err)
	}
	c.written()
	return output(SummaryOf(n), "Created note "+n.ID+": "+n.Title+".")
}

// Read is the notes.read tool.
type Read struct{ *tools }

// Spec implements command.Handler.
func (r *Read) Spec() command.Spec {
	return spec(ReadName, "Read a note: its title, its dates and its Markdown body.", readSchema)
}

// Effects implements command.Handler.
func (r *Read) Effects() command.Effects { return readOnly }

// Run implements command.Handler.
func (r *Read) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := decode(ctx, ReadName, args, &in); err != nil {
		return command.Output{}, err
	}
	within, err := r.within(ctx, ReadName)
	if err != nil {
		return command.Output{}, err
	}
	n, err := r.store.Get(ctx, in.ID)
	if err == nil && !within.Admits(n.Project) {
		err = fmt.Errorf("%w %s", ports.ErrNoteNotFound, in.ID)
	}
	if err != nil {
		return command.Output{}, failure(ReadName, err)
	}
	text := fmt.Sprintf("Note %s %q (updated %s):\n\n%s", n.ID, n.Title, stamp(n.Updated), n.Body)
	return output(NoteOf(n), text)
}

// Update is the notes.update tool.
type Update struct{ *tools }

// Spec implements command.Handler.
func (u *Update) Spec() command.Spec {
	return spec(UpdateName, "Edit a note: give its id and a new title, and either content (replaces the body) "+
		"or append (adds a paragraph at the end), not both.", updateSchema)
}

// Effects implements command.Handler.
func (u *Update) Effects() command.Effects { return changes }

// Run implements command.Handler.
func (u *Update) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		ID      string  `json:"id"`
		Title   *string `json:"title"`
		Content *string `json:"content"`
		Append  *string `json:"append"`
	}
	if err := decode(ctx, UpdateName, args, &in); err != nil {
		return command.Output{}, err
	}
	if in.Content != nil && in.Append != nil {
		return command.Output{}, fmt.Errorf("%s: give content or append, not both: %w", UpdateName, command.ErrInvalidArgs)
	}
	within, err := u.within(ctx, UpdateName)
	if err != nil {
		return command.Output{}, err
	}
	n, err := u.store.Update(ctx, in.ID, ports.NoteUpdate{Title: in.Title, Body: in.Content, Append: in.Append, Within: &within})
	if err != nil {
		return command.Output{}, failure(UpdateName, err)
	}
	u.written()
	return output(SummaryOf(n), "Updated note "+n.ID+": "+n.Title+".")
}

// Search is the notes.search tool.
type Search struct{ *tools }

// Spec implements command.Handler.
func (s *Search) Spec() command.Spec {
	return spec(SearchName, "Search the user's notes for a text, in the titles and bodies, whatever its case. "+
		"One line per note: id, title and an extract.", searchSchema)
}

// Effects implements command.Handler.
func (s *Search) Effects() command.Effects { return readOnly }

// Run implements command.Handler.
func (s *Search) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	in := struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}{Limit: defaultLimit}
	if err := decode(ctx, SearchName, args, &in); err != nil {
		return command.Output{}, err
	}
	within, err := s.within(ctx, SearchName)
	if err != nil {
		return command.Output{}, err
	}
	found, err := s.store.Search(ctx, in.Query, within)
	if err != nil {
		return command.Output{}, failure(SearchName, err)
	}
	found = found[:min(len(found), limit(in.Limit))]
	res := SearchResult{Hits: make([]Hit, 0, len(found))}
	lines := make([]string, 0, len(found))
	for _, h := range found {
		res.Hits = append(res.Hits, HitOf(h))
		lines = append(lines, h.Note.ID+" "+h.Note.Title+": "+h.Snippet)
	}
	text := strings.Join(lines, "\n")
	if len(lines) == 0 {
		text = fmt.Sprintf("No note matches %q.", in.Query)
	}
	return output(res, text)
}

// List is the notes.list tool.
type List struct{ *tools }

// Spec implements command.Handler.
func (l *List) Spec() command.Spec {
	return spec(ListName, "List the user's notes, the most recently updated first. "+
		"One line per note: id, update date and title.", listSchema)
}

// Effects implements command.Handler.
func (l *List) Effects() command.Effects { return readOnly }

// Run implements command.Handler.
func (l *List) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	in := struct {
		Limit int `json:"limit"`
	}{Limit: defaultLimit}
	if err := decode(ctx, ListName, args, &in); err != nil {
		return command.Output{}, err
	}
	within, err := l.within(ctx, ListName)
	if err != nil {
		return command.Output{}, err
	}
	all, err := l.store.List(ctx, within)
	if err != nil {
		return command.Output{}, failure(ListName, err)
	}
	all = all[:min(len(all), limit(in.Limit))]
	res := ListResult{Notes: make([]Summary, 0, len(all))}
	lines := make([]string, 0, len(all))
	for _, n := range all {
		res.Notes = append(res.Notes, SummaryOf(n))
		lines = append(lines, n.ID+" "+stamp(n.Updated)+" "+n.Title)
	}
	text := strings.Join(lines, "\n")
	if len(lines) == 0 {
		text = "No notes."
	}
	return output(res, text)
}

// decode reads the arguments of a call.
func decode(ctx context.Context, name string, args json.RawMessage, in any) error {
	if err := json.Unmarshal(args, in); err != nil {
		return fmt.Errorf("%s: %w", name, command.ErrInvalidArgs)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// failure is the error of a call the store refused: an invalid change is
// an invalid argument, an unknown id tells how to find the ids.
func failure(name string, err error) error {
	switch {
	case errors.Is(err, ports.ErrNoteInvalid):
		return fmt.Errorf("%s: %w: %w", name, err, command.ErrInvalidArgs)
	case errors.Is(err, ports.ErrNoteNotFound):
		return fmt.Errorf("%s: %w; call notes.list or notes.search to find the ids", name, err)
	default:
		return fmt.Errorf("%s: %w", name, err)
	}
}

// Delete is the notes.delete tool.
type Delete struct{ *tools }

// Spec implements command.Handler.
func (d *Delete) Spec() command.Spec {
	return spec(DeleteName, "Delete a note for good: its file is removed and cannot be recovered.", readSchema)
}

// Effects implements command.Handler.
func (d *Delete) Effects() command.Effects { return changes }

// Run implements command.Handler.
func (d *Delete) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := decode(ctx, DeleteName, args, &in); err != nil {
		return command.Output{}, err
	}
	within, err := d.within(ctx, DeleteName)
	if err != nil {
		return command.Output{}, err
	}
	n, err := d.store.Delete(ctx, in.ID, within)
	if err != nil {
		return command.Output{}, failure(DeleteName, err)
	}
	d.written()
	return output(DeleteResult{ID: n.ID, Title: n.Title}, fmt.Sprintf("Deleted note %s %q.", n.ID, n.Title))
}

func limit(n int) int {
	if n < 1 || n > maxLimit {
		return defaultLimit
	}
	return n
}

func stamp(t time.Time) string { return t.Format(time.RFC3339) }

func output(data any, text string) (command.Output, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return command.Output{}, fmt.Errorf("notes: %w", err)
	}
	return command.Output{Text: text, Data: raw}, nil
}
