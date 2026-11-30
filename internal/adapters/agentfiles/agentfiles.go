// Package agentfiles keeps the user's own agents (E39-3, ADR 0063): one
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

// extension is the extension of an agent file.
const extension = ".md"

// Store is the user's agents folder; it implements ports.AgentStore.
type Store struct {
	directory string
	// forbidden are the tools a sub-agent never gets, refused on load and
	// on save.
	forbidden []string
	// mu orders the application's own writes; an edit outside it is read
	// as it is found.
	mu sync.Mutex
}

var _ ports.AgentStore = (*Store)(nil)

// New is the store of the agents folder dir, refusing the forbidden tools.
func New(directory string, forbidden []string) *Store {
	return &Store{directory: directory, forbidden: append([]string(nil), forbidden...)}
}

// List implements ports.AgentStore: every "*.md" file of the folder, by
// file name, a missing folder being none. A file is checked for its format,
// its name (the file's) and the tools a sub-agent never gets; whether its
// tools exist now is the delegation's.
func (store *Store) List(_ context.Context) ([]ports.AgentEntry, error) {
	entries, err := os.ReadDir(store.directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agents: %w", err)
	}
	var out []ports.AgentEntry
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), extension)
		if !ok || strings.HasPrefix(entry.Name(), ".") || !entry.Type().IsRegular() {
			continue
		}
		profile, err := store.read(name)
		entry := ports.AgentEntry{Name: name, Profile: profile}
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
func (store *Store) read(name string) (agentprofile.Profile, error) {
	file, err := os.Open(store.path(name))
	if err != nil {
		return agentprofile.Profile{}, fmt.Errorf("agents: %w", err)
	}
	defer func() { _ = file.Close() }()
	// One byte over the limit is enough for Parse to refuse it.
	content, err := io.ReadAll(io.LimitReader(file, agentprofile.MaxSize+1))
	if err != nil {
		return agentprofile.Profile{}, fmt.Errorf("agents: %w", err)
	}
	profile, err := agentprofile.Parse(content)
	if err != nil {
		return agentprofile.Profile{}, err //nolint:wrapcheck // already coded
	}
	if profile.Name != name {
		return agentprofile.Profile{}, refuse(errcode.AgentProfileInvalidName, "name", name)
	}
	if err := agentprofile.Validate(profile, nil, store.forbidden); err != nil {
		return agentprofile.Profile{}, err //nolint:wrapcheck // already coded
	}
	return profile, nil
}

// Create implements ports.AgentStore.
func (store *Store) Create(_ context.Context, profile agentprofile.Profile) error {
	if err := agentprofile.Validate(profile, nil, store.forbidden); err != nil {
		return err //nolint:wrapcheck // already coded
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.exists(profile.Name) {
		return refuse(errcode.AgentProfileDuplicateName, "name", profile.Name)
	}
	return store.write(profile)
}

// Update implements ports.AgentStore: the new file is written before the
// old one of a renamed agent is removed.
func (store *Store) Update(_ context.Context, name string, profile agentprofile.Profile) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if !store.exists(name) {
		return refuse(errcode.AgentProfileNotFound, "name", name)
	}
	if err := agentprofile.Validate(profile, nil, store.forbidden); err != nil {
		return err //nolint:wrapcheck // already coded
	}
	if profile.Name != name && store.exists(profile.Name) {
		return refuse(errcode.AgentProfileDuplicateName, "name", profile.Name)
	}
	if err := store.write(profile); err != nil {
		return err
	}
	if profile.Name != name {
		if err := os.Remove(store.path(name)); err != nil {
			return fmt.Errorf("agents: %w", err)
		}
	}
	return nil
}

// Delete implements ports.AgentStore.
func (store *Store) Delete(_ context.Context, name string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if !store.exists(name) {
		return refuse(errcode.AgentProfileNotFound, "name", name)
	}
	if err := os.Remove(store.path(name)); err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	return nil
}

// exists: name is a file name of the folder (never a path) and its agent
// file is there.
func (store *Store) exists(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return false
	}
	info, err := os.Lstat(store.path(name))
	return err == nil && info.Mode().IsRegular()
}

func (store *Store) path(name string) string { return filepath.Join(store.directory, name+extension) }

// write replaces the file of profile in one go, through a temporary file of the
// folder.
func (store *Store) write(profile agentprofile.Profile) error {
	content, err := agentprofile.Format(profile)
	if err != nil {
		return err //nolint:wrapcheck // agentprofile's own
	}
	if err := os.MkdirAll(store.directory, 0o700); err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	// MkdirAll leaves an existing folder as it is, the umask a new one.
	if err := os.Chmod(store.directory, 0o700); err != nil { //nolint:gosec // G302: a folder, searchable by its owner alone
		return fmt.Errorf("agents: %w", err)
	}
	var random [6]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	temporary := filepath.Join(store.directory, "."+profile.Name+"-"+hex.EncodeToString(random[:]))
	if err := writeSynced(temporary, content); err != nil {
		return err
	}
	if err := os.Rename(temporary, store.path(profile.Name)); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("agents: %w", err)
	}
	return nil
}

func writeSynced(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: a file of the agents folder
	if err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("agents: %w", err)
	}
	return nil
}

// refuse is a coded refusal of the store.
func refuse(code errcode.Code, parameters ...string) error {
	return fmt.Errorf("agents: %w", errcode.New(code, parameters...))
}
