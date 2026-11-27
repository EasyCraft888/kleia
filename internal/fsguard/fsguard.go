// Package fsguard checks the paths requested by the files module, the
// command-line tools, the bash tool and the knowledge indexer.
//
// A path is accepted only if it lies in a folder allowed by the user, and
// never in a protected zone, even if that zone is inside an allowed folder.
// The zones are hard-coded in the core, not configurable (ADR 0078):
//
//   - Kleia's own folders (configuration, plugins, database, journal), given
//     to New: neither read nor written;
//   - the user's secrets in the home folder (~/.ssh, ~/.git-credentials, the
//     git credentials file of ~/.config and of $XDG_CONFIG_HOME, rclone's
//     configuration): neither read nor written;
//   - the user's configuration that runs commands later (any path with a
//     ".git" component, ~/.gitconfig and the git folder of the
//     configuration, the shell startup files, the fish and PowerShell
//     profiles): read, never written.
//
// A write also refuses a folder that contains one of Kleia's folders or a
// zone of the home folder; a folder that merely contains a git repository is
// not refused (only the path is checked, never a folder's contents).
// Relative paths, "..", "~" and symbolic links are resolved before the
// check, the zones included. Links are followed one by one (at most 40), a
// dangling link to its target, and the ".git" rule sees every link passed
// through.
package fsguard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Check errors.
var (
	ErrOutside   = errors.New("path outside the allowed folders")
	ErrProtected = errors.New("path in a protected zone")
	ErrNoFolder  = errors.New("no allowed folder")
)

// Access is the kind of access requested.
type Access int

// Possible accesses.
const (
	Read Access = iota
	// Write covers creation, modification, move and deletion: a folder that
	// contains a protected zone is also refused, and so is the user's
	// configuration.
	Write
)

// Guard checks paths.
type Guard struct {
	allowed []string
	zones   zones
}

// New creates a guard. The folders, and the user's configuration zones of
// the home folder, are resolved (symbolic links included) once and for all.
// It fails when the home folder is unknown or not absolute.
func New(allowed, protected []string) (*Guard, error) {
	home, secret, err := userZones()
	if err != nil {
		return nil, err
	}
	g := &Guard{zones: zones{home: home, secret: secret}}
	for _, p := range allowed {
		r, err := resolve(p, "")
		if err != nil {
			return nil, fmt.Errorf("fsguard: allowed folder %q: %w", p, err)
		}
		g.allowed = append(g.allowed, r)
	}
	for _, p := range protected {
		r, err := resolveZone(p)
		if err != nil {
			return nil, fmt.Errorf("fsguard: protected zone %q: %w", p, err)
		}
		g.zones.app = append(g.zones.app, r)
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
	r, err := resolveFull(path, g.allowed[0], false)
	if err != nil {
		return "", fmt.Errorf("fsguard: %w", err)
	}
	resolved := r.final
	if g.zones.refuses(r, access, true) {
		return "", fmt.Errorf("fsguard: %s: %w", path, ErrProtected)
	}
	for _, a := range g.allowed {
		if within(resolved, a) {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("fsguard: %s: %w", path, ErrOutside)
}

// Protects reports whether an absolute path is in a zone neither read nor
// written: one of the protected folders given to New, or a secret zone of
// the user. A path that cannot be resolved is reported unprotected, so a
// caller that refuses what is not protected fails closed.
func (g *Guard) Protects(path string) bool {
	r, err := resolveFull(path, "", false)
	return err == nil && g.zones.refuses(r, Read, false)
}

// OutsideProtected resolves a path the user chose outside of any allowed
// folder (an attachment picked in, or saved through, the native dialog) and
// refuses it, with ErrProtected, when it is in a protected zone: Kleia's
// folders and the user's secrets for any access, and for Write also a path
// with a ".git" component and the user's configuration. It returns the
// resolved path, to use for the actual access.
func OutsideProtected(path string, protected []string, access Access) (string, error) {
	r, err := resolveFull(path, "", false)
	if err != nil {
		return "", fmt.Errorf("fsguard: %w", err)
	}
	home, secret, err := userZones()
	if err != nil {
		return "", err
	}
	z := zones{home: home, secret: secret}
	for _, p := range protected {
		zone, err := resolveZone(p)
		if err != nil {
			return "", fmt.Errorf("fsguard: protected zone %q: %w", p, err)
		}
		z.app = append(z.app, zone)
	}
	if z.refuses(r, access, false) {
		return "", fmt.Errorf("fsguard: %s: %w", path, ErrProtected)
	}
	return r.final, nil
}

// resolve returns an absolute, cleaned path without symbolic links. For a path
// that does not exist yet (creation), the existing part is resolved and the
// rest is appended to it.
func resolve(path, base string) (string, error) {
	r, err := resolveFull(path, base, false)
	return r.final, err
}

// resolveZone resolves a protected zone. A zone below a file (~/.config
// being a file) cannot exist: it is kept as written rather than fail.
func resolveZone(path string) (string, error) {
	r, err := resolveFull(path, "", true)
	return r.final, err
}

// resolution is a path as given (absolute and cleaned), with its links
// resolved, and every path a link was met at or pointed to on the way.
type resolution struct {
	lexical, final string
	via            []string
}

// resolveFull resolves a path step by step (walk). With notDirMissing, a
// prefix below a file counts as missing.
func resolveFull(path, base string, notDirMissing bool) (resolution, error) {
	lexical, err := absolute(path, base)
	if err != nil {
		return resolution{}, err
	}
	final, via, err := walk(lexical, notDirMissing)
	if err != nil {
		return resolution{}, err
	}
	return resolution{lexical: lexical, final: final, via: via}, nil
}

// absolute returns the path absolute and cleaned, "~" expanded, a relative
// path joined to base (or to the working folder without one).
func absolute(path, base string) (string, error) {
	if path == "" {
		return "", errors.New("empty path")
	}
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("home folder: %w", err)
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
	return filepath.Clean(path), nil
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
func fold(p string) string { return foldOn(p, runtime.GOOS) }

// foldOn is fold for the file systems of goos.
func foldOn(p, goos string) string {
	if goos == "darwin" || goos == "windows" {
		return strings.ToLower(p)
	}
	return p
}
