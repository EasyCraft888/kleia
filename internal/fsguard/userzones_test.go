package fsguard_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/fsguard"
)

// userHome points the home folder at a temporary folder, so that no test
// reaches the real one, and unsets XDG_CONFIG_HOME. It returns the folder.
func userHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	return home
}

// userLayout is a home folder, allowed whole, with a repository, a worktree
// and the user's configuration and secrets.
func userLayout(t *testing.T) (string, *fsguard.Guard) {
	t.Helper()
	home := userHome(t)
	for rel, content := range map[string]string{
		"repo/README.md":   "Project",
		"repo/.git/config": "[core]",
		"worktree/.git":    "gitdir: ../repo/.git/worktrees/w",
		"a.txt":            "a",
		".gitconfig":       "[user]",
		".zshrc":           "export EDITOR=vim",
		".ssh/id_ed25519":  "PRIVATE KEY",
		".git-credentials": "https://alice:token@example.com",
		".config/app.toml": "x",
	} {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g, err := fsguard.New([]string{home}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return home, g
}

func refused(t *testing.T, g *fsguard.Guard, path string, access fsguard.Access) {
	t.Helper()
	if _, err := g.Check(path, access); !errors.Is(err, fsguard.ErrProtected) {
		t.Errorf("%s: %v, expected ErrProtected", path, err)
	}
}

func accepted(t *testing.T, g *fsguard.Guard, path string, access fsguard.Access) {
	t.Helper()
	if _, err := g.Check(path, access); err != nil {
		t.Errorf("%s refused: %v", path, err)
	}
}

func TestWriteHookOfGitFolderRefused(t *testing.T) {
	home, g := userLayout(t)
	refused(t, g, filepath.Join(home, "repo", ".git", "hooks", "pre-commit"), fsguard.Write)
}

func TestWriteGitConfigRefused(t *testing.T) {
	home, g := userLayout(t)
	refused(t, g, filepath.Join(home, "repo", ".git", "config"), fsguard.Write)
}

func TestWriteWorktreeGitFileRefused(t *testing.T) {
	home, g := userLayout(t)
	refused(t, g, filepath.Join(home, "worktree", ".git"), fsguard.Write)
}

func TestMoveIntoGitFolderRefused(t *testing.T) {
	home, g := userLayout(t)
	accepted(t, g, filepath.Join(home, "a.txt"), fsguard.Write)
	refused(t, g, filepath.Join(home, "repo", ".git"), fsguard.Write)
	refused(t, g, filepath.Join(home, "plain", ".git"), fsguard.Write)
}

func TestMoveRepositoryAllowed(t *testing.T) {
	home, g := userLayout(t)
	accepted(t, g, filepath.Join(home, "repo"), fsguard.Write)
	accepted(t, g, filepath.Join(home, "repo2"), fsguard.Write)
}

func TestDeleteConfigFolderRefused(t *testing.T) {
	home, g := userLayout(t)
	refused(t, g, filepath.Join(home, ".config"), fsguard.Write)
	refused(t, g, home, fsguard.Write)
	accepted(t, g, filepath.Join(home, ".config", "app.toml"), fsguard.Write)
	accepted(t, g, filepath.Join(home, ".config"), fsguard.Read)
}

func TestSymlinkIntoGitFolderRefused(t *testing.T) {
	home, g := userLayout(t)
	link := filepath.Join(home, "hooks")
	if err := os.Symlink(filepath.Join(home, "repo", ".git"), link); err != nil {
		t.Skip("symbolic links unavailable:", err)
	}
	refused(t, g, filepath.Join(link, "hooks", "pre-commit"), fsguard.Write)
	refused(t, g, filepath.Join(link, "config"), fsguard.Write)
	accepted(t, g, filepath.Join(link, "config"), fsguard.Read)
}

func TestSymlinkedDotfileProtectsItsTarget(t *testing.T) {
	home := userHome(t)
	target := filepath.Join(home, "dotfiles", "zshrc")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".zshrc")); err != nil {
		t.Skip("symbolic links unavailable:", err)
	}
	g, err := fsguard.New([]string{home}, nil)
	if err != nil {
		t.Fatal(err)
	}
	refused(t, g, target, fsguard.Write)
	accepted(t, g, target, fsguard.Read)
}

func TestReadSSHRefused(t *testing.T) {
	home, g := userLayout(t)
	refused(t, g, filepath.Join(home, ".ssh"), fsguard.Read)
	refused(t, g, filepath.Join(home, ".ssh", "id_ed25519"), fsguard.Read)
	refused(t, g, "~/.ssh/id_ed25519", fsguard.Read)
	refused(t, g, filepath.Join(home, ".git-credentials"), fsguard.Read)
	refused(t, g, filepath.Join(home, ".config", "git", "credentials"), fsguard.Read)
	refused(t, g, filepath.Join(home, ".ssh", "authorized_keys"), fsguard.Write)
}

func TestReadUserConfigurationAllowed(t *testing.T) {
	home, g := userLayout(t)
	accepted(t, g, filepath.Join(home, "repo", ".git", "config"), fsguard.Read)
	accepted(t, g, filepath.Join(home, ".gitconfig"), fsguard.Read)
	accepted(t, g, filepath.Join(home, ".zshrc"), fsguard.Read)
	refused(t, g, filepath.Join(home, ".gitconfig"), fsguard.Write)
	refused(t, g, filepath.Join(home, ".zshrc"), fsguard.Write)
	refused(t, g, filepath.Join(home, ".config", "fish", "config.fish"), fsguard.Write)
	refused(t, g, filepath.Join(home, "Documents", "PowerShell", "profile.ps1"), fsguard.Write)
}

func TestXDGConfigHomeZones(t *testing.T) {
	home := userHome(t)
	xdg := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	g, err := fsguard.New([]string{home}, nil)
	if err != nil {
		t.Fatal(err)
	}
	refused(t, g, filepath.Join(xdg, "git", "config"), fsguard.Write)
	refused(t, g, filepath.Join(xdg, "fish", "config.fish"), fsguard.Write)
	refused(t, g, filepath.Join(xdg, "powershell", "profile.ps1"), fsguard.Write)
	refused(t, g, filepath.Join(xdg, "git", "credentials"), fsguard.Read)
	accepted(t, g, filepath.Join(xdg, "git", "config"), fsguard.Read)
	accepted(t, g, filepath.Join(xdg, "other", "x"), fsguard.Write)
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := fsguard.SecretZones()
	if err != nil || !slices.Contains(secret, filepath.Join(real, "xdg", "git", "credentials")) {
		t.Errorf("secret zones %v, %v: no credentials of XDG_CONFIG_HOME", secret, err)
	}

	// A relative XDG_CONFIG_HOME is invalid and ignored.
	t.Setenv("XDG_CONFIG_HOME", "xdg")
	g, err = fsguard.New([]string{home}, nil)
	if err != nil {
		t.Fatal(err)
	}
	accepted(t, g, filepath.Join(xdg, "git", "config"), fsguard.Write)
}

func TestUnknownHomeFailsClosed(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if _, err := fsguard.New([]string{t.TempDir()}, nil); err == nil {
		t.Error("a guard without a home folder")
	}
	if _, err := fsguard.SecretZones(); err == nil {
		t.Error("secret zones without a home folder")
	}
	if _, err := fsguard.OutsideProtected(t.TempDir(), nil, fsguard.Read); err == nil || errors.Is(err, fsguard.ErrProtected) {
		t.Errorf("outside without a home folder: %v", err)
	}
}

func TestSecretZones(t *testing.T) {
	home := userHome(t)
	secret, err := fsguard.SecretZones()
	if err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{".ssh", ".git-credentials", filepath.Join(".config", "git", "credentials"),
		filepath.Join(".config", "rclone"), ".rclone.conf"} {
		if !slices.Contains(secret, filepath.Join(real, want)) {
			t.Errorf("%s missing from %v", want, secret)
		}
	}
}

func TestOutsideProtectedUserZones(t *testing.T) {
	home, _ := userLayout(t)
	cases := []struct {
		path   string
		access fsguard.Access
		err    error
	}{
		{filepath.Join(home, "repo", ".git", "hooks", "pre-commit"), fsguard.Write, fsguard.ErrProtected},
		{filepath.Join(home, ".zshrc"), fsguard.Write, fsguard.ErrProtected},
		{filepath.Join(home, ".ssh", "id_ed25519"), fsguard.Read, fsguard.ErrProtected},
		{filepath.Join(home, ".git-credentials"), fsguard.Read, fsguard.ErrProtected},
		{filepath.Join(home, "repo", ".git", "config"), fsguard.Read, nil},
		{filepath.Join(home, ".zshrc"), fsguard.Read, nil},
		{filepath.Join(home, "a.txt"), fsguard.Write, nil},
		// No "folder containing a zone" rule for a file chosen by the user.
		{home, fsguard.Write, nil},
	}
	for _, c := range cases {
		if _, err := fsguard.OutsideProtected(c.path, nil, c.access); !errors.Is(err, c.err) {
			t.Errorf("%s (%d): %v, expected %v", c.path, c.access, err, c.err)
		}
	}
}

func TestIsGitName(t *testing.T) {
	cases := []struct {
		name, goos string
		want       bool
	}{
		{".git", "linux", true},
		{".GIT", "linux", false},
		{".GIT", "darwin", true},
		{".Git", "windows", true},
		{".git.", "windows", true},
		{".git . ", "windows", true},
		{".git.", "linux", false},
		{".git ", "darwin", false},
		{"git", "linux", false},
		{".github", "windows", false},
		{"..", "windows", false},
	}
	for _, c := range cases {
		if got := fsguard.IsGitName(c.name, c.goos); got != c.want {
			t.Errorf("%q on %s: %v", c.name, c.goos, got)
		}
	}
}

// A ".git" that is itself a link (a repo-tool checkout, proj/.git →
// .repo/projects/proj.git) is still a git folder: the rule also applies to
// the path before its links are resolved.
func TestSymlinkedGitFolderRefused(t *testing.T) {
	home, g := userLayout(t)
	gitdir := filepath.Join(home, "gitdir")
	if err := os.MkdirAll(filepath.Join(gitdir, "hooks"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "proj"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "gitdir"), filepath.Join(home, "proj", ".git")); err != nil {
		t.Skip("symbolic links unavailable:", err)
	}
	refused(t, g, filepath.Join(home, "proj", ".git", "hooks", "pre-commit"), fsguard.Write)
	refused(t, g, "proj/.git/config", fsguard.Write)
	accepted(t, g, filepath.Join(home, "proj", ".git", "config"), fsguard.Read)
	if _, err := fsguard.OutsideProtected(filepath.Join(home, "proj", ".git", "hooks", "pre-commit"), nil, fsguard.Write); !errors.Is(err, fsguard.ErrProtected) {
		t.Errorf("outside: %v", err)
	}
}

// A zone below a file (~/.config being a file) cannot exist: the guard is
// still built, and the folder-based checks keep working.
func TestZoneBelowAFile(t *testing.T) {
	home := userHome(t)
	if err := os.WriteFile(filepath.Join(home, ".config"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err := fsguard.New([]string{home}, []string{filepath.Join(home, ".config", "kleia")})
	if err != nil {
		t.Fatalf("a zone below a file: %v", err)
	}
	accepted(t, g, filepath.Join(home, "a.txt"), fsguard.Write)
	refused(t, g, filepath.Join(home, ".config"), fsguard.Write)
	if _, err := fsguard.SecretZones(); err != nil {
		t.Errorf("secret zones: %v", err)
	}
}

func TestRelativeHomeFailsClosed(t *testing.T) {
	t.Setenv("HOME", "relative/home")
	t.Setenv("USERPROFILE", "relative/home")
	if _, err := fsguard.New([]string{t.TempDir()}, nil); err == nil {
		t.Error("a guard with a relative home folder")
	}
}

func TestNormalizeOn(t *testing.T) {
	cases := []struct {
		path, goos string
		want       string
		ok         bool
	}{
		{"/home/a/.gitconfig.", "linux", "/home/a/.gitconfig.", true},
		{"/Users/a/x:y", "darwin", "/Users/a/x:y", true},
		{`C:\Users\a\.gitconfig.`, "windows", `C:\Users\a\.gitconfig`, true},
		{`C:\Users\a\Documents\PowerShell. \profile.ps1`, "windows", `C:\Users\a\Documents\PowerShell\profile.ps1`, true},
		{`C:\Users\a\.ssh \id_ed25519 .`, "windows", `C:\Users\a\.ssh\id_ed25519`, true},
		{`C:/Users/a/.zshrc...`, "windows", `C:\Users\a\.zshrc`, true},
		{`\\server\share\a\.profile.`, "windows", `\\server\share\a\.profile`, true},
		{`\\?\C:\Users\a\.gitconfig.`, "windows", `\\?\C:\Users\a\.gitconfig`, true},
		{`C:\Users\a\.gitconfig:stream`, "windows", "", false},
		{`C:\Users\a\.ssh::$DATA\id`, "windows", "", false},
	}
	for _, c := range cases {
		got, ok := fsguard.NormalizeOn(c.path, c.goos)
		if got != c.want || ok != c.ok {
			t.Errorf("%q on %s: %q %v, expected %q %v", c.path, c.goos, got, ok, c.want, c.ok)
		}
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symbolic links unavailable:", err)
	}
}

// A chain of links whose ends have no ".git" component but which passes
// through one (alias → proj/.git → .repo/projects/proj.git) is refused.
func TestLinkChainThroughGitFolderRefused(t *testing.T) {
	home, g := userLayout(t)
	store := filepath.Join(home, ".repo", "projects", "proj.git")
	if err := os.MkdirAll(filepath.Join(store, "hooks"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "proj"), 0o700); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join("..", ".repo", "projects", "proj.git"), filepath.Join(home, "proj", ".git"))
	symlink(t, filepath.Join("proj", ".git"), filepath.Join(home, "alias"))
	refused(t, g, filepath.Join(home, "alias", "hooks", "pre-commit"), fsguard.Write)
	refused(t, g, "alias/config", fsguard.Write)
	got, err := g.Check(filepath.Join(home, "alias", "hooks"), fsguard.Read)
	real, _ := filepath.EvalSymlinks(filepath.Join(store, "hooks"))
	if err != nil || got != real {
		t.Errorf("reading through the chain: %q, %v, expected %q", got, err, real)
	}
}

func TestLinkLoopFails(t *testing.T) {
	home, g := userLayout(t)
	symlink(t, "b", filepath.Join(home, "a"))
	symlink(t, "a", filepath.Join(home, "b"))
	for _, access := range []fsguard.Access{fsguard.Read, fsguard.Write} {
		if got, err := g.Check(filepath.Join(home, "a", "x.txt"), access); err == nil {
			t.Errorf("a loop of links resolved to %q", got)
		}
	}
	if _, err := fsguard.OutsideProtected(filepath.Join(home, "a"), nil, fsguard.Read); err == nil {
		t.Error("a loop of links outside")
	}
}

// A dangling link resolves to its target, which a write would create: a
// link to a missing hook, to a missing file of Kleia's folders or of a
// secret zone, is refused.
func TestDanglingLinkResolvesToItsTarget(t *testing.T) {
	home, _ := userLayout(t)
	app := filepath.Join(home, "Kleia")
	if err := os.MkdirAll(app, 0o700); err != nil {
		t.Fatal(err)
	}
	g, err := fsguard.New([]string{home}, []string{app})
	if err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join("repo", ".git", "hooks", "pre-commit"), filepath.Join(home, "x"))
	symlink(t, filepath.Join(app, "new.db"), filepath.Join(home, "db"))
	symlink(t, filepath.Join(home, ".ssh", "id_rsa"), filepath.Join(home, "key"))
	symlink(t, "x", filepath.Join(home, "y")) // a link to the dangling link
	refused(t, g, filepath.Join(home, "x"), fsguard.Write)
	refused(t, g, filepath.Join(home, "y"), fsguard.Write)
	refused(t, g, filepath.Join(home, "db"), fsguard.Read)
	refused(t, g, filepath.Join(home, "key"), fsguard.Read)
	refused(t, g, filepath.Join(home, "key"), fsguard.Write)
	// A dangling link to a plain missing file resolves to that file.
	symlink(t, "later.txt", filepath.Join(home, "soon"))
	got, err := g.Check(filepath.Join(home, "soon"), fsguard.Write)
	if err != nil || filepath.Base(got) != "later.txt" {
		t.Errorf("a plain dangling link: %q, %v", got, err)
	}
	if _, err := fsguard.OutsideProtected(filepath.Join(home, "x"), nil, fsguard.Write); !errors.Is(err, fsguard.ErrProtected) {
		t.Errorf("outside: %v", err)
	}
}

// A ".." in a link's target is taken from the link's real folder, not
// from the path as written.
func TestDotDotInLinkTarget(t *testing.T) {
	home, g := userLayout(t)
	if err := os.MkdirAll(filepath.Join(home, "deep", "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(home, "deep", "inner"), filepath.Join(home, "in"))
	symlink(t, filepath.Join("..", "..", "repo", ".git"), filepath.Join(home, "deep", "inner", "up"))
	refused(t, g, filepath.Join(home, "in", "up", "config"), fsguard.Write)
	accepted(t, g, filepath.Join(home, "in", "up", "config"), fsguard.Read)
}

// rclone's configuration holds the tokens of every remote: neither read nor
// written, in the home folder, in $XDG_CONFIG_HOME and, on Windows, in
// %APPDATA% (E13-11).
func TestRcloneConfigurationIsSecret(t *testing.T) {
	home := userHome(t)
	xdg := filepath.Join(home, "xdg")
	appData := filepath.Join(home, "AppData", "Roaming")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("APPDATA", appData)
	paths := []string{
		filepath.Join(home, ".config", "rclone", "rclone.conf"),
		filepath.Join(home, ".rclone.conf"),
		filepath.Join(xdg, "rclone", "rclone.conf"),
	}
	if runtime.GOOS == "windows" {
		paths = append(paths, filepath.Join(appData, "rclone", "rclone.conf"))
	}
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("[gdrive]\ntoken = secret\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g, err := fsguard.New([]string{home}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		for _, access := range []fsguard.Access{fsguard.Read, fsguard.Write} {
			if _, err := g.Check(p, access); !errors.Is(err, fsguard.ErrProtected) {
				t.Errorf("%s (access %d): %v, want a protected zone", p, access, err)
			}
		}
	}
	secret, err := fsguard.SecretZones()
	if err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(xdg)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(secret, filepath.Join(real, "rclone")) {
		t.Errorf("secret zones %v: no rclone folder of XDG_CONFIG_HOME", secret)
	}
}
