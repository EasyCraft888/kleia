// Package agentfiles keeps the user's own agents (E39-3, ADR 0061): one
// profile file per agent, "<name>.md" in the "agents" folder of the
// configuration folder, readable by the user alone (folder 0700, files
// 0600), each written atomically (a temporary file renamed over it).
//
// The folder is read at each List, every file again: a file edited outside
// the application counts from the next call. The folder holds a handful of
// files of at most agentprofile.MaxSize bytes, read only when the
// assistant lists its tools or delegates, so no cache is kept; a cache
// keyed on modification times would miss a rewrite within the clock's
// resolution.
package agentfiles

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// FolderName is the folder of the user's agents in the configuration
// folder.
const FolderName = "agents"

// ext is the extension of an agent file.
const ext = ".md"

// Store is the user's agents folder; it implements ports.AgentStore.
type Store struct {
	dir string
	// forbidden are the tools a sub-agent never gets, refused on load and
	// on save.
	forbidden []string
	// mu orders the application's own writes; an edit outside it is read
	// as it is found.
	mu sync.Mutex
}

var _ ports.AgentStore = (*Store)(nil)

// New is the store of the agents folder dir, refusing the forbidden tools.
func New(dir string, forbidden []string) *Store {
	return &Store{dir: dir, forbidden: append([]string(nil), forbidden...)}
}

// List implements ports.AgentStore: every "*.md" file of the folder, by
// file name, a missing folder being none. A file is checked for its format,
// its name (the file's) and the tools a sub-agent never gets; whether its
// tools exist now is the delegation's.
func (s *Store) List(_ context.Context) ([]ports.AgentEntry, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agents: %w", err)
	}
	var out []ports.AgentEntry
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ext)
		if !ok || strings.HasPrefix(e.Name(), ".") || !e.Type().IsRegular() {
			continue
		}
		p, err := s.read(name)
		entry := ports.AgentEntry{Name: name, Profile: p}
		if err != nil {
			// A file that cannot be read is listed too, as internal.
			if _, ok := errcode.As(err); !ok {
				err = errcode.Wrap(errcode.Internal, err)
			}
			entry = ports.AgentEntry{Name: name, Err: err}
		}
		out = append(out, entry)
	}
	return out, nil
}

// read reads and checks the file of the agent name.
func (s *Store) read(name string) (agentprofile.Profile, error) {
	f, err := os.Open(s.path(name))
	if err != nil {
		return agentprofile.Profile{}, fmt.Errorf("agents: %w", err)
	}
	defer func() { _ = f.Close() }()
	// One byte over the limit is enough for Parse to refuse it.
	content, err := io.ReadAll(io.LimitReader(f, agentprofile.MaxSize+1))
	if err != nil {
		return agentprofile.Profile{}, fmt.Errorf("agents: %w", err)
	}
	p, err := agentprofile.Parse(content)
	if err != nil {
		return agentprofile.Profile{}, err //nolint:wrapcheck // already coded
	}
	if p.Name != name {
		return agentprofile.Profile{}, refuse(errcode.AgentProfileInvalidName, "name", name)
	}
	if err := agentprofile.Validate(p, nil, s.forbidden); err != nil {
		return agentprofile.Profile{}, err //nolint:wrapcheck // already coded
	}
	return p, nil
}

// Create implements ports.AgentStore.
func (s *Store) Create(_ context.Context, p agentprofile.Profile) error {
	if err := agentprofile.Validate(p, nil, s.forbidden); err != nil {
		return err //nolint:wrapcheck // already coded
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exists(p.Name) {
		return refuse(errcode.AgentProfileDuplicateName, "name", p.Name)
	}
	return s.write(p)
}

// Update implements ports.AgentStore: the new file is written before the
// old one of a renamed agent is removed.
func (s *Store) Update(_ context.Context, name string, p agentprofile.Profile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.exists(name) {
		return refuse(errcode.AgentProfileNotFound, "name", name)
	}
	if err := agentprofile.Validate(p, nil, s.forbidden); err != nil {
		return err //nolint:wrapcheck // already coded
	}
	if p.Name != name && s.exists(p.Name) {
		return refuse(errcode.AgentProfileDuplicateName, "name", p.Name)
	}
	if err := s.write(p); err != nil {
		return err
	}
	if p.Name != name {
		if err := os.Remove(s.path(name)); err != nil {
			return fmt.Errorf("agents: %w", err)
		}
	}
	return nil
}

// Delete implements ports.AgentStore.
func (s *Store) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.exists(name) {
		return refuse(errcode.AgentProfileNotFound, "name", name)
	}
	if err := os.Remove(s.path(name)); err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	return nil
}

// exists: name is a file name of the folder (never a path) and its agent
// file is there.
func (s *Store) exists(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return false
	}
	info, err := os.Lstat(s.path(name))
	return err == nil && info.Mode().IsRegular()
}

func (s *Store) path(name string) string { return filepath.Join(s.dir, name+ext) }

// write replaces the file of p in one go, through a temporary file of the
// folder.
func (s *Store) write(p agentprofile.Profile) error {
	content, err := agentprofile.Format(p)
	if err != nil {
		return err //nolint:wrapcheck // agentprofile's own
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	// MkdirAll leaves an existing folder as it is, the umask a new one.
	if err := os.Chmod(s.dir, 0o700); err != nil { //nolint:gosec // G302: a folder, searchable by its owner alone
		return fmt.Errorf("agents: %w", err)
	}
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	tmp := filepath.Join(s.dir, "."+p.Name+"-"+hex.EncodeToString(b[:]))
	if err := writeSynced(tmp, content); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path(p.Name)); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("agents: %w", err)
	}
	return nil
}

func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: a file of the agents folder
	if err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("agents: %w", err)
	}
	return nil
}

// refuse is a coded refusal of the store.
func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("agents: %w", errcode.New(code, params...))
}
