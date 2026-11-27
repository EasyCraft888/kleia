package todo

import (
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Priorities.
const (
	PriorityLow    = "low"
	PriorityNormal = "normal"
	PriorityHigh   = "high"
)

// dateLayout is the format of a due date.
const dateLayout = "2006-01-02"

// Task is one task (Output.Data of tasks.add, tasks.update and
// tasks.complete; an item of ListResult).
type Task struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Done     bool   `json:"done"`
	Due      string `json:"due,omitempty"` // YYYY-MM-DD
	Priority string `json:"priority"`      // low, normal or high
	// Project is the task's project, "" for none (ADR 0082): shown by the
	// tasks view only, the tools leave it out (the model never sees a
	// project).
	Project ports.ProjectID `json:"project,omitempty"`
}

// ListResult is the structured result of tasks.list (Output.Data).
type ListResult struct {
	Tasks []Task `json:"tasks"`
}

// DeleteResult is the structured result of tasks.delete (Output.Data).
type DeleteResult struct {
	ID string `json:"id"`
}

// line is one line of the task file: a task, or any other line kept as it is.
type line struct {
	raw   string
	task  *Task
	extra []string // unknown comment pairs (key=value), kept in their order
}

// document is the task file, line by line.
type document struct {
	exists bool
	lines  []line
}

// The file format, one task per line:
//
//   - [ ] Call the notary <!-- id=t7 due=2026-11-30 priority=high project=4f… -->
//
// [x] marks a done task; due is omitted when absent, priority when normal,
// project when the task is attached to none.
const (
	openBox      = "- [ ] "
	doneBox      = "- [x] "
	commentOpen  = "<!--"
	commentClose = "-->"
)

// parse reads the task file. A task line without an id, or with the id of an
// earlier line, gets a fresh one: the same file always gets the same ids, and
// they are written on the next change.
func parse(text string) *document {
	doc := &document{exists: true}
	if text == "" {
		return doc
	}
	for _, raw := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		doc.lines = append(doc.lines, parseLine(raw))
	}
	seen := map[string]bool{}
	next := doc.nextID()
	for i := range doc.lines {
		t := doc.lines[i].task
		if t == nil {
			continue
		}
		if t.ID == "" || seen[t.ID] {
			t.ID = "t" + strconv.Itoa(next)
			next++
		}
		seen[t.ID] = true
	}
	return doc
}

func parseLine(raw string) line {
	s := strings.TrimSuffix(raw, "\r")
	var done bool
	switch {
	case strings.HasPrefix(s, openBox):
	case strings.HasPrefix(s, doneBox), strings.HasPrefix(s, "- [X] "):
		done = true
	default:
		return line{raw: raw}
	}
	rest := strings.TrimSpace(s[len(openBox):])
	t := &Task{Done: done, Priority: PriorityNormal}
	var extra []string
	t.Title = rest
	if title, pairs, ok := splitComment(rest); ok {
		t.Title = title
		extra = t.apply(pairs)
	}
	if t.Title == "" {
		return line{raw: raw}
	}
	return line{task: t, extra: extra}
}

// splitComment separates the title from the trailing comment of a task line.
// The comment is the last one of the line, so a title may hold "<!--"; a
// comment that is not made of key=value pairs belongs to the title.
func splitComment(s string) (title string, pairs []string, ok bool) {
	if !strings.HasSuffix(s, commentClose) {
		return "", nil, false
	}
	at := strings.LastIndex(s, commentOpen)
	if at < 0 || at+len(commentOpen) > len(s)-len(commentClose) {
		return "", nil, false
	}
	pairs = strings.Fields(s[at+len(commentOpen) : len(s)-len(commentClose)])
	if len(pairs) == 0 {
		return "", nil, false
	}
	for _, p := range pairs {
		if k, _, found := strings.Cut(p, "="); !found || k == "" {
			return "", nil, false
		}
	}
	return strings.TrimSpace(s[:at]), pairs, true
}

// apply reads the known pairs into the task and returns the others.
func (t *Task) apply(pairs []string) []string {
	var extra []string
	for _, p := range pairs {
		k, v, _ := strings.Cut(p, "=")
		switch {
		case k == "id" && v != "":
			t.ID = v
		case k == "due" && validDate(v):
			t.Due = v
		case k == "priority" && validPriority(v):
			t.Priority = v
		case k == "project" && v != "":
			t.Project = ports.ProjectID(v)
		default:
			extra = append(extra, p)
		}
	}
	return extra
}

func validDate(s string) bool {
	_, err := time.Parse(dateLayout, s)
	return err == nil
}

func validPriority(s string) bool {
	return s == PriorityLow || s == PriorityNormal || s == PriorityHigh
}

// render writes the file back: tasks in the format above, other lines as
// they were.
func (d *document) render() string {
	var b strings.Builder
	for _, l := range d.lines {
		if l.task == nil {
			b.WriteString(l.raw)
		} else {
			b.WriteString(renderTask(*l.task, l.extra))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func renderTask(t Task, extra []string) string {
	box := openBox
	if t.Done {
		box = doneBox
	}
	pairs := []string{"id=" + t.ID}
	if t.Due != "" {
		pairs = append(pairs, "due="+t.Due)
	}
	if t.Priority != PriorityNormal {
		pairs = append(pairs, "priority="+t.Priority)
	}
	if t.Project != "" {
		pairs = append(pairs, "project="+string(t.Project))
	}
	pairs = append(pairs, extra...)
	return box + t.Title + " " + commentOpen + " " + strings.Join(pairs, " ") + " " + commentClose
}

// tasks returns the tasks, in the order of the file.
func (d *document) tasks() []Task {
	out := []Task{}
	for _, l := range d.lines {
		if l.task != nil {
			out = append(out, *l.task)
		}
	}
	return out
}

// find returns the task of an id, if the filter admits it.
func (d *document) find(id string, within ports.ProjectFilter) (*Task, bool) {
	for _, l := range d.lines {
		if l.task != nil && l.task.ID == id {
			return l.task, within.Admits(l.task.Project)
		}
	}
	return nil, false
}

// nextID is one more than the highest id t<n> of the file. Nothing else is
// stored: deleting the task of the highest id lets the next task reuse it.
func (d *document) nextID() int {
	highest := 0
	for _, l := range d.lines {
		if l.task == nil || !strings.HasPrefix(l.task.ID, "t") {
			continue
		}
		if n, err := strconv.Atoi(l.task.ID[1:]); err == nil && n > highest {
			highest = n
		}
	}
	return highest + 1
}

// add inserts a task after the last task of the file, or at its end.
func (d *document) add(t Task) Task {
	t.ID = "t" + strconv.Itoa(d.nextID())
	at := len(d.lines)
	for i := len(d.lines) - 1; i >= 0; i-- {
		if d.lines[i].task != nil {
			at = i + 1
			break
		}
	}
	d.lines = append(d.lines[:at], append([]line{{task: &t}}, d.lines[at:]...)...)
	return t
}

// remove deletes the line of a task.
func (d *document) remove(id string) bool {
	for i, l := range d.lines {
		if l.task != nil && l.task.ID == id {
			d.lines = append(d.lines[:i], d.lines[i+1:]...)
			return true
		}
	}
	return false
}

// prepend adds lines at the start of the file.
func (d *document) prepend(raws ...string) {
	head := make([]line, 0, len(raws)+len(d.lines))
	for _, r := range raws {
		head = append(head, line{raw: r})
	}
	d.lines = append(head, d.lines...)
}
