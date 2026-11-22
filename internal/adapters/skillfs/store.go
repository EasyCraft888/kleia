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
	dir     string
	changed func()
	mu      sync.Mutex
}

var _ ports.SkillStore = (*Store)(nil)

// New creates the store.
func New(d Deps) *Store {
	if d.Changed == nil {
		d.Changed = func() {}
	}
	return &Store{dir: d.Dir, changed: d.Changed}
}

// entry is the state of one skill.
type entry struct {
	Enabled    bool              `json:"enabled"`
	Origin     ports.SkillOrigin `json:"origin"`
	Source     string            `json:"source,omitempty"`
	ImportedAt *time.Time        `json:"imported_at,omitempty"`
}

// List implements ports.SkillStore.
func (s *Store) List(context.Context) ([]ports.SkillInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readState()
	if err != nil {
		return nil, err
	}
	dirs, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []ports.SkillInfo{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("skills: %w", err)
	}
	out := []ports.SkillInfo{}
	for _, d := range dirs {
		if !d.IsDir() || validName(d.Name()) != nil {
			continue
		}
		pkg, err := s.read(d.Name())
		if err != nil {
			continue // a folder that breaks the format is not a skill
		}
		out = append(out, info(pkg, state[d.Name()]))
	}
	return out, nil
}

// Get implements ports.SkillStore.
func (s *Store) Get(_ context.Context, name string) (ports.Skill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validName(name); err != nil {
		return ports.Skill{}, err
	}
	state, err := s.readState()
	if err != nil {
		return ports.Skill{}, err
	}
	pkg, err := s.read(name)
	if err != nil {
		return ports.Skill{}, err
	}
	return ports.Skill{
		SkillInfo:    info(pkg, state[name]),
		ManifestFile: pkg.ManifestFile,
		Instructions: pkg.Instructions,
		Files:        pkg.Resources,
	}, nil
}

// Create implements ports.SkillStore.
func (s *Store) Create(_ context.Context, n ports.NewSkill) (ports.SkillInfo, error) {
	pkg, err := parse(n.Files)
	if err != nil {
		return ports.SkillInfo{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readState()
	if err != nil {
		return ports.SkillInfo{}, err
	}
	name := pkg.Manifest.Name
	if s.exists(name) {
		return ports.SkillInfo{}, refuse(errcode.SkillsDuplicate, "name", name)
	}
	if err := s.write(name, pkg); err != nil {
		return ports.SkillInfo{}, err
	}
	e := entry{Enabled: n.Enabled, Origin: n.Origin, Source: n.Source}
	if e.Origin != ports.SkillCreated {
		e.Origin = ports.SkillImported
	}
	if !n.ImportedAt.IsZero() {
		at := n.ImportedAt.UTC()
		e.ImportedAt = &at
	}
	state[name] = e
	if err := s.writeState(state); err != nil {
		return ports.SkillInfo{}, err
	}
	s.changed()
	return info(pkg, e), nil
}

// Update implements ports.SkillStore.
func (s *Store) Update(_ context.Context, name string, files []ports.SkillFile) (ports.SkillInfo, error) {
	if err := validName(name); err != nil {
		return ports.SkillInfo{}, err
	}
	pkg, err := parse(files)
	if err != nil {
		return ports.SkillInfo{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readState()
	if err != nil {
		return ports.SkillInfo{}, err
	}
	if !s.exists(name) {
		return ports.SkillInfo{}, refuse(errcode.SkillsNotFound, "name", name)
	}
	renamed := pkg.Manifest.Name
	if renamed != name && s.exists(renamed) {
		return ports.SkillInfo{}, refuse(errcode.SkillsDuplicate, "name", renamed)
	}
	if err := s.replace(name, renamed, pkg); err != nil {
		return ports.SkillInfo{}, err
	}
	e := stateOf(state[name])
	delete(state, name)
	state[renamed] = e
	if err := s.writeState(state); err != nil {
		return ports.SkillInfo{}, err
	}
	s.changed()
	return info(pkg, e), nil
}

// Delete implements ports.SkillStore.
func (s *Store) Delete(_ context.Context, name string) error {
	if err := validName(name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readState()
	if err != nil {
		return err
	}
	if !s.exists(name) {
		return refuse(errcode.SkillsNotFound, "name", name)
	}
	if err := os.RemoveAll(filepath.Join(s.dir, name)); err != nil {
		return fmt.Errorf("skills: delete: %w", err)
	}
	delete(state, name)
	if err := s.writeState(state); err != nil {
		return err
	}
	s.changed()
	return nil
}

// SetEnabled implements ports.SkillStore.
func (s *Store) SetEnabled(_ context.Context, name string, enabled bool) error {
	if err := validName(name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readState()
	if err != nil {
		return err
	}
	if _, err := s.read(name); err != nil {
		return err
	}
	e := stateOf(state[name])
	e.Enabled = enabled
	state[name] = e
	if err := s.writeState(state); err != nil {
		return err
	}
	s.changed()
	return nil
}

// stateOf is the state of a skill: a folder without one is imported and
// disabled.
func stateOf(e entry) entry {
	if e.Origin == "" {
		return entry{Origin: ports.SkillImported}
	}
	return e
}

func info(pkg skill.Package, e entry) ports.SkillInfo {
	st := stateOf(e)
	i := ports.SkillInfo{
		Manifest:  pkg.Manifest,
		Enabled:   st.Enabled,
		Origin:    st.Origin,
		Source:    st.Source,
		Resources: pkg.Paths(),
		Size:      pkg.Size,
	}
	if st.ImportedAt != nil {
		i.ImportedAt = *st.ImportedAt
	}
	return i
}

func (s *Store) exists(name string) bool {
	fi, err := os.Lstat(filepath.Join(s.dir, name))
	return err == nil && fi.IsDir()
}

// read reads and checks the skill of a folder. A skill whose manifest names
// another folder is refused.
func (s *Store) read(name string) (skill.Package, error) {
	dir := filepath.Join(s.dir, name)
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() {
		return skill.Package{}, refuse(errcode.SkillsNotFound, "name", name)
	}
	files, err := ReadFolder(dir)
	if err != nil {
		return skill.Package{}, err
	}
	pkg, err := parse(files)
	if err != nil {
		return skill.Package{}, err
	}
	if pkg.Manifest.Name != name {
		return skill.Package{}, refuse(errcode.SkillsInvalidName, "name", pkg.Manifest.Name)
	}
	return pkg, nil
}

// ReadFolder reads the files of a skill folder, for skill.Parse. Hidden
// files and __MACOSX are left out; a symbolic link or a special file refuses
// the folder, and reading stops past the limits of a skill, so a huge folder
// is never read whole.
func ReadFolder(dir string) ([]ports.SkillFile, error) {
	var files []ports.SkillFile
	var total int64
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("skills: read: %w", err)
		}
		if p == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return fmt.Errorf("skills: read: %w", err)
		}
		rel = filepath.ToSlash(rel)
		if skill.Skipped(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if strings.Count(rel, "/")+1 > skill.MaxDepth {
				return refuse(errcode.SkillsTooLarge, "limit", skill.LimitDepth, "path", rel)
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return refuse(errcode.SkillsInvalidFile, "path", rel)
		}
		fi, err := d.Info()
		if err != nil {
			return fmt.Errorf("skills: read: %w", err)
		}
		if len(files) >= skill.MaxFiles {
			return refuse(errcode.SkillsTooLarge, "limit", skill.LimitFiles)
		}
		limit := int64(skill.MaxFileSize)
		if rel == skill.ManifestFile {
			limit = skill.MaxInstructions + 8<<10 // body plus a front matter
		}
		if fi.Size() > limit {
			if rel == skill.ManifestFile {
				return refuse(errcode.SkillsTooLarge, "limit", skill.LimitInstructions, "path", rel)
			}
			return refuse(errcode.SkillsTooLarge, "limit", skill.LimitFile, "path", rel)
		}
		if total += fi.Size(); total > skill.MaxTotalSize {
			return refuse(errcode.SkillsTooLarge, "limit", skill.LimitTotal)
		}
		content, err := os.ReadFile(p) //nolint:gosec // G304: a file of the skill folder, checked above
		if err != nil {
			return fmt.Errorf("skills: read: %w", err)
		}
		files = append(files, ports.SkillFile{Path: rel, Content: content})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("skills: %w", err)
	}
	return files, nil
}

// write writes a new skill folder through a temporary folder.
func (s *Store) write(name string, pkg skill.Package) error {
	tmp, err := s.stage(pkg)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, name)); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("skills: write: %w", err)
	}
	return nil
}

// replace swaps the folder of a skill for a new one, possibly under a new
// name: the old folder is moved aside, then removed once the new one is in
// place.
func (s *Store) replace(name, renamed string, pkg skill.Package) error {
	tmp, err := s.stage(pkg)
	if err != nil {
		return err
	}
	old := filepath.Join(s.dir, "."+name+".old-"+suffix())
	if err := os.Rename(filepath.Join(s.dir, name), old); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("skills: write: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, renamed)); err != nil {
		_ = os.Rename(old, filepath.Join(s.dir, name))
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("skills: write: %w", err)
	}
	_ = os.RemoveAll(old)
	return nil
}

// stage writes the files of a skill into a temporary, hidden folder of the
// skills folder and returns it.
func (s *Store) stage(pkg skill.Package) (string, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", fmt.Errorf("skills: folder: %w", err)
	}
	tmp, err := os.MkdirTemp(s.dir, ".new-")
	if err != nil {
		return "", fmt.Errorf("skills: write: %w", err)
	}
	files := append([]ports.SkillFile{{Path: skill.ManifestFile, Content: []byte(pkg.ManifestFile)}}, pkg.Resources...)
	for _, f := range files {
		p := filepath.Join(tmp, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			_ = os.RemoveAll(tmp)
			return "", fmt.Errorf("skills: write: %w", err)
		}
		if err := writeSynced(p, f.Content); err != nil {
			_ = os.RemoveAll(tmp)
			return "", err
		}
	}
	return tmp, nil
}

func (s *Store) readState() (map[string]entry, error) {
	state := map[string]entry{}
	data, err := os.ReadFile(filepath.Join(s.dir, StateFile))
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

func (s *Store) writeState(state map[string]entry) error {
	names := make([]string, 0, len(state))
	for n := range state {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if !s.exists(n) {
			delete(state, n)
		}
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("skills: state: %w", err)
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("skills: folder: %w", err)
	}
	path := filepath.Join(s.dir, StateFile)
	tmp := filepath.Join(s.dir, "."+StateFile+"-"+suffix())
	if err := writeSynced(tmp, append(data, '\n')); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("skills: state: %w", err)
	}
	return nil
}

func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: a path of the skills folder
	if err != nil {
		return fmt.Errorf("skills: write: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("skills: write: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("skills: write: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("skills: write: %w", err)
	}
	return nil
}

func suffix() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// refuse is a refusal of the store: an error code and its parameters.
func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("skills: %w", errcode.New(code, params...))
}

func validName(name string) error {
	if err := skill.ValidName(name); err != nil {
		return fmt.Errorf("skills: %w", err)
	}
	return nil
}

func parse(files []ports.SkillFile) (skill.Package, error) {
	pkg, err := skill.Parse(files)
	if err != nil {
		return skill.Package{}, fmt.Errorf("skills: %w", err)
	}
	return pkg, nil
}
