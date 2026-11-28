package toolkitgrpc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// InstallationID is this installation's id, kept in path
// (appdirs.Dirs.Installation): a canonical lowercase UUID. A missing or
// invalid file is (re)written with a new random one (v4), readable by the
// user alone, through a temporary file renamed over it. The Kleia
// toolkit's gateway keeps one semantic index per installation (ADR 0084
// § Index): the id separates computers, it is no credential.
func InstallationID(path string) (string, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // the path is the data folder's, set by the composition root
	if err == nil {
		if id := strings.TrimSpace(string(raw)); canonicalUUID(id) {
			return id, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("installation id: %w", err)
	}
	id := uuid.NewString()
	if err := writeInstallation(path, id); err != nil {
		return "", fmt.Errorf("installation id: %w", err)
	}
	return id, nil
}

// canonicalUUID tells whether s is a UUID in its canonical lowercase form.
func canonicalUUID(s string) bool {
	u, err := uuid.Parse(s)
	return err == nil && u.String() == s
}

// writeInstallation writes id to path, mode 0600, through a temporary file
// of the same folder renamed over it.
func writeInstallation(path, id string) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("folder: %w", err)
	}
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
	if _, err = tmp.WriteString(id + "\n"); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if err = tmp.Chmod(0o600); err != nil {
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
