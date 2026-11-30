// Package skillfs is the first adapter of ports.SkillStore (ADR 0017): one
// folder per skill in the skills folder of the application's data folder
// (FolderName in appdirs.Dirs.Data), readable and editable by hand, plus
// Kleia's own state in StateFile (enabled, origin, source of an import),
// never written into the user's SKILL.md.
//
// Every call rereads the folder, so a hand edit is always seen. A folder
// without a state entry (copied by hand) counts as imported and disabled. A
// skill is written to a temporary folder of the skills folder, then renamed:
// it is never half-written.
package skillfs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// FolderName is the skills folder, in the application's data folder.
const FolderName = "skills"

// StateFile holds Kleia's state of the skills, in the skills folder.
const StateFile = "state.json"

// Deps are the adapter's dependencies.
type Deps struct {
	// Dir is the skills folder, created on the first write.
	Dir string
	// Changed is called after every successful write (optional).
	Changed func()
}

// Store is the skills folder. Its mutex keeps two calls from interleaving
// their read and write.
type Store struct {
	directory string
	changed   func()
	mu        sync.Mutex
}

var _ ports.SkillStore = (*Store)(nil)

// New creates the store.
func New(dependencies Deps) *Store {
	if dependencies.Changed == nil {
		dependencies.Changed = func() {}
	}
	return &Store{directory: dependencies.Dir, changed: dependencies.Changed}
}

// entry is the state of one skill.
type entry struct {
	Enabled    bool              `json:"enabled"`
	Origin     ports.SkillOrigin `json:"origin"`
	Source     string            `json:"source,omitempty"`
	ImportedAt *time.Time        `json:"imported_at,omitempty"`
}

// List implements ports.SkillStore.
func (store *Store) List(context.Context) ([]ports.SkillInfo, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	state, err := store.readState()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(store.directory)
	if errors.Is(err, fs.ErrNotExist) {
		return []ports.SkillInfo{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skills: %w", err)
	}
	out := []ports.SkillInfo{}
	for _, entry := range entries {
		if !entry.IsDir() || validName(entry.Name()) != nil {
			continue
		}
		skillPackage, err := store.read(entry.Name())
		if err != nil {
			continue // a folder that breaks the format is not a skill
		}
		out = append(out, info(skillPackage, state[entry.Name()]))
	}
	return out, nil
}

// Get implements ports.SkillStore.
func (store *Store) Get(_ context.Context, name string) (ports.Skill, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := validName(name); err != nil {
		return ports.Skill{}, err
	}
	state, err := store.readState()
	if err != nil {
		return ports.Skill{}, err
	}
	skillPackage, err := store.read(name)
	if err != nil {
		return ports.Skill{}, err
	}
	return ports.Skill{
		SkillInfo:    info(skillPackage, state[name]),
		ManifestFile: skillPackage.ManifestFile,
		Instructions: skillPackage.Instructions,
		Files:        skillPackage.Resources,
	}, nil
}

// Create implements ports.SkillStore.
func (store *Store) Create(_ context.Context, skill ports.NewSkill) (ports.SkillInfo, error) {
	skillPackage, err := parse(skill.Files)
	if err != nil {
		return ports.SkillInfo{}, err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	state, err := store.readState()
	if err != nil {
		return ports.SkillInfo{}, err
	}
	name := skillPackage.Manifest.Name
	if store.exists(name) {
		return ports.SkillInfo{}, refuse(errcode.SkillsDuplicate, "name", name)
	}
	if err := store.write(name, skillPackage); err != nil {
		return ports.SkillInfo{}, err
	}
	skillState := entry{Enabled: skill.Enabled, Origin: skill.Origin, Source: skill.Source}
	if skillState.Origin != ports.SkillCreated {
		skillState.Origin = ports.SkillImported
	}
	if !skill.ImportedAt.IsZero() {
		imported := skill.ImportedAt.UTC()
		skillState.ImportedAt = &imported
	}
	state[name] = skillState
	if err := store.writeState(state); err != nil {
		return ports.SkillInfo{}, err
	}
	store.changed()
	return info(skillPackage, skillState), nil
}

// Update implements ports.SkillStore.
func (store *Store) Update(_ context.Context, name string, files []ports.SkillFile) (ports.SkillInfo, error) {
	if err := validName(name); err != nil {
		return ports.SkillInfo{}, err
	}
	skillPackage, err := parse(files)
	if err != nil {
		return ports.SkillInfo{}, err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	state, err := store.readState()
	if err != nil {
		return ports.SkillInfo{}, err
	}
	if !store.exists(name) {
		return ports.SkillInfo{}, refuse(errcode.SkillsNotFound, "name", name)
	}
	renamed := skillPackage.Manifest.Name
	if renamed != name && store.exists(renamed) {
		return ports.SkillInfo{}, refuse(errcode.SkillsDuplicate, "name", renamed)
	}
	if err := store.replace(name, renamed, skillPackage); err != nil {
		return ports.SkillInfo{}, err
	}
	skillState := stateOf(state[name])
	delete(state, name)
	state[renamed] = skillState
	if err := store.writeState(state); err != nil {
		return ports.SkillInfo{}, err
	}
	store.changed()
	return info(skillPackage, skillState), nil
}

// Delete implements ports.SkillStore.
func (store *Store) Delete(_ context.Context, name string) error {
	if err := validName(name); err != nil {
		return err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	state, err := store.readState()
	if err != nil {
		return err
	}
	if !store.exists(name) {
		return refuse(errcode.SkillsNotFound, "name", name)
	}
	if err := os.RemoveAll(filepath.Join(store.directory, name)); err != nil {
		return fmt.Errorf("skills: delete: %w", err)
	}
	delete(state, name)
	if err := store.writeState(state); err != nil {
		return err
	}
	store.changed()
	return nil
}

// SetEnabled implements ports.SkillStore.
func (store *Store) SetEnabled(_ context.Context, name string, enabled bool) error {
	if err := validName(name); err != nil {
		return err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	state, err := store.readState()
	if err != nil {
		return err
	}
	if _, err := store.read(name); err != nil {
		return err
	}
	skillState := stateOf(state[name])
	skillState.Enabled = enabled
	state[name] = skillState
	if err := store.writeState(state); err != nil {
		return err
	}
	store.changed()
	return nil
}

// stateOf is the state of a skill: a folder without one is imported and
// disabled.
func stateOf(skillState entry) entry {
	if skillState.Origin == "" {
		return entry{Origin: ports.SkillImported}
	}
	return skillState
}

func info(skillPackage skill.Package, stored entry) ports.SkillInfo {
	skillState := stateOf(stored)
	info := ports.SkillInfo{
		Manifest:  skillPackage.Manifest,
		Enabled:   skillState.Enabled,
		Origin:    skillState.Origin,
		Source:    skillState.Source,
		Resources: skillPackage.Paths(),
		Size:      skillPackage.Size,
	}
	if skillState.ImportedAt != nil {
		info.ImportedAt = *skillState.ImportedAt
	}
	return info
}

func (store *Store) exists(name string) bool {
	info, err := os.Lstat(filepath.Join(store.directory, name))
	return err == nil && info.IsDir()
}

// read reads and checks the skill of a folder. A skill whose manifest names
// another folder is refused.
func (store *Store) read(name string) (skill.Package, error) {
	directory := filepath.Join(store.directory, name)
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() {
		return skill.Package{}, refuse(errcode.SkillsNotFound, "name", name)
	}
	files, err := ReadFolder(directory)
	if err != nil {
		return skill.Package{}, err
	}
	skillPackage, err := parse(files)
	if err != nil {
		return skill.Package{}, err
	}
	if skillPackage.Manifest.Name != name {
		return skill.Package{}, refuse(errcode.SkillsInvalidName, "name", skillPackage.Manifest.Name)
	}
	return skillPackage, nil
}

// ReadFolder reads the files of a skill folder, for skill.Parse. Hidden
// files and __MACOSX are left out; a symbolic link or a special file refuses
// the folder, and reading stops past the limits of a skill, so a huge folder
// is never read whole.
func ReadFolder(directory string) ([]ports.SkillFile, error) {
	var files []ports.SkillFile
	var total int64
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("skills: read: %w", err)
		}
		if path == directory {
			return nil
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return fmt.Errorf("skills: read: %w", err)
		}
		relative = filepath.ToSlash(relative)
		if skill.Skipped(relative) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			if strings.Count(relative, "/")+1 > skill.MaxDepth {
				return refuse(errcode.SkillsTooLarge, "limit", skill.LimitDepth, "path", relative)
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return refuse(errcode.SkillsInvalidFile, "path", relative)
		}
		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("skills: read: %w", err)
		}
		if len(files) >= skill.MaxFiles {
			return refuse(errcode.SkillsTooLarge, "limit", skill.LimitFiles)
		}
		limit := int64(skill.MaxFileSize)
		if relative == skill.ManifestFile {
			limit = skill.MaxInstructions + 8<<10 // body plus a front matter
		}
		if info.Size() > limit {
			if relative == skill.ManifestFile {
				return refuse(errcode.SkillsTooLarge, "limit", skill.LimitInstructions, "path", relative)
			}
			return refuse(errcode.SkillsTooLarge, "limit", skill.LimitFile, "path", relative)
		}
		if total += info.Size(); total > skill.MaxTotalSize {
			return refuse(errcode.SkillsTooLarge, "limit", skill.LimitTotal)
		}
		content, err := os.ReadFile(path) //nolint:gosec // G304: a file of the skill folder, checked above
		if err != nil {
			return fmt.Errorf("skills: read: %w", err)
		}
		files = append(files, ports.SkillFile{Path: relative, Content: content})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("skills: %w", err)
	}
	return files, nil
}

// write writes a new skill folder through a temporary folder.
func (store *Store) write(name string, skillPackage skill.Package) error {
	temporary, err := store.stage(skillPackage)
	if err != nil {
		return err
	}
	if err := os.Rename(temporary, filepath.Join(store.directory, name)); err != nil {
		_ = os.RemoveAll(temporary)
		return fmt.Errorf("skills: write: %w", err)
	}
	return nil
}

// replace swaps the folder of a skill for a new one, possibly under a new
// name: the old folder is moved aside, then removed once the new one is in
// place.
func (store *Store) replace(name, renamed string, skillPackage skill.Package) error {
	temporary, err := store.stage(skillPackage)
	if err != nil {
		return err
	}
	old := filepath.Join(store.directory, "."+name+".old-"+suffix())
	if err := os.Rename(filepath.Join(store.directory, name), old); err != nil {
		_ = os.RemoveAll(temporary)
		return fmt.Errorf("skills: write: %w", err)
	}
	if err := os.Rename(temporary, filepath.Join(store.directory, renamed)); err != nil {
		_ = os.Rename(old, filepath.Join(store.directory, name))
		_ = os.RemoveAll(temporary)
		return fmt.Errorf("skills: write: %w", err)
	}
	_ = os.RemoveAll(old)
	return nil
}

// stage writes the files of a skill into a temporary, hidden folder of the
// skills folder and returns it.
func (store *Store) stage(skillPackage skill.Package) (string, error) {
	if err := os.MkdirAll(store.directory, 0o700); err != nil {
		return "", fmt.Errorf("skills: folder: %w", err)
	}
	temporary, err := os.MkdirTemp(store.directory, ".new-")
	if err != nil {
		return "", fmt.Errorf("skills: write: %w", err)
	}
	files := append([]ports.SkillFile{{Path: skill.ManifestFile, Content: []byte(skillPackage.ManifestFile)}}, skillPackage.Resources...)
	for _, file := range files {
		path := filepath.Join(temporary, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			_ = os.RemoveAll(temporary)
			return "", fmt.Errorf("skills: write: %w", err)
		}
		if err := writeSynced(path, file.Content); err != nil {
			_ = os.RemoveAll(temporary)
			return "", err
		}
	}
	return temporary, nil
}

func (store *Store) readState() (map[string]entry, error) {
	state := map[string]entry{}
	data, err := os.ReadFile(filepath.Join(store.directory, StateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skills: state: %w", err)
	}
	if err := json.Unmarshal(data, &state); err != nil {
		// An unreadable state file loses the state, never the skills: they
		// all count as imported and disabled until the user enables them.
		return map[string]entry{}, nil //nolint:nilerr // the state is lost on purpose
	}
	return state, nil
}

func (store *Store) writeState(state map[string]entry) error {
	names := make([]string, 0, len(state))
	for name := range state {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !store.exists(name) {
			delete(state, name)
		}
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("skills: state: %w", err)
	}
	if err := os.MkdirAll(store.directory, 0o700); err != nil {
		return fmt.Errorf("skills: folder: %w", err)
	}
	path := filepath.Join(store.directory, StateFile)
	temporary := filepath.Join(store.directory, "."+StateFile+"-"+suffix())
	if err := writeSynced(temporary, append(data, '\n')); err != nil {
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("skills: state: %w", err)
	}
	return nil
}

func writeSynced(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: a path of the skills folder
	if err != nil {
		return fmt.Errorf("skills: write: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return fmt.Errorf("skills: write: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("skills: write: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("skills: write: %w", err)
	}
	return nil
}

func suffix() string {
	var random [6]byte
	_, _ = rand.Read(random[:])
	return hex.EncodeToString(random[:])
}

// refuse is a refusal of the store: an error code and its parameters.
func refuse(code errcode.Code, parameters ...string) error {
	return fmt.Errorf("skills: %w", errcode.New(code, parameters...))
}

func validName(name string) error {
	if err := skill.ValidName(name); err != nil {
		return fmt.Errorf("skills: %w", err)
	}
	return nil
}

func parse(files []ports.SkillFile) (skill.Package, error) {
	skillPackage, err := skill.Parse(files)
	if err != nil {
		return skill.Package{}, fmt.Errorf("skills: %w", err)
	}
	return skillPackage, nil
}
