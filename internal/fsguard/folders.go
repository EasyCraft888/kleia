package fsguard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrRelative refuses a folder that is not an absolute path.
var ErrRelative = errors.New("not an absolute path")

// Folder checks a folder the user gives to narrow the allowed folders (the
// working folders of a project, ADR 0082): absolute ("~" expanded), inside
// one of the allowed folders and outside every protected zone, symbolic
// links resolved as Check resolves them. It returns the folder cleaned,
// as the user wrote it otherwise (its links kept): ErrRelative,
// ErrProtected or ErrOutside when refused.
func Folder(path string, allowed, protected []string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("fsguard: home folder: %w", err)
		}
		path = filepath.Join(home, path[1:])
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("fsguard: %s: %w", path, ErrRelative)
	}
	clean := filepath.Clean(path)
	resolved, err := resolve(clean, "")
	if err != nil {
		return "", fmt.Errorf("fsguard: %w", err)
	}
	if inAny(resolved, protected) {
		return "", fmt.Errorf("fsguard: %s: %w", path, ErrProtected)
	}
	if !inAny(resolved, allowed) {
		return "", fmt.Errorf("fsguard: %s: %w", path, ErrOutside)
	}
	return clean, nil
}

// Within returns the folders that lie inside one of the roots, in their
// order, symbolic links resolved on both sides: a narrowing of the roots
// that never widens them. A folder or a root that cannot be resolved
// counts as outside.
func Within(folders, roots []string) []string {
	out := []string{}
	for _, f := range folders {
		resolved, err := resolve(f, "")
		if err == nil && filepath.IsAbs(f) && inAny(resolved, roots) {
			out = append(out, f)
		}
	}
	return out
}

// inAny tells whether a resolved path lies in one of the folders.
func inAny(resolved string, folders []string) bool {
	for _, dir := range folders {
		if r, err := resolve(dir, ""); err == nil && within(resolved, r) {
			return true
		}
	}
	return false
}
