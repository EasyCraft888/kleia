package files

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/fsguard"
)

// newFolderPerm is the mode of the folders files.create and files.move add.
const newFolderPerm = 0o750

// errExists refuses to replace an existing file or folder.
var errExists = errors.New("already exists")

// CreateResult is the structured result of files.create (Output.Data).
type CreateResult struct {
	Path     string `json:"path"`     // resolved absolute path
	Size     int64  `json:"size"`     // bytes written
	Replaced bool   `json:"replaced"` // an existing file was overwritten
}

// MoveResult is the structured result of files.move (Output.Data).
type MoveResult struct {
	From string `json:"from"` // resolved absolute paths
	To   string `json:"to"`
}

// DeleteResult is the structured result of files.delete (Output.Data).
type DeleteResult struct {
	Deleted []string `json:"deleted"` // resolved absolute paths
}

const createSchema = `{
  "type": "object",
  "required": ["path"],
  "properties": {
    "path": {"type": "string", "minLength": 1, "description": "Path of the file: absolute, or relative to the first allowed folder. Missing folders are created."},
    "content": {"type": "string", "description": "Text content of the file. Give either content or from."},
    "from": {"type": "string", "minLength": 1, "description": "The handle of a file a code.run produced, \"run:<run id>/<name>\": its bytes are written as they are (a spreadsheet, a document). Give either content or from."},
    "overwrite": {"type": "boolean", "description": "Replace the file if it already exists (default false: an existing file is refused)."}
  },
  "additionalProperties": false
}`

const moveSchema = `{
  "type": "object",
  "required": ["from", "to"],
  "properties": {
    "from": {"type": "string", "minLength": 1, "description": "File or folder to move or rename: absolute, or relative to the first allowed folder."},
    "to": {"type": "string", "minLength": 1, "description": "New full path, including the name; it must not exist yet. Missing folders are created."}
  },
  "additionalProperties": false
}`

const deleteSchema = `{
  "type": "object",
  "required": ["paths"],
  "properties": {
    "paths": {
      "type": "array",
      "minItems": 1,
      "items": {"type": "string", "minLength": 1},
      "description": "Files or empty folders to delete: absolute, or relative to the first allowed folder."
    }
  },
  "additionalProperties": false
}`

// Create is the files.create tool.
type Create struct {
	deps Deps
}

// Spec implements command.Handler.
func (c *Create) Spec() command.Spec {
	return command.Spec{
		Name: CreateName,
		Description: "Create a file in the folders the user allowed, with its missing folders: a text file from content, " +
			"or a file code.run produced from its handle (from). " +
			"An existing file is refused unless overwrite is true. " +
			"Paths outside the allowed folders or in the application's own folders are refused.",
		InputSchema: json.RawMessage(createSchema),
		Activity:    &command.Activity{Object: "path"},
	}
}

// Effects implements command.Handler.
func (c *Create) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

// Run implements command.Handler.
func (c *Create) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Path      string  `json:"path"`
		Content   *string `json:"content"`
		From      string  `json:"from"`
		Overwrite bool    `json:"overwrite"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("files.create: %w", command.ErrInvalidArgs)
	}
	if (in.Content == nil) == (in.From == "") {
		return command.Output{}, fmt.Errorf("files.create: give either content or from: %w", command.ErrInvalidArgs)
	}
	g, err := c.deps.Guard()
	if err != nil {
		return command.Output{}, fmt.Errorf("files.create: %w", err)
	}
	path, err := CheckAccess(g, in.Path, fsguard.Write)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.create: %w", err)
	}
	var data []byte
	if in.Content != nil {
		data = []byte(*in.Content)
	} else {
		staged, err := StagedFile(ctx, c.deps.Staged, in.From)
		if err != nil {
			return command.Output{}, fmt.Errorf("files.create: %w", err)
		}
		data = staged.Data
	}
	if err := ctx.Err(); err != nil {
		return command.Output{}, fmt.Errorf("files.create: %w", err)
	}
	res, err := create(path, data, in.Overwrite)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.create: %s: %w", in.Path, err)
	}
	verb := "Created"
	if res.Replaced {
		verb = "Replaced"
	}
	return output(res, fmt.Sprintf("%s %s (%d bytes).", verb, res.Path, res.Size))
}

func create(path string, data []byte, overwrite bool) (CreateResult, error) {
	perm := fs.FileMode(0o600)
	info, err := os.Lstat(path)
	replaced := err == nil
	switch {
	case err == nil && info.IsDir():
		return CreateResult{}, errors.New("this is a folder")
	case err == nil && !overwrite:
		return CreateResult{}, fmt.Errorf("the file %w; set overwrite to replace it", errExists)
	case err == nil && !info.Mode().IsRegular():
		return CreateResult{}, errors.New("not a regular file")
	case err == nil:
		perm = info.Mode().Perm()
	case !errors.Is(err, fs.ErrNotExist):
		return CreateResult{}, fmt.Errorf("cannot read the file: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), newFolderPerm); err != nil {
		return CreateResult{}, fmt.Errorf("cannot create the folder: %w", err)
	}
	if err := WriteAtomic(path, data, perm); err != nil {
		return CreateResult{}, fmt.Errorf("cannot write the file: %w", err)
	}
	return CreateResult{Path: path, Size: int64(len(data)), Replaced: replaced}, nil
}

// WriteAtomic writes a file through a temporary file of the same folder,
// flushed to disk then renamed: the file is either the old one or the new
// one, never a half-written one. The artifact tools write through it too.
func WriteAtomic(path string, data []byte, perm fs.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".kleia-*")
	if err != nil {
		return fmt.Errorf("temporary file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if err = tmp.Chmod(perm); err != nil {
		return fmt.Errorf("mode: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("sync: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close: %w", err)
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("rename: %w", err)
	}
	return nil
}

// Move is the files.move tool.
type Move struct {
	deps Deps
}

// Spec implements command.Handler.
func (m *Move) Spec() command.Spec {
	return command.Spec{
		Name: MoveName,
		Description: "Move or rename a file or a folder in the folders the user allowed. " +
			"The destination is the full new path and must not exist: nothing is ever overwritten. " +
			"Paths outside the allowed folders or in the application's own folders are refused.",
		InputSchema: json.RawMessage(moveSchema),
		Activity:    &command.Activity{Object: "from"},
	}
}

// Effects implements command.Handler.
func (m *Move) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

// Run implements command.Handler.
func (m *Move) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("files.move: %w", command.ErrInvalidArgs)
	}
	g, err := m.deps.Guard()
	if err != nil {
		return command.Output{}, fmt.Errorf("files.move: %w", err)
	}
	from, err := m.deps.entry(g, in.From)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.move: %w", err)
	}
	to, err := CheckAccess(g, in.To, fsguard.Write)
	if err != nil {
		return command.Output{}, fmt.Errorf("files.move: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return command.Output{}, fmt.Errorf("files.move: %w", err)
	}
	if err := move(from, to); err != nil {
		return command.Output{}, fmt.Errorf("files.move: %s to %s: %w", in.From, in.To, err)
	}
	return output(MoveResult{From: from, To: to}, fmt.Sprintf("Moved %s to %s.", from, to))
}

func move(from, to string) error {
	src, err := os.Lstat(from)
	if err != nil {
		return fmt.Errorf("cannot find the source: %w", err)
	}
	dst, err := os.Lstat(to)
	switch {
	case err == nil && !os.SameFile(src, dst): // same file: a change of case
		return fmt.Errorf("the destination %w; nothing is overwritten", errExists)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("cannot read the destination: %w", err)
	}
	if src.IsDir() && within(to, from) {
		return errors.New("a folder cannot be moved into itself")
	}
	if err := os.MkdirAll(filepath.Dir(to), newFolderPerm); err != nil {
		return fmt.Errorf("cannot create the folder: %w", err)
	}
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("cannot move: %w", err)
	}
	return nil
}

// Delete is the files.delete tool.
type Delete struct {
	deps Deps
}

// Spec implements command.Handler.
func (d *Delete) Spec() command.Spec {
	return command.Spec{
		Name: DeleteName,
		Description: "Delete files and empty folders in the folders the user allowed, for good (no trash). " +
			"A folder that is not empty is refused: delete its files first. " +
			"Every path is checked before anything is deleted; one refused path refuses the whole call. " +
			"Paths outside the allowed folders or in the application's own folders are refused.",
		InputSchema: json.RawMessage(deleteSchema),
		Activity:    &command.Activity{Object: "paths"},
		View:        DeleteView,
	}
}

// Effects implements command.Handler.
func (d *Delete) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

// Run implements command.Handler.
func (d *Delete) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("files.delete: %w", command.ErrInvalidArgs)
	}
	g, err := d.deps.Guard()
	if err != nil {
		return command.Output{}, fmt.Errorf("files.delete: %w", err)
	}
	// Every path is checked before the first deletion: all or nothing.
	var targets []string
	seen := make(map[string]bool, len(in.Paths))
	for _, p := range in.Paths {
		path, err := d.deps.entry(g, p)
		if err != nil {
			return command.Output{}, fmt.Errorf("files.delete: %w", err)
		}
		if err := deletable(path); err != nil {
			return command.Output{}, fmt.Errorf("files.delete: %s: %w", p, err)
		}
		if !seen[path] {
			seen[path] = true
			targets = append(targets, path)
		}
	}
	if err := ctx.Err(); err != nil {
		return command.Output{}, fmt.Errorf("files.delete: %w", err)
	}
	res := DeleteResult{Deleted: []string{}}
	for _, path := range targets {
		if err := os.Remove(path); err != nil {
			return command.Output{}, fmt.Errorf("files.delete: %s: cannot delete (deleted before: %d): %w", path, len(res.Deleted), err)
		}
		res.Deleted = append(res.Deleted, path)
	}
	return output(res, "Deleted:\n"+strings.Join(res.Deleted, "\n"))
}

// deletable accepts a file, a link or an empty folder.
func deletable(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("cannot find it: %w", err)
	}
	if !info.IsDir() {
		return nil
	}
	f, err := os.Open(path) // #nosec G304 -- path checked by fsguard
	if err != nil {
		return fmt.Errorf("cannot read the folder: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Readdirnames(1); err == nil {
		return errors.New("the folder is not empty; delete its files first")
	}
	return nil
}

// entry resolves a path whose entry is changed in place (the source of a
// move, a deletion). The whole path passes the guard for writing (a link
// pointing outside is refused), then the change applies to the entry the path
// names, never to the target of a link. An allowed folder itself is refused.
func (d Deps) entry(g *fsguard.Guard, path string) (string, error) {
	resolved, err := CheckAccess(g, path, fsguard.Write)
	if err != nil {
		return "", err
	}
	if d.isAllowedFolder(g, resolved) {
		return "", fmt.Errorf("%s: %w: the path is an allowed folder itself", path, ErrRefused)
	}
	clean := filepath.Clean(path)
	parent, err := check(g, filepath.Dir(clean))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(clean)), nil
}

func (d Deps) isAllowedFolder(g *fsguard.Guard, resolved string) bool {
	for _, a := range d.allowed() {
		if r, err := g.Check(a, fsguard.Read); err == nil && r == resolved {
			return true
		}
	}
	return false
}

// within tells whether path lies under dir.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func output(data any, text string) (command.Output, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return command.Output{}, fmt.Errorf("files: %w", err)
	}
	return command.Output{Text: text, Data: raw}, nil
}
