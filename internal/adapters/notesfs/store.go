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
	directory string
	now       func() time.Time
	random    io.Reader
	mu        sync.Mutex
}

var _ ports.NoteStore = (*Store)(nil)

// New creates the store of a notes folder.
func New(dependencies Deps) *Store {
	store := &Store{directory: dependencies.Dir, now: dependencies.Now, random: dependencies.Random}
	if store.now == nil {
		store.now = time.Now
	}
	if store.random == nil {
		store.random = rand.Reader
	}
	return store
}

// Create implements ports.NoteStore.
func (store *Store) Create(ctx context.Context, title, body string, project ports.ProjectID) (ports.Note, error) {
	title, err := cleanTitle(title)
	if err != nil {
		return ports.Note{}, err
	}
	if err := ctx.Err(); err != nil {
		return ports.Note{}, fmt.Errorf("create note: %w", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	files, names, err := store.scan()
	if err != nil {
		return ports.Note{}, err
	}
	id, err := store.newID(files)
	if err != nil {
		return ports.Note{}, err
	}
	now := store.now().Truncate(time.Second)
	file := &file{
		name: freeName(slug(title), names),
		note: ports.Note{ID: id, Title: title, Body: body, Created: now, Updated: now, Project: project},
	}
	if err := store.save(file); err != nil {
		return ports.Note{}, err
	}
	return file.note, nil
}

// Get implements ports.NoteStore.
func (store *Store) Get(ctx context.Context, id string) (ports.Note, error) {
	file, err := store.find(ctx, id)
	if err != nil {
		return ports.Note{}, err
	}
	return file.note, nil
}

// Update implements ports.NoteStore.
func (store *Store) Update(ctx context.Context, id string, change ports.NoteUpdate) (ports.Note, error) {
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
	store.mu.Lock()
	defer store.mu.Unlock()
	file, err := store.lookup(id)
	if err != nil {
		return ports.Note{}, err
	}
	if change.Within != nil && !change.Within.Admits(file.note.Project) {
		return ports.Note{}, fmt.Errorf("%w %s", ports.ErrNoteNotFound, id)
	}
	if change.IfUpdated != nil && !file.note.Updated.Equal(*change.IfUpdated) {
		return ports.Note{}, fmt.Errorf("%w: note %s", ports.ErrNoteConflict, id)
	}
	if change.Title != nil {
		file.note.Title = title
	}
	if change.Body != nil {
		file.note.Body = *change.Body
	}
	if change.Append != nil {
		file.note.Body = appendParagraph(file.note.Body, *change.Append)
	}
	if change.Project != nil {
		file.note.Project = *change.Project
	}
	file.note.Updated = later(store.now().Truncate(time.Second), file.note.Updated)
	if err := store.save(file); err != nil {
		return ports.Note{}, err
	}
	return file.note, nil
}

// List implements ports.NoteStore.
func (store *Store) List(ctx context.Context, filter ports.ProjectFilter) ([]ports.Note, error) {
	files, err := store.read(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ports.Note, 0, len(files))
	for _, file := range files {
		if filter.Admits(file.note.Project) {
			out = append(out, file.note)
		}
	}
	sort.SliceStable(out, func(left, right int) bool { return out[left].Updated.After(out[right].Updated) })
	return out, nil
}

// Search implements ports.NoteStore.
func (store *Store) Search(ctx context.Context, query string, filter ports.ProjectFilter) ([]ports.NoteHit, error) {
	needle := []rune(lower(strings.TrimSpace(query)))
	if len(needle) == 0 {
		return nil, fmt.Errorf("%w: the query is empty", ports.ErrNoteInvalid)
	}
	files, err := store.read(ctx)
	if err != nil {
		return nil, err
	}
	type scored struct {
		hit   ports.NoteHit
		title bool
	}
	var found []scored
	for _, file := range files {
		if !filter.Admits(file.note.Project) {
			continue
		}
		inTitle := index([]rune(lower(file.note.Title)), needle) >= 0
		snippet, inBody := snippet(file.note.Body, needle)
		if inTitle || inBody {
			found = append(found, scored{hit: ports.NoteHit{Note: file.note, Snippet: snippet}, title: inTitle})
		}
	}
	sort.SliceStable(found, func(left, right int) bool {
		if found[left].title != found[right].title {
			return found[left].title
		}
		return found[left].hit.Note.Updated.After(found[right].hit.Note.Updated)
	})
	out := make([]ports.NoteHit, 0, len(found))
	for _, match := range found {
		out = append(out, match.hit)
	}
	return out, nil
}

// Delete implements ports.NoteStore: the note's file is removed.
func (store *Store) Delete(ctx context.Context, id string, within ports.ProjectFilter) (ports.Note, error) {
	if err := ctx.Err(); err != nil {
		return ports.Note{}, fmt.Errorf("delete note: %w", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	file, err := store.lookup(id)
	if err != nil {
		return ports.Note{}, err
	}
	if !within.Admits(file.note.Project) {
		return ports.Note{}, fmt.Errorf("%w %s", ports.ErrNoteNotFound, id)
	}
	if err := os.Remove(filepath.Join(store.directory, file.name)); err != nil {
		return ports.Note{}, fmt.Errorf("cannot delete the note %s: %w", file.name, err)
	}
	return file.note, nil
}

// find rereads the folder and returns the note of an id.
func (store *Store) find(ctx context.Context, id string) (*file, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read note: %w", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.lookup(id)
}

func (store *Store) lookup(id string) (*file, error) {
	files, _, err := store.scan()
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if file.note.ID == id {
			return file, nil
		}
	}
	return nil, fmt.Errorf("%w %s", ports.ErrNoteNotFound, id)
}

// read rereads every note of the folder.
func (store *Store) read(ctx context.Context) ([]*file, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read notes: %w", err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	files, _, err := store.scan()
	return files, err
}

// scan reads the notes of the folder, in the order of their file names, and
// returns the names of every entry, in lowercase (the file system may ignore
// the case). A missing folder holds no note. Hidden files are not notes. Two
// files with the same id: the first keeps it, the other gets the id derived
// from its file name.
func (store *Store) scan() ([]*file, map[string]bool, error) {
	entries, err := os.ReadDir(store.directory)
	if errors.Is(err, fs.ErrNotExist) {
		// Windows reports a file in place of the folder as missing.
		if _, statErr := os.Stat(store.directory); statErr == nil {
			return nil, nil, fmt.Errorf("cannot read the notes folder: %s is not a folder", store.directory)
		}
		return nil, map[string]bool{}, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read the notes folder: %w", err)
	}
	names := make(map[string]bool, len(entries))
	seen := map[string]bool{}
	var files []*file
	for _, entry := range entries {
		names[strings.ToLower(entry.Name())] = true
		if !isNote(entry) {
			continue
		}
		file, err := store.load(entry.Name())
		if err != nil {
			return nil, nil, err
		}
		for suffix := 1; seen[file.note.ID]; suffix++ {
			file.note.ID = derivedID(fmt.Sprintf("%s#%d", file.name, suffix))
		}
		seen[file.note.ID] = true
		files = append(files, file)
	}
	return files, names, nil
}

func isNote(entry fs.DirEntry) bool {
	name := entry.Name()
	return entry.Type().IsRegular() && !strings.HasPrefix(name, ".") && strings.EqualFold(filepath.Ext(name), ".md")
}

func (store *Store) load(name string) (*file, error) {
	path := filepath.Join(store.directory, name)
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
func (store *Store) save(file *file) error {
	path := filepath.Join(store.directory, file.name)
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(store.directory, 0o700); err != nil {
		return fmt.Errorf("cannot create the notes folder: %w", err)
	}
	data, err := file.render()
	if err != nil {
		return err
	}
	if err := writeAtomic(path, data, mode); err != nil {
		return fmt.Errorf("cannot write the note %s: %w", file.name, err)
	}
	return nil
}

var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newID draws an id no note of the folder has: "n" and 8 base32 characters.
func (store *Store) newID(files []*file) (string, error) {
	taken := make(map[string]bool, len(files))
	for _, file := range files {
		taken[file.note.ID] = true
	}
	buffer := make([]byte, 5)
	for {
		if _, err := io.ReadFull(store.random, buffer); err != nil {
			return "", fmt.Errorf("cannot draw a note id: %w", err)
		}
		if id := "n" + strings.ToLower(idEncoding.EncodeToString(buffer)); !taken[id] {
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
func cleanTitle(title string) (string, error) {
	if strings.ContainsAny(title, "\r\n") {
		return "", fmt.Errorf("%w: the title must be one line", ports.ErrNoteInvalid)
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return "", fmt.Errorf("%w: the title is empty", ports.ErrNoteInvalid)
	}
	return title, nil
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
