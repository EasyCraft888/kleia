// Package fsguard checks the paths requested by the files module.
//
// A path is accepted only if it lies in a folder allowed by the user, and
// never in a protected zone (configuration, data, database, journal: a list
// hard-coded in the core, not configurable), even if that zone is inside an
// allowed folder. Relative paths, "..", "~" and symbolic links are resolved
// before the check.
package fsguard

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Check errors.
var (
	ErrOutside   = errors.New("path outside the allowed folders")
	ErrProtected = errors.New("path in a protected zone of the application")
	ErrNoFolder  = errors.New("no allowed folder")
)

// Access is the kind of access requested.
type Access int

// Possible accesses.
const (
	Read Access = iota
	// Write covers creation, modification, move and deletion: a folder that
	// contains a protected zone is also refused.
	Write
)

// Guard checks paths.
type Guard struct {
	allowed   []string
	protected []string
}

// New creates a guard. The folders are resolved (symbolic links included) once
// and for all.
func New(allowed, protected []string) (*Guard, error) {
	g := &Guard{}
	for _, p := range allowed {
		r, err := resolve(p, "")
		if err != nil {
			return nil, fmt.Errorf("fsguard: allowed folder %q: %w", p, err)
		}
		g.allowed = append(g.allowed, r)
	}
	for _, p := range protected {
		r, err := resolve(p, "")
		if err != nil {
			return nil, fmt.Errorf("fsguard: protected zone %q: %w", p, err)
		}
		g.protected = append(g.protected, r)
	}
	return g, nil
}

// Check resolves a path and verifies it is accessible. A relative path is
// relative to the first allowed folder. It returns the resolved path, to use
// for the real access.
func (g *Guard) Check(path string, access Access) (string, error) {
	if len(g.allowed) == 0 {
		return "", ErrNoFolder
	}
	resolved, err := resolve(path, g.allowed[0])
	if err != nil {
		return "", fmt.Errorf("fsguard: %w", err)
	}
	for _, p := range g.protected {
		if within(resolved, p) || (access == Write && within(p, resolved)) {
			return "", fmt.Errorf("fsguard: %s: %w", path, ErrProtected)
		}
	}
	for _, a := range g.allowed {
		if within(resolved, a) {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("fsguard: %s: %w", path, ErrOutside)
}

// Resolve resolves a path as Check does, without checking it: absolute,
// cleaned, symbolic links resolved, a relative path relative to the first
// allowed folder (the working directory without one). What a call touches,
// before its handler checks it (the constraints of a rule, ADR 0079).
func (g *Guard) Resolve(path string) (string, error) {
	base := ""
	if len(g.allowed) > 0 {
		base = g.allowed[0]
	}
	resolved, err := resolve(path, base)
	if err != nil {
		return "", fmt.Errorf("fsguard: %w", err)
	}
	return resolved, nil
}

// Allowed are the allowed folders as the guard resolved them: absolute,
// "~" expanded, symbolic links resolved. What a sandbox may write in.
func (g *Guard) Allowed() []string { return slices.Clone(g.allowed) }

// Protected are the protected zones as the guard resolved them. What a
// sandbox hides.
func (g *Guard) Protected() []string { return slices.Clone(g.protected) }

// OutsideProtected resolves a path the user chose outside of any allowed
// folder (an attachment picked in the native dialog) and refuses it, with
// ErrProtected, when it is in a protected zone. It returns the resolved
// path, to use for the actual access.
func OutsideProtected(path string, protected []string) (string, error) {
	resolved, err := resolve(path, "")
	if err != nil {
		return "", fmt.Errorf("fsguard: %w", err)
	}
	for _, p := range protected {
		zone, err := resolve(p, "")
		if err != nil {
			return "", fmt.Errorf("fsguard: protected zone %q: %w", p, err)
		}
		if within(resolved, zone) {
			return "", fmt.Errorf("fsguard: %s: %w", path, ErrProtected)
		}
	}
	return resolved, nil
}

// resolve returns an absolute, cleaned path without symbolic links. For a path
// that does not exist yet (creation), the longest existing prefix is resolved
// and the rest is appended to it.
func resolve(path, base string) (string, error) {
	if path == "" {
		return "", errors.New("empty path")
	}
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("dossier personnel: %w", err)
		}
		path = filepath.Join(home, path[1:])
	}
	if !filepath.IsAbs(path) {
		if base == "" {
			abs, err := filepath.Abs(path)
			if err != nil {
				return "", fmt.Errorf("absolute path: %w", err)
			}
			path = abs
		} else {
			path = filepath.Join(base, path)
		}
	}
	path = filepath.Clean(path)

	existing, rest := path, ""
	for {
		real, err := filepath.EvalSymlinks(existing)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("resolution: %w", err)
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return path, nil
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = parent
	}
}

// within reports whether path is dir or lies below it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(fold(dir), fold(path))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// fold ignores case on file systems that ignore it by default.
func fold(p string) string {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}
