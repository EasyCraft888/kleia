package todo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Tool names.
const (
	AddName      = "tasks.add"
	ListName     = "tasks.list"
	UpdateName   = "tasks.update"
	CompleteName = "tasks.complete"
	DeleteName   = "tasks.delete"
)

// FileName is the name of the task file, in the application's data folder
// (appdirs.Dirs.Data).
const FileName = "tasks.md"

// heading starts the task file when the module creates it.
var heading = []string{"# Tasks", ""}

// Defaults are the module's permission levels when no rule of the user
// matches: every tool runs on its own (a tainted conversation still asks for
// every change, the core sees to it).
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{
		{Pattern: AddName, Level: ports.LevelAuto},
		{Pattern: ListName, Level: ports.LevelAuto},
		{Pattern: UpdateName, Level: ports.LevelAuto},
		{Pattern: CompleteName, Level: ports.LevelAuto},
		{Pattern: DeleteName, Level: ports.LevelAuto},
	}
}

// Deps are the module's dependencies.
type Deps struct {
	// Path is the task file (FileName in appdirs.Dirs.Data). Its folder is
	// created on the first write.
	Path string
	// Changed, if set, is called after every successful write of the task
	// file, by a tool or by the interface: the interface refreshes its
	// views. It must not block.
	Changed func()
	// Projects tells the project of the conversation a call runs in (ADR
	// 0082): inside a project the tools see only its tasks, and a task they
	// add gets it. Nil: no projects, every task is seen.
	Projects ports.ConversationProjects
}

// Handlers returns the module's tools on a store of their own.
func Handlers(d Deps) []command.Handler {
	return NewStore(d).Handlers()
}

// Handlers returns the module's tools on this store: its mutex orders their
// calls and those of the interface.
func (s *Store) Handlers() []command.Handler {
	return []command.Handler{
		&Add{s}, &List{s}, &Update{s},
		&Complete{s}, &Delete{s},
	}
}

// ErrUnknown refuses an id no task has.
var ErrUnknown = errors.New("no task has the id")

func unknown(id string) error {
	return fmt.Errorf("%w %s; call tasks.list to see the ids", ErrUnknown, id)
}

// Store is the task file, shared by the tools and the tasks view of the
// interface. Every operation rereads it, so a hand edit is always seen; the
// mutex keeps two calls from interleaving their read and write. An invalid
// argument is an error wrapping command.ErrInvalidArgs, an unknown id one
// wrapping ErrUnknown.
type Store struct {
	path     string
	changed  func()
	projects ports.ConversationProjects
	mu       sync.Mutex
}

// NewStore creates the store of the task file.
func NewStore(d Deps) *Store {
	return &Store{path: d.Path, changed: d.Changed, projects: d.Projects}
}

// Draft is a new task: a title, an optional due date (YYYY-MM-DD), a
// priority (normal when empty) and a project ("" for none).
type Draft struct {
	Title    string          `json:"title"`
	Due      string          `json:"due,omitempty"`
	Priority string          `json:"priority,omitempty"`
	Project  ports.ProjectID `json:"project,omitempty"`
}

// Patch is a change of a task: the fields set change, an empty Due removes
// the due date.
type Patch struct {
	Title    *string `json:"title,omitempty"`
	Due      *string `json:"due,omitempty"`
	Priority *string `json:"priority,omitempty"`
}

// List returns the tasks of a status (StatusOpen when empty) the filter
// admits, in the order of the file.
func (s *Store) List(status string, within ports.ProjectFilter) ([]Task, error) {
	if status == "" {
		status = StatusOpen
	}
	if status != StatusOpen && status != StatusDone && status != StatusAll {
		return nil, fmt.Errorf("unknown status: %w", command.ErrInvalidArgs)
	}
	doc, err := s.view()
	if err != nil {
		return nil, err
	}
	out := []Task{}
	for _, t := range doc.tasks() {
		if within.Admits(t.Project) && (status == StatusAll || t.Done == (status == StatusDone)) {
			out = append(out, t)
		}
	}
	return out, nil
}

// Add adds a task after the last one and returns it with its id.
func (s *Store) Add(d Draft) (Task, error) {
	t := Task{Due: d.Due, Priority: d.Priority, Project: d.Project}
	if t.Priority == "" {
		t.Priority = PriorityNormal
	}
	var err error
	if t.Title, err = cleanTitle(d.Title); err != nil {
		return Task{}, err
	}
	if t.Due != "" && !validDate(t.Due) {
		return Task{}, errBadDate
	}
	if !validPriority(t.Priority) {
		return Task{}, errBadPriority
	}
	return s.change(func(doc *document) (Task, error) { return doc.add(t), nil })
}

// Update changes the fields of a task the patch sets. A task the filter
// does not admit is unknown.
func (s *Store) Update(id string, p Patch, within ports.ProjectFilter) (Task, error) {
	if p.Title == nil && p.Due == nil && p.Priority == nil {
		return Task{}, fmt.Errorf("give at least one of title, due and priority: %w", command.ErrInvalidArgs)
	}
	var title string
	if p.Title != nil {
		var err error
		if title, err = cleanTitle(*p.Title); err != nil {
			return Task{}, err
		}
	}
	if p.Due != nil && *p.Due != "" && !validDate(*p.Due) {
		return Task{}, errBadDate
	}
	if p.Priority != nil && !validPriority(*p.Priority) {
		return Task{}, errBadPriority
	}
	return s.change(func(d *document) (Task, error) {
		t, ok := d.find(id, within)
		if !ok {
			return Task{}, unknown(id)
		}
		if p.Title != nil {
			t.Title = title
		}
		if p.Due != nil {
			t.Due = *p.Due
		}
		if p.Priority != nil {
			t.Priority = *p.Priority
		}
		return *t, nil
	})
}

// SetDone marks a task done, or reopens it. A task the filter does not
// admit is unknown.
func (s *Store) SetDone(id string, done bool, within ports.ProjectFilter) (Task, error) {
	return s.change(func(d *document) (Task, error) {
		t, ok := d.find(id, within)
		if !ok {
			return Task{}, unknown(id)
		}
		t.Done = done
		return *t, nil
	})
}

// SetProject attaches a task to a project, "" for none (ADR 0082): an
// action of the user only.
func (s *Store) SetProject(id string, project ports.ProjectID) (Task, error) {
	return s.change(func(d *document) (Task, error) {
		t, ok := d.find(id, ports.AnyProject)
		if !ok {
			return Task{}, unknown(id)
		}
		t.Project = project
		return *t, nil
	})
}

// Delete removes a task and returns it as it was. A task the filter does
// not admit is unknown.
func (s *Store) Delete(id string, within ports.ProjectFilter) (Task, error) {
	return s.change(func(doc *document) (Task, error) {
		t, ok := doc.find(id, within)
		if !ok {
			return Task{}, unknown(id)
		}
		deleted := *t
		doc.remove(id)
		return deleted, nil
	})
}

var (
	errBadDate     = fmt.Errorf("the due date must be YYYY-MM-DD: %w", command.ErrInvalidArgs)
	errBadPriority = fmt.Errorf("unknown priority: %w", command.ErrInvalidArgs)
)

// load reads the file; a missing file is an empty list.
func (s *Store) load() (*document, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return &document{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read the task file: %w", err)
	}
	return parse(string(data)), nil
}

// view reads the tasks.
func (s *Store) view() (*document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// change rereads the file, applies fn and writes the file back atomically,
// then signals the change. Nothing is written when fn fails.
func (s *Store) change(fn func(*document) (Task, error)) (Task, error) {
	t, err := s.write(fn)
	if err != nil {
		return Task{}, err
	}
	if s.changed != nil {
		s.changed()
	}
	return t, nil
}

func (s *Store) write(fn func(*document) (Task, error)) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.load()
	if err != nil {
		return Task{}, err
	}
	created := !doc.exists
	t, err := fn(doc)
	if err != nil {
		return Task{}, err
	}
	if created {
		doc.prepend(heading...)
	}
	if err := s.save(doc); err != nil {
		return Task{}, err
	}
	return t, nil
}

func (s *Store) save(doc *document) error {
	perm := fs.FileMode(0o600)
	if info, err := os.Stat(s.path); err == nil {
		perm = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("cannot create the data folder: %w", err)
	}
	if err := writeAtomic(s.path, []byte(doc.render()), perm); err != nil {
		return fmt.Errorf("cannot write the task file: %w", err)
	}
	return nil
}
