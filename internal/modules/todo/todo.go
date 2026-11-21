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
}

// Handlers returns the module's tools. They share one store: its mutex
// orders their calls.
func Handlers(d Deps) []command.Handler {
	s := &store{path: d.Path}
	return []command.Handler{
		&Add{store: s}, &List{store: s}, &Update{store: s},
		&Complete{store: s}, &Delete{store: s},
	}
}

// errUnknown refuses an id no task has.
var errUnknown = errors.New("no task has the id")

func unknown(id string) error {
	return fmt.Errorf("%w %s; call tasks.list to see the ids", errUnknown, id)
}

// store is the task file. Every operation rereads it, so a hand edit is
// always seen; the mutex keeps two calls from interleaving their read and
// write.
type store struct {
	path string
	mu   sync.Mutex
}

// load reads the file; a missing file is an empty list.
func (s *store) load() (*document, error) {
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
func (s *store) view() (*document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// change rereads the file, applies fn and writes the file back atomically.
// Nothing is written when fn fails.
func (s *store) change(fn func(*document) (Task, error)) (Task, error) {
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

func (s *store) save(doc *document) error {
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
