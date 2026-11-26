package fsguard

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// The user's configuration zones (ADR 0078), relative to the home folder: a
// hard-coded table, not configurable. A write there makes a later program
// run a command without any approval; a read of a secret zone hands a
// private key or a plaintext token to the model. rclone's configuration
// holds the tokens of every remote (E13-11, ADR 0075).
var (
	// secretHome are neither read nor written.
	secretHome = []string{
		".ssh",
		".git-credentials",
		filepath.Join(".config", "git", "credentials"),
		filepath.Join(".config", "rclone"),
		".rclone.conf",
	}
	// writeHome are read, never written.
	writeHome = []string{
		".gitconfig",
		filepath.Join(".config", "git"),
		".zshrc", ".zshenv", ".zprofile", ".zlogin", ".zlogout",
		".bashrc", ".bash_profile", ".bash_login", ".bash_logout", ".profile",
		filepath.Join(".config", "fish"),
		filepath.Join(".config", "powershell"),
		filepath.Join("Documents", "PowerShell"),
		filepath.Join("Documents", "WindowsPowerShell"),
	}
	// secretXDG and writeXDG are relative to $XDG_CONFIG_HOME, when set.
	secretXDG = []string{filepath.Join("git", "credentials"), "rclone"}
	writeXDG  = []string{"git", "fish", "powershell"}
	// secretAppData are relative to %APPDATA%, on Windows, when absolute.
	secretAppData = []string{"rclone"}
)

// gitDir is the folder (or, in a worktree, the file) git reads its
// configuration and hooks from.
const gitDir = ".git"

// zones are the protected zones a path is checked against, resolved.
type zones struct {
	app    []string // Kleia's own folders: neither read nor written
	home   []string // the user's configuration: never written
	secret []string // the user's secrets: neither read nor written
}

// userZones computes the user's configuration zones from the home folder,
// $XDG_CONFIG_HOME and, on Windows, %APPDATA%. An unknown home folder is an error: the guard fails
// closed rather than leave the zones unprotected.
func userZones() (home, secret []string, err error) {
	dir, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, fmt.Errorf("fsguard: home folder: %w", err)
	}
	if !filepath.IsAbs(dir) {
		return nil, nil, fmt.Errorf("fsguard: home folder %q is not absolute", dir)
	}
	type base struct {
		dir           string
		write, secret []string
	}
	bases := []base{{dir, writeHome, secretHome}}
	// A relative XDG_CONFIG_HOME is invalid and ignored (XDG spec).
	if xdg := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(xdg) {
		bases = append(bases, base{xdg, writeXDG, secretXDG})
	}
	if appData := os.Getenv("APPDATA"); runtime.GOOS == "windows" && filepath.IsAbs(appData) {
		bases = append(bases, base{appData, nil, secretAppData})
	}
	for _, b := range bases {
		for _, rel := range b.write {
			r, err := resolveZone(filepath.Join(b.dir, rel))
			if err != nil {
				return nil, nil, fmt.Errorf("fsguard: user zone %q: %w", rel, err)
			}
			home = append(home, r)
		}
		for _, rel := range b.secret {
			r, err := resolveZone(filepath.Join(b.dir, rel))
			if err != nil {
				return nil, nil, fmt.Errorf("fsguard: user zone %q: %w", rel, err)
			}
			secret = append(secret, r)
		}
	}
	return home, secret, nil
}

// SecretZones are the user's secret zones, resolved: the SSH folder, the
// git credentials and rclone's configuration. The bash sandbox hides them, as it hides Kleia's own
// folders.
func SecretZones() ([]string, error) {
	_, secret, err := userZones()
	return secret, err
}

// refuses reports whether a resolved path is refused for an access. The
// zones are compared to its final path. With containing, a write to a
// folder that contains a zone is refused too. The ".git" rule applies to the
// path as given, to every link met on the way and to the final path: a
// ".git" that is itself a link (a repo-tool checkout), or that a chain of
// links passes through, is still a git folder.
func (z zones) refuses(r resolution, access Access, containing bool) bool {
	resolved, ok := normalizeOn(r.final, runtime.GOOS)
	if !ok {
		return true
	}
	hit := func(zone string) bool {
		return within(resolved, zone) || (containing && access == Write && within(zone, resolved))
	}
	for _, list := range [][]string{z.app, z.secret} {
		for _, zone := range list {
			if hit(zone) {
				return true
			}
		}
	}
	if access != Write {
		return false
	}
	for _, zone := range z.home {
		if hit(zone) {
			return true
		}
	}
	for _, p := range append([]string{resolved, r.lexical}, r.via...) {
		if hasGitComponent(p, runtime.GOOS) {
			return true
		}
	}
	return false
}

// normalizeOn is a path as the file system of goos opens it. On Windows,
// Win32 drops the trailing dots and spaces of every component, so they are
// dropped before the path is compared to a zone; a component holding ":"
// after the volume names an NTFS stream and is refused (false). Elsewhere
// the path is unchanged.
func normalizeOn(path, goos string) (string, bool) {
	if goos != "windows" {
		return path, true
	}
	prefix := ""
	for _, device := range []string{`\\?\`, `\\.\`} {
		if strings.HasPrefix(path, device) {
			prefix, path = device, path[len(device):]
			break
		}
	}
	if len(path) >= 2 && path[1] == ':' {
		prefix, path = prefix+path[:2], path[2:]
	}
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '\\' || r == '/' })
	for i, name := range parts {
		if strings.ContainsRune(name, ':') {
			return "", false
		}
		parts[i] = trimWindows(name)
	}
	lead := ""
	switch {
	case strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//"):
		lead = `\\` // a UNC path: \\server\share
	case strings.HasPrefix(path, `\`) || strings.HasPrefix(path, "/"):
		lead = `\`
	}
	return prefix + lead + strings.Join(parts, `\`), true
}

// trimWindows drops the trailing dots and spaces Win32 ignores in a name.
func trimWindows(name string) string { return strings.TrimRight(name, ". ") }

// hasGitComponent reports whether a component of the path names a git
// folder. Only the path is checked: a folder that contains a repository is
// not refused.
func hasGitComponent(path, goos string) bool {
	for _, name := range strings.Split(path, string(filepath.Separator)) {
		if isGitName(name, goos) {
			return true
		}
	}
	return false
}

// isGitName reports whether a file name is ".git" as the file system of goos
// sees it: case-insensitively on macOS and Windows, and on Windows after the
// trailing dots and spaces it ignores.
func isGitName(name, goos string) bool {
	if goos == "windows" {
		name = trimWindows(name)
	}
	return foldOn(name, goos) == gitDir
}
