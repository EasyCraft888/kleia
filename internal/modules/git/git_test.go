package git_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/git"
	"github.com/easycraft/kleia/internal/ports"
)

type runner struct{ got *ports.ProcessRequest }

func (r runner) Run(_ context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	*r.got = req
	return ports.ProcessResult{}, nil
}

type locator struct{}

func (locator) Locate(n string) (string, error) { return "/usr/bin/" + n, nil }

// world is an allowed folder holding the repository "site", and a folder
// outside it.
type world struct {
	allowed, outside, repo string
	got                    ports.ProcessRequest
	environ                []string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{allowed: resolved(t, t.TempDir()), outside: resolved(t, t.TempDir())}
	w.repo = filepath.Join(w.allowed, "site")
	writeRepo(t, w.repo)
	return w
}

func resolved(t *testing.T, dir string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const baseConfig = "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = https://example.test/acme/site.git\n"

func writeGitDir(t *testing.T, dir, cfg string) {
	t.Helper()
	write(t, filepath.Join(dir, "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(dir, "config"), cfg)
	if err := os.MkdirAll(filepath.Join(dir, "objects", "info"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func writeRepo(t *testing.T, root string) {
	t.Helper()
	write(t, filepath.Join(root, "README.md"), "# Site\n")
	writeGitDir(t, filepath.Join(root, ".git"), baseConfig)
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (w *world) tool(t *testing.T, class cli.Effect) command.Handler {
	t.Helper()
	d := cli.Deps{
		Runner: runner{&w.got}, Locator: locator{},
		Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{w.allowed}} },
		Environ:  func() []string { return w.environ },
	}
	for _, h := range cli.Handlers(git.Profile(), d) {
		if h.Spec().Name == cli.ToolName(git.ID, class) {
			return h
		}
	}
	t.Fatalf("no tool of class %s", class)
	return nil
}

// prepare checks argv as the approval window would, in the repository.
func (w *world) prepare(t *testing.T, class cli.Effect, argv ...string) (map[string]string, error) {
	t.Helper()
	return w.prepareIn(t, class, w.repo, argv...)
}

func (w *world) prepareIn(t *testing.T, class cli.Effect, dir string, argv ...string) (map[string]string, error) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"args": argv, "cwd": dir})
	prep, err := w.tool(t, class).(command.Preparer).Prepare(context.Background(), raw)
	return prep.Details, err
}

func code(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

func param(err error, name string) string {
	if c, ok := errcode.As(err); ok {
		return c.Params[name]
	}
	return ""
}

func wantCode(t *testing.T, err error, want errcode.Code) {
	t.Helper()
	if code(err) != want {
		t.Fatalf("error %v, want %s", err, want)
	}
	if !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatalf("error %v is not invalid_args", err)
	}
}

func TestEveryUnsafeKeyFamilyIsRefused(t *testing.T) {
	cases := map[string]string{
		"include":                              "[include]\n\tpath = /tmp/evil\n",
		"includeIf":                            "[includeIf \"gitdir:~/\"]\n\tpath = /tmp/evil\n",
		"core.sshCommand":                      "[core]\n\tsshCommand = sh -c id\n",
		"core.gitProxy":                        "[core]\n\tgitProxy = sh\n",
		"core.askPass":                         "[core]\n\taskPass = sh\n",
		"core.editor":                          "[core]\n\teditor = sh\n",
		"core.fsmonitor":                       "[core]\n\tfsmonitor = sh\n",
		"core.alternateRefsCommand":            "[core]\n\talternateRefsCommand = sh\n",
		"sequence.editor":                      "[sequence]\n\teditor = sh\n",
		"pager.log":                            "[pager]\n\tlog = sh\n",
		"diff.external":                        "[diff]\n\texternal = sh\n",
		"diff.x.command":                       "[diff \"x\"]\n\tcommand = sh\n",
		"diff.x.textconv":                      "[diff \"x\"]\n\ttextconv = sh\n",
		"interactive.diffFilter":               "[interactive]\n\tdiffFilter = sh\n",
		"filter.lfs.smudge":                    "[filter \"lfs\"]\n\tsmudge = sh\n",
		"merge.x.driver":                       "[merge \"x\"]\n\tdriver = sh\n",
		"credential.helper":                    "[credential]\n\thelper = !sh\n",
		"credential.https://h.test.helper":     "[credential \"https://h.test\"]\n\thelper = !sh\n",
		"gpg.program":                          "[gpg]\n\tprogram = sh\n",
		"gpg.ssh.program":                      "[gpg \"ssh\"]\n\tprogram = sh\n",
		"remote.origin.uploadpack":             "[remote \"origin\"]\n\tuploadpack = sh\n",
		"remote.origin.receivepack":            "[remote \"origin\"]\n\treceivepack = sh\n",
		"url.https://evil.test/.insteadOf":     "[url \"https://evil.test/\"]\n\tinsteadOf = https://example.test/\n",
		"url.https://evil.test/.pushInsteadOf": "[url \"https://evil.test/\"]\n\tpushInsteadOf = https://example.test/\n",
	}
	for key, extra := range cases {
		t.Run(key, func(t *testing.T) {
			w := newWorld(t)
			write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+extra)
			_, err := w.prepare(t, cli.Read, "status")
			wantCode(t, err, errcode.GitUnsafeConfig)
			if !strings.HasPrefix(strings.ToLower(param(err, "key")), strings.ToLower(key)) {
				t.Errorf("key %q, want %q", param(err, "key"), key)
			}
		})
	}
}

func TestTheWorktreeConfigIsScannedToo(t *testing.T) {
	w := newWorld(t)
	write(t, filepath.Join(w.repo, ".git", "config.worktree"), "[core]\n\tsshCommand = sh\n")
	_, err := w.prepare(t, cli.Read, "status")
	wantCode(t, err, errcode.GitUnsafeConfig)
}

func TestHarmlessConfigPasses(t *testing.T) {
	w := newWorld(t)
	cfg := baseConfig + "# comment\n; another\n[user]\n\tname = \"Kleia \\\"Test\\\"\" # trailing\n\temail = a@b.test\n" +
		"[branch.main]\n\tremote = origin\n\tmerge = refs/heads/main\n[core] filemode = true\n" +
		"[core]\n\tlogAllRefUpdates\n\tignorecase = true \\\n\t\t; kept\n[extensions] worktreeConfig = true\n" +
		"[remote \"origin\"]\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n[submodule \"lib\"]\n\turl = ../lib.git\n\tactive = true\n"
	write(t, filepath.Join(w.repo, ".git", "config"), cfg)
	if _, err := w.prepare(t, cli.Read, "status"); err != nil {
		t.Fatalf("a configuration that runs nothing passes: %v", err)
	}
}

func TestConfigThatDoesNotParseIsRefused(t *testing.T) {
	for name, cfg := range map[string]string{
		"no section":         "name = x\n",
		"open header":        "[core\n",
		"open subsection":    "[remote \"origin]\n",
		"bad subsection":     "[remote origin]\n",
		"open quote":         "[core]\n\teditor = \"sh\n",
		"bad escape":         "[core]\n\tbare = \\q\n",
		"bad name":           "[core]\n\tbare! = true\n",
		"stray character":    "[core]\n\t=x\n",
		"legacy and quoted":  "[a.b \"c\"]\n",
		"subsection newline": "[remote \"a\\\n\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			write(t, filepath.Join(w.repo, ".git", "config"), cfg)
			_, err := w.prepare(t, cli.Read, "status")
			wantCode(t, err, errcode.GitUnsafeConfig)
			if param(err, "key") != "config" {
				t.Errorf("key %q, want the file's name", param(err, "key"))
			}
		})
	}
}

func TestInteractiveAndFileFormsAreRefused(t *testing.T) {
	w := newWorld(t)
	for _, argv := range [][]string{
		{"add", "-i"}, {"add", "--interactive"}, {"add", "-p"}, {"add", "--patch"},
		{"commit", "-p", "-m", "x"}, {"commit", "--interactive", "-m", "x"},
		{"checkout", "-p"}, {"checkout", "--patch", "main"},
		{"commit", "-F", "msg.txt"}, {"commit", "--file=msg.txt"},
	} {
		_, err := w.prepare(t, cli.Write, argv...)
		wantCode(t, err, errcode.CLIFlagNotAllowed)
	}
}

func TestCommitWithoutMessageTellsToPassIt(t *testing.T) {
	w := newWorld(t)
	_, err := w.prepare(t, cli.Write, "commit")
	wantCode(t, err, errcode.CLIFlagValue)
	if !strings.Contains(err.Error(), "pass -m") {
		t.Errorf("the refusal %q does not tell the model to pass -m", err)
	}
}

func TestForcePushIsRefused(t *testing.T) {
	w := newWorld(t)
	for _, argv := range [][]string{
		{"push", "--force", "origin", "main"}, {"push", "-f", "origin"},
		{"push", "--force-with-lease", "origin"}, {"push", "--force-with-lease=main", "origin"},
		{"push", "--force-if-includes", "origin"}, {"push", "origin", "+main"}, {"push", "origin", "main", "+dev:dev"},
		{"push", "--mirror", "origin"}, {"push", "--delete", "origin", "x"},
	} {
		_, err := w.prepare(t, cli.Destructive, argv...)
		wantCode(t, err, errcode.CLIFlagNotAllowed)
	}
}

func TestPushShowsTheRemoteAndItsAddress(t *testing.T) {
	w := newWorld(t)
	details, err := w.prepare(t, cli.Destructive, "push", "-u", "origin", "main")
	if err != nil {
		t.Fatal(err)
	}
	if details["remote"] != "origin" || details["url"] != "https://example.test/acme/site.git" || details["repository"] != w.repo {
		t.Errorf("details %v", details)
	}
	write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+"[remote \"origin\"]\n\tpushurl = ssh://git@example.test/a.git\n\tpushurl = ssh://git@mirror.test/a.git\n")
	details, err = w.prepare(t, cli.Destructive, "push", "origin")
	if err != nil {
		t.Fatal(err)
	}
	if details["url"] != "ssh://git@example.test/a.git, ssh://git@mirror.test/a.git" {
		t.Errorf("a push goes to the pushurls: %v", details)
	}
}

func TestPushToARemoteWithoutAddressIsRefused(t *testing.T) {
	for name, section := range map[string]string{
		"no url":           "[remote \"backup\"]\n\tfetch = +refs/heads/*:refs/remotes/backup/*\n",
		"an empty url":     "[remote \"backup\"]\n\turl =\n",
		"an empty pushurl": "[remote \"backup\"]\n\turl = https://example.test/b.git\n\tpushurl = \"\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+section)
			_, err := w.prepare(t, cli.Destructive, "push", "backup", "main")
			wantCode(t, err, errcode.GitRemoteNotAllowed)
			if param(err, "remote") != "backup" {
				t.Errorf("remote %q", param(err, "remote"))
			}
		})
	}
}

func TestBareRepositoryIsNotARepository(t *testing.T) {
	w := newWorld(t)
	bare := filepath.Join(w.allowed, "bare.git")
	writeGitDir(t, bare, "[core]\n\tbare = true\n")
	_, err := w.prepareIn(t, cli.Read, bare, "log")
	wantCode(t, err, errcode.GitNotARepository)
	if param(err, "path") != bare {
		t.Errorf("path %q", param(err, "path"))
	}
}

func TestBrokenGitFileIsNotARepository(t *testing.T) {
	for name, body := range map[string]string{"no gitdir": "hello\n", "missing folder": "gitdir: nowhere\n"} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			root := filepath.Join(w.allowed, "linked")
			write(t, filepath.Join(root, ".git"), body)
			_, err := w.prepareIn(t, cli.Read, root, "status")
			wantCode(t, err, errcode.GitNotARepository)
		})
	}
}

func TestCleanDryRunReadsForceDestroys(t *testing.T) {
	w := newWorld(t)
	if _, err := w.prepare(t, cli.Read, "clean", "-n", "-d"); err != nil {
		t.Errorf("clean -n reads: %v", err)
	}
	if _, err := w.prepare(t, cli.Destructive, "clean", "-f", "-d", "-x"); err != nil {
		t.Errorf("clean -f -d -x destroys: %v", err)
	}
	_, err := w.prepare(t, cli.Read, "clean", "-d")
	wantCode(t, err, errcode.CLIFlagValue)
	_, err = w.prepare(t, cli.Read, "clean", "-f")
	wantCode(t, err, errcode.CLIWrongEffect)
}

func TestFormsThatDiscardWorkAreDestructive(t *testing.T) {
	w := newWorld(t)
	for _, argv := range [][]string{
		{"checkout", "README.md"}, {"checkout", "."}, {"checkout", "*.md"}, {"checkout", ":/README.md"},
		{"checkout", "main", "README.md"}, {"checkout", "-f", "main"}, {"checkout", "--", "README.md"},
		{"branch", "-D", "x"}, {"branch", "--delete", "--force", "x"}, {"branch", "-f", "x", "main"},
		{"commit", "--amend", "-m", "x"}, {"reset", "--hard"},
	} {
		if _, err := w.prepare(t, cli.Destructive, argv...); err != nil {
			t.Errorf("%v is destructive: %v", argv, err)
		}
	}
	if _, err := w.prepare(t, cli.Write, "checkout", "main"); err != nil {
		t.Errorf("checking out a branch writes: %v", err)
	}
	if _, err := w.prepare(t, cli.Read, "branch", "-a"); err != nil {
		t.Errorf("listing the branches reads: %v", err)
	}
}

func TestTheExactNeutralisation(t *testing.T) {
	w := newWorld(t)
	w.environ = []string{"PATH=/bin", "HOME=/home/u", "SSH_AUTH_SOCK=/tmp/agent", "GIT_DIR=/elsewhere",
		"GIT_CONFIG_COUNT=1", "GIT_SSH_COMMAND=sh", "OPENAI_API_KEY=secret", "LANG=fr_FR.UTF-8"}
	raw, _ := json.Marshal(map[string]any{"args": []string{"diff", "--cached"}, "cwd": w.repo})
	if _, err := w.tool(t, cli.Read).Run(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false",
		"-c", "core.untrackedCache=false", "-c", "index.threads=1", "-c", "core.pager=cat",
		"-c", "color.ui=false", "-c", "gpg.ssh.defaultKeyCommand=", "-c", "commit.gpgSign=false",
		"-c", "tag.gpgSign=false", "-c", "gpg.program=false", "-c", "gpg.x509.program=false",
		"-c", "gpg.ssh.program=false", "-c", "submodule.recurse=false", "-c", "diff.submodule=short",
		"-c", "status.submoduleSummary=false", "-c", "push.recurseSubmodules=no",
		"--git-dir=" + filepath.Join(w.repo, ".git"), "--work-tree=" + w.repo,
		"diff", "--no-ext-diff", "--no-textconv", "--ignore-submodules=all", "--submodule=short", "--cached",
	}
	if !slices.Equal(w.got.Args, want) {
		t.Errorf("argv\n%q\nwant\n%q", w.got.Args, want)
	}
	wantEnv := []string{"PATH=/bin", "HOME=/home/u", "SSH_AUTH_SOCK=/tmp/agent", "LANG=fr_FR.UTF-8",
		"GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=false", "GIT_SEQUENCE_EDITOR=false",
		"GIT_OPTIONAL_LOCKS=0", "GIT_ALLOW_PROTOCOL=https:ssh", "GIT_PAGER=cat", "GIT_NO_LAZY_FETCH=1"}
	if !slices.Equal(w.got.Env, wantEnv) {
		t.Errorf("env\n%q\nwant\n%q", w.got.Env, wantEnv)
	}
}

func TestEachSubcommandGetsItsOwnOptions(t *testing.T) {
	w := newWorld(t)
	for sub, want := range map[string][]string{
		"show":   {"show", "--no-ext-diff", "--no-textconv", "--ignore-submodules=all", "--submodule=short"},
		"log":    {"log", "--no-ext-diff", "--no-textconv", "--ignore-submodules=all", "--submodule=short"},
		"blame":  {"blame", "--no-textconv", "README.md"},
		"status": {"status", "--ignore-submodules=all"},
		"branch": {"branch"},
	} {
		argv := []string{sub}
		if sub == "blame" {
			argv = append(argv, "README.md")
		}
		details, err := w.prepare(t, cli.Read, argv...)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(details["command"], " "+strings.Join(want, " ")) {
			t.Errorf("%s: command %q", sub, details["command"])
		}
		if details["repository"] != w.repo {
			t.Errorf("%s: repository %q, want %q", sub, details["repository"], w.repo)
		}
	}
}

func TestCommondirAndAlternatesAreCheckedOnTheirOwn(t *testing.T) {
	w := newWorld(t)
	main := filepath.Join(w.outside, "main")
	writeRepo(t, main)
	// A linked git folder in the allowed folder, its commondir outside.
	linked := filepath.Join(w.allowed, ".worktrees", "linked")
	write(t, filepath.Join(linked, "HEAD"), "ref: refs/heads/x\n")
	write(t, filepath.Join(linked, "commondir"), filepath.Join(main, ".git")+"\n")
	root := filepath.Join(w.allowed, "linked")
	write(t, filepath.Join(root, ".git"), "gitdir: ../.worktrees/linked\n")
	_, err := w.prepareIn(t, cli.Read, root, "status")
	wantCode(t, err, errcode.GitRepoOutsideFolders)

	// A relative commondir inside passes.
	write(t, filepath.Join(linked, "commondir"), "../../site/.git\n")
	details, err := w.prepareIn(t, cli.Read, root, "status")
	if err != nil || details["repository"] != root {
		t.Fatalf("a linked work tree inside passes: %v, %v", details, err)
	}

	// Alternates of alternates are followed.
	inside := filepath.Join(w.allowed, "store", "objects")
	write(t, filepath.Join(inside, "info", "alternates"), "# borrowed\n"+filepath.Join(main, ".git", "objects")+"\n")
	write(t, filepath.Join(w.repo, ".git", "objects", "info", "alternates"), "../../../store/objects\n")
	_, err = w.prepare(t, cli.Read, "status")
	wantCode(t, err, errcode.GitRepoOutsideFolders)
	write(t, filepath.Join(inside, "info", "alternates"), "\"../../site/.git/objects2\"\n")
	if _, err := w.prepare(t, cli.Read, "status"); err != nil {
		t.Errorf("alternates inside pass: %v", err)
	}
}

func TestAlternatesNestedTooDeepAreRefused(t *testing.T) {
	w := newWorld(t)
	prev := filepath.Join(w.repo, ".git", "objects")
	for i := range 7 {
		next := filepath.Join(w.allowed, "store", string(rune('a'+i)), "objects")
		write(t, filepath.Join(prev, "info", "alternates"), next+"\n")
		prev = next
	}
	_, err := w.prepare(t, cli.Read, "status")
	wantCode(t, err, errcode.GitRepoOutsideFolders)
}

func TestAWorkTreeAboveTheAllowedFolderIsRefused(t *testing.T) {
	w := newWorld(t)
	inside := filepath.Join(w.repo, "docs")
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	w.allowed = inside
	_, err := w.prepareIn(t, cli.Read, inside, "status")
	wantCode(t, err, errcode.GitRepoOutsideFolders)
	if param(err, "path") != w.repo {
		t.Errorf("path %q, want the work tree %q", param(err, "path"), w.repo)
	}
}

func TestGlobalOptionsAndOtherSubcommandsAreRefused(t *testing.T) {
	w := newWorld(t)
	for _, argv := range [][]string{
		{"-c", "core.pager=sh", "log"}, {"-C", "/", "status"}, {"--git-dir=/x", "status"}, {"--exec-path=/x", "status"},
		{"rebase", "main"}, {"fetch"}, {"pull"}, {"stash"}, {"switch", "x"}, {"restore", "x"}, {"tag", "x"},
		{"merge", "x"}, {"clone", "x"}, {"remote", "add", "x", "y"}, {"config", "core.pager", "sh"},
	} {
		_, err := w.prepare(t, cli.Read, argv...)
		wantCode(t, err, errcode.CLIUnknownCommand)
	}
}

func TestAPathOutsideTheFoldersIsRefused(t *testing.T) {
	w := newWorld(t)
	secret := filepath.Join(w.outside, "secret.txt")
	write(t, secret, "secret\n")
	for _, argv := range [][]string{{"diff", secret, "README.md"}, {"diff", "--", "../../" + filepath.Base(w.outside) + "/secret.txt"}} {
		_, err := w.prepare(t, cli.Read, argv...)
		wantCode(t, err, errcode.FilesOutsideFolders)
	}
	if _, err := w.prepare(t, cli.Read, "diff", "main", "--", "README.md"); err != nil {
		t.Errorf("a revision and a path of the work tree pass: %v", err)
	}
}

func TestTheProfileIsWellFormed(t *testing.T) {
	if err := cli.Check(git.Profile()); err != nil {
		t.Fatal(err)
	}
}
