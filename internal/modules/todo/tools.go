package todo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/ports"
)

// List filters.
const (
	StatusOpen = "open"
	StatusDone = "done"
	StatusAll  = "all"
)

const addSchema = `{
  "type": "object",
  "required": ["title"],
  "properties": {
    "title": {"type": "string", "minLength": 1, "pattern": "^[^\\r\\n]*$", "description": "What to do, on one line."},
    "due": {"type": "string", "format": "date", "description": "Due date, YYYY-MM-DD. Omit it when the task has none."},
    "priority": {"type": "string", "enum": ["low", "normal", "high"], "default": "normal", "description": "Priority (default normal)."}
  },
  "additionalProperties": false
}`

const listSchema = `{
  "type": "object",
  "properties": {
    "status": {"type": "string", "enum": ["open", "done", "all"], "default": "open", "description": "Which tasks: open (default), done, or all."}
  },
  "additionalProperties": false
}`

const updateSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "string", "minLength": 1, "description": "Id of the task (t1, t2…), as tasks.list returns it."},
    "title": {"type": "string", "minLength": 1, "pattern": "^[^\\r\\n]*$", "description": "New title, on one line."},
    "due": {"type": "string", "pattern": "^([0-9]{4}-[0-9]{2}-[0-9]{2})?$", "description": "New due date, YYYY-MM-DD; an empty string removes the due date."},
    "priority": {"type": "string", "enum": ["low", "normal", "high"], "description": "New priority."}
  },
  "additionalProperties": false
}`

const completeSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "string", "minLength": 1, "description": "Id of the task (t1, t2…), as tasks.list returns it."},
    "done": {"type": "boolean", "default": true, "description": "true (default) marks the task done; false reopens it."}
  },
  "additionalProperties": false
}`

const deleteSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "string", "minLength": 1, "description": "Id of the task (t1, t2…), as tasks.list returns it."}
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

// Add is the tasks.add tool.
type Add struct{ store *Store }

// Spec implements command.Handler.
func (a *Add) Spec() command.Spec {
	return spec(AddName, "Add a task to the user's task list, with an optional due date and priority. "+
		"Returns the new task and its id.", addSchema)
}

// Effects implements command.Handler.
func (a *Add) Effects() command.Effects { return changes }

// Run implements command.Handler.
func (a *Add) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Title    string `json:"title"`
		Due      string `json:"due"`
		Priority string `json:"priority"`
	}
	if err := decode(ctx, AddName, args, &in); err != nil {
		return command.Output{}, err
	}
	within, err := a.store.within(ctx, AddName)
	if err != nil {
		return command.Output{}, err
	}
	t, err := a.store.Add(Draft{Title: in.Title, Due: in.Due, Priority: in.Priority, Project: project.Of(within)})
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", AddName, err)
	}
	return output(hidden(t), "Added "+describe(t)+".")
}

// List is the tasks.list tool.
type List struct{ store *Store }

// Spec implements command.Handler.
func (l *List) Spec() command.Spec {
	return spec(ListName, "List the user's tasks: the open ones by default, or the done ones, or all. "+
		"One line per task: id, [ ] or [x], title, due date and priority.", listSchema)
}

// Effects implements command.Handler.
func (l *List) Effects() command.Effects { return readOnly }

// Run implements command.Handler.
func (l *List) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Status string `json:"status"`
	}
	if err := decode(ctx, ListName, args, &in); err != nil {
		return command.Output{}, err
	}
	if in.Status == "" {
		in.Status = StatusOpen
	}
	within, err := l.store.within(ctx, ListName)
	if err != nil {
		return command.Output{}, err
	}
	tasks, err := l.store.List(in.Status, within)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ListName, err)
	}
	lines := make([]string, 0, len(tasks))
	for i, t := range tasks {
		lines = append(lines, describe(t))
		tasks[i] = hidden(t)
	}
	text := strings.Join(lines, "\n")
	if len(lines) == 0 {
		text = "No tasks."
		if in.Status != StatusAll {
			text = "No " + in.Status + " tasks."
		}
	}
	return output(ListResult{Tasks: tasks}, text)
}

// Update is the tasks.update tool.
type Update struct{ store *Store }

// Spec implements command.Handler.
func (u *Update) Spec() command.Spec {
	return spec(UpdateName, "Edit a task: give its id and at least one of title, due and priority. "+
		"An empty due removes the due date. Use tasks.complete to mark it done.", updateSchema)
}

// Effects implements command.Handler.
func (u *Update) Effects() command.Effects { return changes }

// Run implements command.Handler.
func (u *Update) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		ID       string  `json:"id"`
		Title    *string `json:"title"`
		Due      *string `json:"due"`
		Priority *string `json:"priority"`
	}
	if err := decode(ctx, UpdateName, args, &in); err != nil {
		return command.Output{}, err
	}
	within, err := u.store.within(ctx, UpdateName)
	if err != nil {
		return command.Output{}, err
	}
	t, err := u.store.Update(in.ID, Patch{Title: in.Title, Due: in.Due, Priority: in.Priority}, within)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", UpdateName, err)
	}
	return output(hidden(t), "Updated "+describe(t)+".")
}

// Complete is the tasks.complete tool.
type Complete struct{ store *Store }

// Spec implements command.Handler.
func (c *Complete) Spec() command.Spec {
	return spec(CompleteName, "Mark a task done, or reopen it with done set to false.", completeSchema)
}

// Effects implements command.Handler.
func (c *Complete) Effects() command.Effects { return changes }

// Run implements command.Handler.
func (c *Complete) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	in := struct {
		ID   string `json:"id"`
		Done bool   `json:"done"`
	}{Done: true}
	if err := decode(ctx, CompleteName, args, &in); err != nil {
		return command.Output{}, err
	}
	within, err := c.store.within(ctx, CompleteName)
	if err != nil {
		return command.Output{}, err
	}
	t, err := c.store.SetDone(in.ID, in.Done, within)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", CompleteName, err)
	}
	verb := "Completed "
	if !t.Done {
		verb = "Reopened "
	}
	return output(hidden(t), verb+describe(t)+".")
}

// Delete is the tasks.delete tool.
type Delete struct{ store *Store }

// Spec implements command.Handler.
func (d *Delete) Spec() command.Spec {
	return spec(DeleteName, "Delete a task for good. To mark it done, use tasks.complete instead.", deleteSchema)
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
	within, err := d.store.within(ctx, DeleteName)
	if err != nil {
		return command.Output{}, err
	}
	t, err := d.store.Delete(in.ID, within)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", DeleteName, err)
	}
	return output(DeleteResult{ID: t.ID}, "Deleted "+t.ID+": "+t.Title+".")
}

// within is the filter of the tasks a call sees (ADR 0082).
func (s *Store) within(ctx context.Context, name string) (ports.ProjectFilter, error) {
	f, err := project.Items(ctx, s.projects)
	if err != nil {
		return f, fmt.Errorf("%s: %w", name, err)
	}
	return f, nil
}

// hidden is a task as a tool returns it: without its project, which the
// model never sees (ADR 0082).
func hidden(t Task) Task {
	t.Project = ""
	return t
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

// cleanTitle trims a title and refuses an empty one or one on several lines.
func cleanTitle(s string) (string, error) {
	if strings.ContainsAny(s, "\r\n") {
		return "", fmt.Errorf("the title must be one line: %w", command.ErrInvalidArgs)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("the title is empty: %w", command.ErrInvalidArgs)
	}
	return s, nil
}

// describe is the compact line of a task, for the model:
// t7 [ ] Call the notary (due 2026-11-30, high priority).
func describe(t Task) string {
	box := "[ ]"
	if t.Done {
		box = "[x]"
	}
	var details []string
	if t.Due != "" {
		details = append(details, "due "+t.Due)
	}
	if t.Priority != PriorityNormal {
		details = append(details, t.Priority+" priority")
	}
	s := t.ID + " " + box + " " + t.Title
	if len(details) > 0 {
		s += " (" + strings.Join(details, ", ") + ")"
	}
	return s
}

func output(data any, text string) (command.Output, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return command.Output{}, fmt.Errorf("tasks: %w", err)
	}
	return command.Output{Text: text, Data: raw}, nil
}
