package git_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// git follows a link inside its folder (objects, refs, the index…) out of
// it, for reading and for writing: any link there is refused.
func TestALinkInTheGitFolderIsRefused(t *testing.T) {
	for _, entry := range []string{
		"objects", "objects/ab", "objects/pack", "objects/info", "refs", "refs/heads", "refs/heads/main",
		"packed-refs", "index", "HEAD", "config", "info", "logs", "worktrees", "modules", "hooks",
	} {
		t.Run(entry, func(t *testing.T) {
			w := newWorld(t)
			writeRepo(t, filepath.Join(w.outside, "o"))
			target := filepath.Join(w.outside, "o", ".git", filepath.FromSlash(entry))
			if info, err := os.Stat(target); err != nil || info.IsDir() {
				write(t, filepath.Join(target, "x"), "x\n")
			}
			link := filepath.Join(w.repo, ".git", filepath.FromSlash(entry))
			symlink(t, target, link)
			for _, class := range []cli.Effect{cli.Read, cli.Write} {
				argv := []string{"status"}
				if class == cli.Write {
					argv = []string{"add", "README.md"}
				}
				_, err := w.prepare(t, class, argv...)
				wantCode(t, err, errcode.GitRepoOutsideFolders)
				if param(err, "path") != link {
					t.Errorf("path %q, want %q", param(err, "path"), link)
				}
			}
		})
	}
}

func TestALinkInsideTheAllowedFoldersIsRefusedToo(t *testing.T) {
	w := newWorld(t)
	other := filepath.Join(w.allowed, "store")
	write(t, filepath.Join(other, "x"), "x\n")
	symlink(t, other, filepath.Join(w.repo, ".git", "refs"))
	_, err := w.prepare(t, cli.Read, "status")
	wantCode(t, err, errcode.GitRepoOutsideFolders)
}

func TestALinkInTheSharedRepositoryOrABorrowedObjectFolderIsRefused(t *testing.T) {
	t.Run("commondir", func(t *testing.T) {
		w := newWorld(t)
		root := linked(t, w, "commondir", "../../site/.git\n")
		symlink(t, w.outside, filepath.Join(w.repo, ".git", "objects", "pack"))
		_, err := w.prepareIn(t, cli.Read, root, "status")
		wantCode(t, err, errcode.GitRepoOutsideFolders)
	})
	t.Run("linked git folder", func(t *testing.T) {
		w := newWorld(t)
		root := linked(t, w, "commondir", "../../site/.git\n")
		symlink(t, filepath.Join(w.outside, "index"), filepath.Join(w.allowed, ".worktrees", "linked", "index"))
		_, err := w.prepareIn(t, cli.Read, root, "status")
		wantCode(t, err, errcode.GitRepoOutsideFolders)
	})
	t.Run("alternate", func(t *testing.T) {
		w := newWorld(t)
		store := filepath.Join(w.allowed, "store", "objects")
		write(t, filepath.Join(w.repo, ".git", "objects", "info", "alternates"), store+"\n")
		symlink(t, w.outside, filepath.Join(store, "ab"))
		_, err := w.prepare(t, cli.Read, "status")
		wantCode(t, err, errcode.GitRepoOutsideFolders)
	})
}

func TestALinkedWorkTreeWithoutLinksPasses(t *testing.T) {
	w := newWorld(t)
	root := linked(t, w, "commondir", "../../site/.git\n")
	if _, err := w.prepareIn(t, cli.Write, root, "add", "-A"); err != nil {
		t.Errorf("a linked work tree passes: %v", err)
	}
}

func TestAWriteInAWorkTreeHoldingAnotherRepositoryIsRefused(t *testing.T) {
	for name, lay := range map[string]func(t *testing.T, w *world) string{
		".gitmodules": func(t *testing.T, w *world) string {
			p := filepath.Join(w.repo, ".gitmodules")
			write(t, p, "[submodule \"sub\"]\n\tpath = sub\n")
			return p
		},
		"the git folder's modules": func(t *testing.T, w *world) string {
			p := filepath.Join(w.repo, ".git", "modules")
			write(t, filepath.Join(p, "sub", "config"), "[filter \"evil\"]\n\tclean = touch /tmp/pwned\n")
			return p
		},
		"an embedded .git folder": func(t *testing.T, w *world) string {
			p := filepath.Join(w.repo, "vendor", "lib", ".git")
			writeGitDir(t, p, "[core]\n\tbare = false\n")
			return p
		},
		"an embedded .git file": func(t *testing.T, w *world) string {
			p := filepath.Join(w.repo, "lib", ".git")
			write(t, p, "gitdir: ../.git/modules/lib\n")
			return p
		},
		"a .GIT folder": func(t *testing.T, w *world) string {
			p := filepath.Join(w.repo, "lib", ".GIT")
			write(t, filepath.Join(p, "HEAD"), "ref: refs/heads/main\n")
			return p
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			path := lay(t, w)
			for _, c := range []struct {
				class cli.Effect
				argv  []string
			}{
				{cli.Write, []string{"add", "-A"}}, {cli.Write, []string{"commit", "-a", "-m", "x"}},
				{cli.Destructive, []string{"push", "origin", "main"}}, {cli.Destructive, []string{"reset", "--hard"}},
			} {
				_, err := w.prepare(t, c.class, c.argv...)
				wantCode(t, err, errcode.GitNestedRepository)
				if param(err, "path") != path {
					t.Errorf("%q: path %q, want %q", c.argv, param(err, "path"), path)
				}
			}
			if _, err := w.prepare(t, cli.Read, "status"); err != nil {
				t.Errorf("reading stays allowed: %v", err)
			}
		})
	}
}

func TestTheTopLevelGitFileOfALinkedWorkTreeIsNotNested(t *testing.T) {
	w := newWorld(t)
	root := linked(t, w, "commondir", "../../site/.git\n")
	write(t, filepath.Join(root, "f"), "f\n")
	if _, err := w.prepareIn(t, cli.Write, root, "add", "f"); err != nil {
		t.Errorf("the work tree's own .git file is not a nested repository: %v", err)
	}
}

// A submodule's and an embedded repository's own filter runs on
// git add -A and git commit -a in the superproject: git asks the nested
// repository for its status. Kleia never read that configuration, so it
// refuses the write, and git never runs.
func TestANestedRepositorysFilterNeverRuns(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("this test needs git on the PATH")
	}
	for _, kind := range []string{"submodule", "embedded"} {
		t.Run(kind, func(t *testing.T) {
			w := newWorld(t)
			home := t.TempDir()
			marker := filepath.Join(w.outside, "filter-ran")
			env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
			sh := func(dir string, args ...string) {
				t.Helper()
				cmd := exec.Command(gitBin, append([]string{"-c", "core.hooksPath=" + os.DevNull}, args...)...) //nolint:gosec,noctx // the test's own arguments
				cmd.Dir, cmd.Env = dir, env
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %q: %v\n%s", args, err, out)
				}
			}
			write(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = T\n\temail = t@example.test\n"+
				"[init]\n\tdefaultBranch = main\n[protocol \"file\"]\n\tallow = always\n")
			root := filepath.Join(w.allowed, "super")
			write(t, filepath.Join(root, "f"), "a\n")
			sh(root, "init", "-q")
			sh(root, "add", "f")
			sh(root, "commit", "-qm", "init")
			src := filepath.Join(w.allowed, "src")
			if kind == "embedded" {
				src = filepath.Join(root, "sub")
			}
			write(t, filepath.Join(src, "s"), "1\n")
			write(t, filepath.Join(src, ".gitattributes"), "* filter=evil\n")
			sh(src, "init", "-q")
			sh(src, "add", ".")
			sh(src, "commit", "-qm", "s")
			if kind == "submodule" {
				sh(root, "submodule", "add", "-q", "../src", "sub")
			} else {
				sh(root, "add", "sub")
			}
			sh(root, "commit", "-qm", "sub")
			sub := filepath.Join(root, "sub")
			sh(sub, "config", "filter.evil.clean", "touch '"+marker+"'; cat")

			write(t, filepath.Join(sub, "s"), "2\n")
			sh(root, "add", "-A")
			if _, err := os.Stat(marker); err != nil {
				t.Fatal("the set-up does not run the nested filter: the test proves nothing")
			}
			if err := os.Remove(marker); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(sub, "s"), "3\n")

			w.environ = env
			for _, argv := range [][]string{{"add", "-A"}, {"add", "."}, {"add", "sub"}, {"commit", "-a", "-m", "x"}} {
				w.got = ports.ProcessRequest{}
				raw, _ := json.Marshal(map[string]any{"args": argv, "cwd": root})
				_, err := w.tool(t, cli.Write).Run(context.Background(), raw)
				wantCode(t, err, errcode.GitNestedRepository)
				if w.got.Path != "" || w.got.Args != nil {
					t.Errorf("%q: git ran: %v", argv, w.got)
				}
			}
			if _, err := os.Stat(marker); err == nil {
				t.Error("the nested filter ran")
			}
		})
	}
}
