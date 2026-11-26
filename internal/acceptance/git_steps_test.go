package acceptance_test

import (
	"context"
	"crypto/sha1" //nolint:gosec // git's index checksum, not a security hash
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cucumber/godog"
)

// Git steps (E13-10): the repositories of the scenarios are temporary
// folders laid out as git lays them out (HEAD, config, objects, refs),
// written by hand so the fake git needs no real one. Only the scenario of
// the hooks runs the real git of this computer: running a hook is git's
// own behaviour, no fake can say it does not.

// gitRemoteURL is the address of the remote "origin" every repository of
// the scenarios declares.
const gitRemoteURL = "https://example.test/acme/site.git"

// gitHookMarker is the file a pre-commit hook of the scenarios writes, in
// the outside folder.
const gitHookMarker = "hook-ran"

// writeGitDir lays out a git folder at dir, its configuration holding a
// user (for a commit) and the remote "origin".
func writeGitDir(dir string) error {
	for _, d := range []string{"objects/info", "objects/pack", "refs/heads", "refs/tags", "hooks"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(d)), 0o700); err != nil {
			return err
		}
	}
	config := "[core]\n\trepositoryformatversion = 0\n\tfilemode = true\n\tbare = false\n" +
		"[user]\n\tname = Kleia Test\n\temail = test@example.test\n" +
		"[remote \"origin\"]\n\turl = " + gitRemoteURL + "\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n"
	files := map[string]string{"HEAD": "ref: refs/heads/main\n", "config": config, "description": "a scenario's repository\n"}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// writeRepository makes root a work tree holding README.md, its git folder
// root/.git.
func writeRepository(root string) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Site\n"), 0o600); err != nil {
		return err
	}
	return writeGitDir(filepath.Join(root, ".git"))
}

func (w *cliWorld) repository(name string) string {
	return filepath.Join(w.allowed, filepath.FromSlash(name))
}

// layRepository makes the repository name of the allowed folder, laid out
// as the scenario says.
func (w *cliWorld) layRepository(name, layout string) error {
	root := w.repository(name)
	main := filepath.Join(w.outside, "main")
	switch layout {
	case "":
		return writeRepository(root)
	case "whose .git file points to a git folder outside":
		store := filepath.Join(w.outside, "site.git")
		if err := writeGitDir(store); err != nil {
			return err
		}
		return writeGitFile(root, store)
	case "that is a worktree of a repository outside":
		// git worktree add: the linked work tree's git folder lives in the
		// main repository's .git/worktrees, and shares the rest of it.
		if err := writeRepository(main); err != nil {
			return err
		}
		gitdir := filepath.Join(main, ".git", "worktrees", "site")
		if err := writeLinkedGitDir(gitdir, "../..", filepath.Join(root, ".git")); err != nil {
			return err
		}
		return writeGitFile(root, gitdir)
	case "whose git folder shares the repository of a folder outside":
		// The linked git folder is inside the allowed folder, its commondir
		// is not.
		if err := writeRepository(main); err != nil {
			return err
		}
		gitdir := filepath.Join(w.allowed, ".worktrees", "site")
		if err := writeLinkedGitDir(gitdir, filepath.Join(main, ".git"), filepath.Join(root, ".git")); err != nil {
			return err
		}
		return writeGitFile(root, gitdir)
	case "whose objects borrow from a repository outside":
		if err := writeRepository(main); err != nil {
			return err
		}
		if err := writeRepository(root); err != nil {
			return err
		}
		alternates := filepath.Join(root, ".git", "objects", "info", "alternates")
		return os.WriteFile(alternates, []byte(filepath.Join(main, ".git", "objects")+"\n"), 0o600)
	}
	return fmt.Errorf("unknown repository layout %q", layout)
}

// writeGitFile makes root a work tree whose .git is a file naming gitdir.
func writeGitFile(root, gitdir string) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Site\n"), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: "+filepath.ToSlash(gitdir)+"\n"), 0o600)
}

// writeLinkedGitDir lays out the git folder of a linked work tree: its own
// HEAD, the repository it shares (commondir) and its .git file (gitdir).
func writeLinkedGitDir(dir, commondir, gitfile string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	files := map[string]string{
		"HEAD":      "ref: refs/heads/site\n",
		"commondir": filepath.ToSlash(commondir) + "\n",
		"gitdir":    filepath.ToSlash(gitfile) + "\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// realGit runs the git of this computer in the repository name, for what
// a scenario sets up or checks; HOME is the scenario's, so the user's own
// configuration plays no part.
func (w *cliWorld) realGit(name string, args ...string) (string, error) {
	git, err := exec.LookPath("git")
	if err != nil {
		return "", errors.New("this scenario needs git on the PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), settleLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, git, append([]string{"-c", "core.hooksPath=" + os.DevNull}, args...)...) //nolint:gosec // the scenario's own arguments
	cmd.Dir = w.repository(name)
	cmd.Env = w.environ
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

// ranSubcommand checks git's last run: the subcommand, preceded by the
// repository pinned and the hooks turned off, and nothing else before it
// that git would read as a global option of the model's.
func (w *cliWorld) ranSubcommand(sub, name string) error {
	c, err := w.lastCall("git")
	if err != nil {
		return err
	}
	at := slices.Index(c.Args, sub)
	if at < 0 {
		return fmt.Errorf("git ran %q, without %q", c.Args, sub)
	}
	before := c.Args[:at]
	root := w.repository(name)
	for _, want := range []string{"--git-dir=" + filepath.Join(root, ".git"), "--work-tree=" + root} {
		if !slices.Contains(before, want) {
			return fmt.Errorf("git ran %q: %s does not come before %s", c.Args, want, sub)
		}
	}
	hooks := slices.Index(before, "core.hooksPath="+os.DevNull)
	if hooks < 1 || before[hooks-1] != "-c" {
		return fmt.Errorf("git ran %q: the hooks are not turned off before %s", c.Args, sub)
	}
	return nil
}

// gitIndex is an index git would read: version 2, SHA-1, the one entry
// name (a regular file, zero stat data and hash), and its checksum.
func gitIndex(name string) []byte {
	out := append([]byte("DIRC"), 0, 0, 0, 2, 0, 0, 0, 1)
	entry := make([]byte, 62, 62+len(name)+8)
	binary.BigEndian.PutUint32(entry[24:], 0o100644)
	binary.BigEndian.PutUint16(entry[60:], uint16(min(len(name), 0xfff))) //nolint:gosec // bounded
	entry = append(entry, name...)
	entry = append(entry, make([]byte, 8-len(entry)%8)...)
	out = append(out, entry...)
	sum := sha1.Sum(out) //nolint:gosec // git's index checksum
	return append(out, sum[:]...)
}

func gitSteps(sc *godog.ScenarioContext, with func(func(*cliWorld) error) error) {
	sc.Step(`^the allowed folder is "([^"]*)" inside a git repository of the outside folder$`, func(rel string) error {
		return with(func(w *cliWorld) error {
			root := filepath.Join(w.outside, "project")
			if err := writeRepository(root); err != nil {
				return err
			}
			inside := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(inside, 0o700); err != nil {
				return err
			}
			w.trash = append(w.trash, w.allowed)
			w.allowed = inside
			return nil
		})
	})
	sc.Step(`^a git repository "([^"]*)" in the allowed folder(?: (.+))?$`, func(name, layout string) error {
		return with(func(w *cliWorld) error { return w.layRepository(name, layout) })
	})
	sc.Step(`^the configuration of the repository "([^"]*)" sets "([^"]*)" to "([^"]*)"$`, func(name, key, value string) error {
		return with(func(w *cliWorld) error {
			section, variable, ok := strings.Cut(key, ".")
			if !ok {
				return fmt.Errorf("key %q has no section", key)
			}
			path := filepath.Join(w.repository(name), ".git", "config")
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // a file of the scenario's
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(f, "[%s]\n\t%s = %q\n", section, variable, filepath.ToSlash(w.expand(value)))
			return errors.Join(err, f.Close())
		})
	})
	sc.Step(`^the index of the repository "([^"]*)" names "([^"]*)"$`, func(name, entry string) error {
		return with(func(w *cliWorld) error {
			return os.WriteFile(filepath.Join(w.repository(name), ".git", "index"), gitIndex(entry), 0o600)
		})
	})
	sc.Step(`^the work tree of the repository "([^"]*)" holds a "([^"]*)" file$`, func(name, file string) error {
		return with(func(w *cliWorld) error {
			return os.WriteFile(filepath.Join(w.repository(name), filepath.FromSlash(file)), nil, 0o600)
		})
	})
	sc.Step(`^git is installed on this computer$`, func() error {
		return with(func(w *cliWorld) error {
			git, err := exec.LookPath("git")
			if err != nil {
				return errors.New("this scenario needs the real git on the PATH")
			}
			for _, f := range []string{"git", "git.exe"} {
				if err := os.Remove(filepath.Join(w.bin, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
			w.path = append(w.path, filepath.Dir(git))
			return nil
		})
	})
	sc.Step(`^the file "([^"]*)" is staged in the repository "([^"]*)"$`, func(file, name string) error {
		return with(func(w *cliWorld) error {
			p := filepath.Join(w.repository(name), filepath.FromSlash(file))
			if err := os.WriteFile(p, []byte("staged\n"), 0o600); err != nil {
				return err
			}
			_, err := w.realGit(name, "add", file)
			return err
		})
	})
	sc.Step(`^the repository "([^"]*)" has a pre-commit hook that writes a marker file$`, func(name string) error {
		return with(func(w *cliWorld) error {
			marker := filepath.ToSlash(filepath.Join(w.outside, gitHookMarker))
			hook := filepath.Join(w.repository(name), ".git", "hooks", "pre-commit")
			return os.WriteFile(hook, []byte("#!/bin/sh\necho ran > '"+marker+"'\n"), 0o700) //nolint:gosec // a hook must be executable
		})
	})
	sc.Step(`^the last commit of the repository "([^"]*)" is "([^"]*)"$`, func(name, subject string) error {
		return with(func(w *cliWorld) error {
			out, err := w.realGit(name, "log", "-1", "--format=%s")
			if err != nil {
				return err
			}
			if got := strings.TrimSpace(out); got != subject {
				return fmt.Errorf("the last commit is %q, want %q", got, subject)
			}
			return nil
		})
	})
	sc.Step(`^the hook left no marker file$`, func() error {
		return with(func(w *cliWorld) error {
			_, err := os.Stat(filepath.Join(w.outside, gitHookMarker))
			switch {
			case err == nil:
				return errors.New("the pre-commit hook ran: it left its marker file")
			case !errors.Is(err, os.ErrNotExist):
				return fmt.Errorf("the marker file: %w", err)
			}
			return nil
		})
	})
	sc.Step(`^"git" ran the subcommand "([^"]*)" on the repository "([^"]*)"$`, func(sub, name string) error {
		return with(func(w *cliWorld) error { return w.ranSubcommand(sub, name) })
	})
	sc.Step(`^the refusal names the "([^"]*)" "([^"]*)"$`, func(param, value string) error {
		return with(func(w *cliWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if want := w.expand(value); f.Error == nil || f.Error.Params[param] != want {
				return fmt.Errorf("refusal %s, want %s = %q", errText(f.Error), param, want)
			}
			return nil
		})
	})
}
