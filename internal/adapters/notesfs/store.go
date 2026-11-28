// Package notesfs is the first adapter of ports.NoteStore: one Markdown file
// per note, in a folder of the application's data folder (FolderName in
// appdirs.Dirs.Data), readable and editable by hand.
//
// A note file starts with a YAML front matter (id, title, created, updated,
// RFC 3339, and project when the note is attached to one, ADR 0082), then
// the body, byte for byte:
//
//	---
//	id: n4k2m7qxa
//	title: Call the notary
//	created: 2026-11-22T09:30:00Z
//	updated: 2026-11-22T09:30:00Z
//	---
//	Ask about the deed of the house.
//
// The file is named after the title when the note is created (a slug, with a
// numeric suffix on collision) and never renamed: the id is the identity.
// Other front matter keys are kept on a rewrite. A Markdown file without
// front matter is a note too: its title is its first "# " heading or its
// file name, its id is derived from its file name; it gets a front matter on
// its next write. Every call rereads the folder, so a hand edit is always
// seen; writes are atomic (temporary file, sync, rename).
package notesfs

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// FolderName is the notes folder, in the application's data folder.
const FolderName = "notes"

// Deps are the adapter's dependencies.
type Deps struct {
	// Dir is the notes folder, created on the first write.
	Dir string
	// Now is the clock of the created and updated dates (time.Now if nil).
	Now func() time.Time
	// Random is the source of the ids (crypto/rand if nil).
	Random io.Reader
}

// Store is the notes folder. Its mutex keeps two calls from interleaving
// their read and write.
type Store struct {
	dir    string
	now    func() time.Time
	random io.Reader
	mu     sync.Mutex
}

var _ ports.NoteStore = (*Store)(nil)

// New creates the store of a notes folder.
func New(d Deps) *Store {
	s := &Store{dir: d.Dir, now: d.Now, random: d.Random}
	if s.now == nil {
		s.now = time.Now
	}
	if s.random == nil {
		s.random = rand.Reader
	}
	return s
}

// Create implements ports.NoteStore.
func (s *Store) Create(ctx context.Context, title, body string, project ports.ProjectID) (ports.Note, error) {
	title, err := cleanTitle(title)
	if err != nil {
		return ports.Note{}, err
	}
	if err := ctx.Err(); err != nil {
		return ports.Note{}, fmt.Errorf("create note: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	files, names, err := s.scan()
	if err != nil {
		return ports.Note{}, err
	}
	id, err := s.newID(files)
	if err != nil {
		return ports.Note{}, err
	}
	now := s.now().Truncate(time.Second)
	f := &file{
		name: freeName(slug(title), names),
		note: ports.Note{ID: id, Title: title, Body: body, Created: now, Updated: now, Project: project},
	}
	if err := s.save(f); err != nil {
		return ports.Note{}, err
	}
	return f.note, nil
}

// Get implements ports.NoteStore.
func (s *Store) Get(ctx context.Context, id string) (ports.Note, error) {
	f, err := s.find(ctx, id)
	if err != nil {
		return ports.Note{}, err
	}
	return f.note, nil
}

// Update implements ports.NoteStore.
func (s *Store) Update(ctx context.Context, id string, change ports.NoteUpdate) (ports.Note, error) {
	if change.Title == nil && change.Body == nil && change.Append == nil && change.Project == nil {
		return ports.Note{}, fmt.Errorf("%w: nothing to change", ports.ErrNoteInvalid)
	}
	if change.Body != nil && change.Append != nil {
		return ports.Note{}, fmt.Errorf("%w: replace or append, not both", ports.ErrNoteInvalid)
	}
	var title string
	if change.Title != nil {
		var err error
		if title, err = cleanTitle(*change.Title); err != nil {
			return ports.Note{}, err
		}
	}
	if change.Append != nil && strings.TrimSpace(*change.Append) == "" {
		return ports.Note{}, fmt.Errorf("%w: nothing to append", ports.ErrNoteInvalid)
	}
	if err := ctx.Err(); err != nil {
		return ports.Note{}, fmt.Errorf("update note: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.lookup(id)
	if err != nil {
		return ports.Note{}, err
	}
	if change.Within != nil && !change.Within.Admits(f.note.Project) {
		return ports.Note{}, fmt.Errorf("%w %s", ports.ErrNoteNotFound, id)
	}
	if change.IfUpdated != nil && !f.note.Updated.Equal(*change.IfUpdated) {
		return ports.Note{}, fmt.Errorf("%w: note %s", ports.ErrNoteConflict, id)
	}
	if change.Title != nil {
		f.note.Title = title
	}
	if change.Body != nil {
		f.note.Body = *change.Body
	}
	if change.Append != nil {
		f.note.Body = appendParagraph(f.note.Body, *change.Append)
	}
	if change.Project != nil {
		f.note.Project = *change.Project
	}
	f.note.Updated = later(s.now().Truncate(time.Second), f.note.Updated)
	if err := s.save(f); err != nil {
		return ports.Note{}, err
	}
	return f.note, nil
}

// List implements ports.NoteStore.
func (s *Store) List(ctx context.Context, filter ports.ProjectFilter) ([]ports.Note, error) {
	files, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ports.Note, 0, len(files))
	for _, f := range files {
		if filter.Admits(f.note.Project) {
			out = append(out, f.note)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

// Search implements ports.NoteStore.
func (s *Store) Search(ctx context.Context, query string, filter ports.ProjectFilter) ([]ports.NoteHit, error) {
	needle := []rune(lower(strings.TrimSpace(query)))
	if len(needle) == 0 {
		return nil, fmt.Errorf("%w: the query is empty", ports.ErrNoteInvalid)
	}
	files, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	type scored struct {
		hit   ports.NoteHit
		title bool
	}
	var found []scored
	for _, f := range files {
		if !filter.Admits(f.note.Project) {
			continue
		}
		inTitle := index([]rune(lower(f.note.Title)), needle) >= 0
		snip, inBody := snippet(f.note.Body, needle)
		if inTitle || inBody {
			found = append(found, scored{hit: ports.NoteHit{Note: f.note, Snippet: snip}, title: inTitle})
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].title != found[j].title {
			return found[i].title
		}
		return found[i].hit.Note.Updated.After(found[j].hit.Note.Updated)
	})
	out := make([]ports.NoteHit, 0, len(found))
	for _, f := range found {
		out = append(out, f.hit)
	}
	return out, nil
}

// Delete implements ports.NoteStore: the note's file is removed.
func (s *Store) Delete(ctx context.Context, id string, within ports.ProjectFilter) (ports.Note, error) {
	if err := ctx.Err(); err != nil {
		return ports.Note{}, fmt.Errorf("delete note: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.lookup(id)
	if err != nil {
		return ports.Note{}, err
	}
	if !within.Admits(f.note.Project) {
		return ports.Note{}, fmt.Errorf("%w %s", ports.ErrNoteNotFound, id)
	}
	if err := os.Remove(filepath.Join(s.dir, f.name)); err != nil {
		return ports.Note{}, fmt.Errorf("cannot delete the note %s: %w", f.name, err)
	}
	return f.note, nil
}

// find rereads the folder and returns the note of an id.
func (s *Store) find(ctx context.Context, id string) (*file, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read note: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lookup(id)
}

func (s *Store) lookup(id string) (*file, error) {
	files, _, err := s.scan()
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.note.ID == id {
			return f, nil
		}
	}
	return nil, fmt.Errorf("%w %s", ports.ErrNoteNotFound, id)
}

// read rereads every note of the folder.
func (s *Store) read(ctx context.Context) ([]*file, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read notes: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	files, _, err := s.scan()
	return files, err
}

// scan reads the notes of the folder, in the order of their file names, and
// returns the names of every entry, in lowercase (the file system may ignore
// the case). A missing folder holds no note. Hidden files are not notes. Two
// files with the same id: the first keeps it, the other gets the id derived
// from its file name.
func (s *Store) scan() ([]*file, map[string]bool, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		// Windows reports a file in place of the folder as missing.
		if _, statErr := os.Stat(s.dir); statErr == nil {
			return nil, nil, fmt.Errorf("cannot read the notes folder: %s is not a folder", s.dir)
		}
		return nil, map[string]bool{}, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read the notes folder: %w", err)
	}
	names := make(map[string]bool, len(entries))
	seen := map[string]bool{}
	var files []*file
	for _, e := range entries {
		names[strings.ToLower(e.Name())] = true
		if !isNote(e) {
			continue
		}
		f, err := s.load(e.Name())
		if err != nil {
			return nil, nil, err
		}
		for k := 1; seen[f.note.ID]; k++ {
			f.note.ID = derivedID(fmt.Sprintf("%s#%d", f.name, k))
		}
		seen[f.note.ID] = true
		files = append(files, f)
	}
	return files, names, nil
}

func isNote(e fs.DirEntry) bool {
	name := e.Name()
	return e.Type().IsRegular() && !strings.HasPrefix(name, ".") && strings.EqualFold(filepath.Ext(name), ".md")
}

func (s *Store) load(name string) (*file, error) {
	path := filepath.Join(s.dir, name)
	data, err := os.ReadFile(path) //nolint:gosec // G304: a name listed from the notes folder, never one from the agent
	if err != nil {
		return nil, fmt.Errorf("cannot read the note %s: %w", name, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the note %s: %w", name, err)
	}
	return parse(name, string(data), info.ModTime().Truncate(time.Second)), nil
}

// save writes a note file atomically, keeping the mode of an existing file.
func (s *Store) save(f *file) error {
	path := filepath.Join(s.dir, f.name)
	perm := fs.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("cannot create the notes folder: %w", err)
	}
	data, err := f.render()
	if err != nil {
		return err
	}
	if err := writeAtomic(path, data, perm); err != nil {
		return fmt.Errorf("cannot write the note %s: %w", f.name, err)
	}
	return nil
}

var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newID draws an id no note of the folder has: "n" and 8 base32 characters.
func (s *Store) newID(files []*file) (string, error) {
	taken := make(map[string]bool, len(files))
	for _, f := range files {
		taken[f.note.ID] = true
	}
	buf := make([]byte, 5)
	for {
		if _, err := io.ReadFull(s.random, buf); err != nil {
			return "", fmt.Errorf("cannot draw a note id: %w", err)
		}
		if id := "n" + strings.ToLower(idEncoding.EncodeToString(buf)); !taken[id] {
			return id, nil
		}
	}
}

// later is the update date of a write: now, or a second after the previous
// date when now is not after it (two writes in the same second, a clock set
// back). The dates have whole seconds; each write gives a new one, which a
// conditional update (ports.NoteUpdate.IfUpdated) relies on.
func later(now, previous time.Time) time.Time {
	if now.After(previous) {
		return now
	}
	return previous.Truncate(time.Second).Add(time.Second)
}

// cleanTitle trims a title and refuses an empty one or one on several lines.
func cleanTitle(s string) (string, error) {
	if strings.ContainsAny(s, "\r\n") {
		return "", fmt.Errorf("%w: the title must be one line", ports.ErrNoteInvalid)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("%w: the title is empty", ports.ErrNoteInvalid)
	}
	return s, nil
}

// appendParagraph adds a paragraph at the end of a body, after a blank line.
func appendParagraph(body, text string) string {
	text = strings.Trim(text, "\r\n") + "\n"
	body = strings.TrimRight(body, "\r\n")
	if body == "" {
		return text
	}
	return body + "\n\n" + text
}
