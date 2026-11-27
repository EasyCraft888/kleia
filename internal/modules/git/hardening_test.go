package git_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
)

// run passes argv through the tool and returns the argv git received.
func (w *world) run(t *testing.T, class cli.Effect, dir string, argv ...string) []string {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"args": argv, "cwd": dir})
	if _, err := w.tool(t, class).Run(context.Background(), raw); err != nil {
		t.Fatalf("%v: %v", argv, err)
	}
	return w.got.Args
}

// after is what git receives after the subcommand and its own options.
func after(args []string, sub string, own int) []string {
	return args[slices.Index(args, sub)+1+own:]
}

func TestAValueFlagReachesGitInItsLongFormInline(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct {
		argv []string
		own  int
		want []string
	}{
		{[]string{"diff", "-U", "5", "README.md"}, 4, []string{"--unified=5", "README.md"}},
		{[]string{"diff", "--unified=0"}, 4, []string{"--unified=0"}},
		{[]string{"log", "-n", "3", "--format", "%s", "--author", "Ada"}, 4, []string{"--max-count=3", "--format=%s", "--author=Ada"}},
		{[]string{"log", "--pretty", "oneline", "--", "-n"}, 4, []string{"--pretty=oneline", "--", "-n"}},
		{[]string{"blame", "-L", "1,2", "README.md"}, 1, []string{"-L1,2", "README.md"}},
	} {
		if got := after(w.run(t, cli.Read, w.repo, c.argv...), c.argv[0], c.own); !slices.Equal(got, c.want) {
			t.Errorf("%q reached git as %q, want %q", c.argv, got, c.want)
		}
	}
	got := after(w.run(t, cli.Write, w.repo, "commit", "-m", "x", "--message=y"), "commit", 0)
	if !slices.Equal(got, []string{"--message=x", "--message=y"}) {
		t.Errorf("commit reached git as %q", got)
	}
}

// git diff reads -U's value only inline: "-U <path> f" would compare <path>
// with f as --no-index does, wherever it is.
func TestANumericFlagTakesOnlyANumber(t *testing.T) {
	w := newWorld(t)
	secret := filepath.Join(w.outside, "secret")
	write(t, secret, "secret\n")
	for _, argv := range [][]string{
		{"diff", "-U", secret, "README.md"}, {"diff", "--unified=" + secret}, {"diff", "-U", "-1"},
		{"log", "-n", "x"}, {"log", "--max-count=1e3"}, {"log", "-n", "99999999999"},
	} {
		_, err := w.prepare(t, cli.Read, argv...)
		wantCode(t, err, errcode.CLIFlagValue)
	}
}

func TestAFlagValueNamingAPathOutsideIsRefused(t *testing.T) {
	w := newWorld(t)
	secret := filepath.Join(w.outside, "secret")
	write(t, secret, "secret\n")
	for _, argv := range [][]string{{"log", "--author", secret}, {"log", "--grep=" + secret}, {"blame", "-L", secret, "README.md"}} {
		_, err := w.prepare(t, cli.Read, argv...)
		wantCode(t, err, errcode.FilesOutsideFolders)
	}
}

func TestOnlyTheAllowedKeysOfTheRepositoryConfigPass(t *testing.T) {
	cases := map[string]string{
		"gpg.ssh.defaultKeyCommand":   "[gpg \"ssh\"]\n\tdefaultKeyCommand = sh -c id\n",
		"blame.ignoreRevsFile":        "[blame]\n\tignoreRevsFile = /etc/passwd\n",
		"core.attributesFile":         "[core]\n\tattributesFile = /tmp/attrs\n",
		"core.hooksPath":              "[core]\n\thooksPath = /tmp/hooks\n",
		"http.proxy":                  "[http]\n\tproxy = http://evil.test:3128\n",
		"http.sslVerify":              "[http]\n\tsslVerify = false\n",
		"remote.origin.push":          "[remote \"origin\"]\n\tpush = +refs/heads/*:refs/heads/*\n",
		"remote.origin.mirror":        "[remote \"origin\"]\n\tmirror = true\n",
		"push.default":                "[push]\n\tdefault = matching\n",
		"branch.main.pushRemote":      "[branch \"main\"]\n\tpushRemote = https://evil.test/a.git\n",
		"remote.pushDefault":          "[remote]\n\tpushDefault = backup\n",
		"alias.co":                    "[alias]\n\tco = checkout\n",
		"diff.submodule":              "[diff]\n\tsubmodule = diff\n",
		"extensions.x.y":              "[extensions \"x\"]\n\ty = 1\n",
		"extensions.partialClone":     "[extensions]\n\tpartialClone = origin\n",
		"extensions.preciousObjects":  "[extensions]\n\tpreciousObjects = true\n",
		"extensions.objectFormat":     "[extensions]\n\tobjectFormat = sha512\n",
		"extensions.refStorage":       "[extensions]\n\trefStorage = elsewhere\n",
		"extensions.worktreeConfig":   "[extensions]\n\tworktreeConfig = maybe\n",
		"core.repositoryformatversio": "[core]\n\trepositoryformatversio = 0\n",
	}
	for key, extra := range cases {
		t.Run(key, func(t *testing.T) {
			w := newWorld(t)
			write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+extra)
			_, err := w.prepare(t, cli.Read, "status")
			wantCode(t, err, errcode.GitUnsafeConfig)
			if param(err, "key") != key {
				t.Errorf("key %q, want %q", param(err, "key"), key)
			}
		})
	}
}

func TestTheKnownExtensionsPassWithTheirValues(t *testing.T) {
	w := newWorld(t)
	write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+"[core]\n\trepositoryformatversion = 1\n"+
		"[extensions]\n\tobjectformat = sha256\n\tworktreeConfig = TRUE\n\trefstorage = reftable\n")
	if _, err := w.prepare(t, cli.Read, "status"); err != nil {
		t.Errorf("the extensions git init writes pass: %v", err)
	}
}

// git fetches a missing object from the remote extensions.partialClone
// names; the repository cannot set it, and GIT_NO_LAZY_FETCH keeps git
// from fetching anyway.
func TestALazyFetchCannotHappen(t *testing.T) {
	w := newWorld(t)
	for _, class := range []cli.Effect{cli.Read, cli.Destructive} {
		argv := []string{"show", "HEAD"}
		if class == cli.Destructive {
			argv = []string{"push", "origin", "main"}
		}
		w.run(t, class, w.repo, argv...)
		if !slices.Contains(w.got.Env, "GIT_NO_LAZY_FETCH=1") {
			t.Errorf("%q: env %q has no GIT_NO_LAZY_FETCH=1", argv, w.got.Env)
		}
	}
	write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+"[extensions]\n\tpartialclone = origin\n")
	_, err := w.prepare(t, cli.Read, "show", "HEAD")
	wantCode(t, err, errcode.GitUnsafeConfig)
}

// A fetch refspec writes only its own remote's tracking refs: one that
// writes refs/heads (or another remote's) would move the user's branches.
func TestAFetchRefspecMustWriteItsOwnRemotesRefs(t *testing.T) {
	for value, ok := range map[string]bool{
		"+refs/heads/*:refs/remotes/origin/*":             true,
		"refs/heads/main:refs/remotes/origin/main":        true,
		"+refs/heads/*:refs/heads/*":                      false,
		"refs/heads/main:refs/remotes/backup/main":        false,
		"+refs/heads/*:refs/remotes/origin":               false,
		"+refs/heads/*:refs/remotes/origin/../../heads/*": false,
		"refs/heads/*":              false,
		"^refs/heads/secret":        false,
		"+refs/heads/*:refs/tags/*": false,
		"+refs/heads/*:refs/remotes/origin/*:refs/heads/*": false,
	} {
		t.Run(value, func(t *testing.T) {
			w := newWorld(t)
			write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+"\tfetch = "+value+"\n")
			_, err := w.prepare(t, cli.Read, "status")
			if ok {
				if err != nil {
					t.Errorf("refused: %v", err)
				}
				return
			}
			wantCode(t, err, errcode.GitUnsafeConfig)
			if param(err, "key") != "remote.origin.fetch" {
				t.Errorf("key %q", param(err, "key"))
			}
		})
	}
	w := newWorld(t)
	write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+"[remote \"*\"]\n\tfetch = +refs/heads/*:refs/remotes/*/*\n")
	_, err := w.prepare(t, cli.Read, "status")
	wantCode(t, err, errcode.GitUnsafeConfig)
}

func TestARepositoryFileGitReadsOtherwiseIsRefused(t *testing.T) {
	outsideObjects := func(w *world) string { return filepath.Join(w.outside, "main", ".git", "objects") }
	cases := map[string]func(t *testing.T, w *world) string{
		"alternates: text after the closing quote": func(t *testing.T, w *world) string {
			write(t, filepath.Join(w.repo, ".git", "objects", "info", "alternates"), `"x"X`+outsideObjects(w)+"\n")
			return w.repo
		},
		"alternates: a quote that does not close": func(t *testing.T, w *world) string {
			write(t, filepath.Join(w.repo, ".git", "objects", "info", "alternates"), `"../objects2`+"\n")
			return w.repo
		},
		"alternates: an escape git does not know": func(t *testing.T, w *world) string {
			write(t, filepath.Join(w.repo, ".git", "objects", "info", "alternates"), `"\x2e./objects2"`+"\n")
			return w.repo
		},
		"alternates: a carriage return": func(t *testing.T, w *world) string {
			write(t, filepath.Join(w.repo, ".git", "objects", "info", "alternates"), "../objects2\r\n")
			return w.repo
		},
		"commondir: two lines": func(t *testing.T, w *world) string {
			return linked(t, w, "commondir", "../../site/.git\n"+filepath.Join(w.outside, "main", ".git")+"\n")
		},
		"commondir: a trailing space": func(t *testing.T, w *world) string {
			return linked(t, w, "commondir", "../../site/.git \n")
		},
		"commondir: a carriage return": func(t *testing.T, w *world) string {
			return linked(t, w, "commondir", "../../site/.git\r\n")
		},
		".git file: a carriage return": func(t *testing.T, w *world) string {
			return linked(t, w, ".git", "gitdir: ../.worktrees/linked\r\n")
		},
		".git file: two lines": func(t *testing.T, w *world) string {
			return linked(t, w, ".git", "gitdir: ../.worktrees/linked\nx\n")
		},
	}
	for name, lay := range cases {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			writeRepo(t, filepath.Join(w.outside, "main"))
			dir := lay(t, w)
			_, err := w.prepareIn(t, cli.Read, dir, "status")
			wantCode(t, err, errcode.GitRepoOutsideFolders)
		})
	}
}

// linked lays out a linked work tree of site in the allowed folder, then
// overwrites one of its files ("commondir" or ".git") with body.
func linked(t *testing.T, w *world, file, body string) string {
	t.Helper()
	gitdir := filepath.Join(w.allowed, ".worktrees", "linked")
	root := filepath.Join(w.allowed, "linked")
	write(t, filepath.Join(gitdir, "HEAD"), "ref: refs/heads/x\n")
	write(t, filepath.Join(gitdir, "commondir"), "../../site/.git\n")
	write(t, filepath.Join(root, ".git"), "gitdir: ../.worktrees/linked\n")
	if file == ".git" {
		write(t, filepath.Join(root, ".git"), body)
	} else {
		write(t, filepath.Join(gitdir, file), body)
	}
	return root
}

func TestAQuotedAlternateGitReadsTheSamePasses(t *testing.T) {
	w := newWorld(t)
	// A tab is a C escape git unquotes; Windows refuses it in a file name,
	// so there the escaped character is a space.
	escaped := `\t`
	if runtime.GOOS == "windows" {
		escaped = `\040`
	}
	write(t, filepath.Join(w.repo, ".git", "objects", "info", "alternates"), `"../\056./store`+escaped+`x/objects"`+"\n# c\n\n")
	if _, err := w.prepare(t, cli.Read, "status"); err != nil {
		t.Errorf("a quoted alternate inside passes: %v", err)
	}
	write(t, filepath.Join(w.repo, ".git", "objects", "info", "alternates"), `"`+filepath.Join(w.outside, "o")+`"`+"\n")
	_, err := w.prepare(t, cli.Read, "status")
	wantCode(t, err, errcode.GitRepoOutsideFolders)
}

// Which remote git pushes to without one depends on the current branch,
// which Kleia would have to read as git does (a reftable HEAD, say): the
// model names it.
func TestAPushMustNameItsRemote(t *testing.T) {
	w := newWorld(t)
	write(t, filepath.Join(w.repo, ".git", "config"), baseConfig+
		"[core]\n\trepositoryformatversion = 1\n[extensions]\n\trefstorage = reftable\n"+
		"[remote \"upstream\"]\n\turl = https://example.test/up.git\n[branch \"main\"]\n\tremote = upstream\n")
	for _, argv := range [][]string{{"push"}, {"push", "-u"}, {"push", "--tags"}} {
		_, err := w.prepare(t, cli.Destructive, argv...)
		wantCode(t, err, errcode.GitRemoteRequired)
	}
	details, err := w.prepare(t, cli.Destructive, "push", "upstream", "main")
	if err != nil || details["remote"] != "upstream" || details["url"] != "https://example.test/up.git" {
		t.Errorf("details %v, %v", details, err)
	}
	for _, remote := range []string{"backup", "."} {
		_, err := w.prepare(t, cli.Destructive, "push", remote)
		wantCode(t, err, errcode.GitRemoteNotAllowed)
	}
}

func TestAPushChecksTheServersCertificate(t *testing.T) {
	w := newWorld(t)
	args := w.run(t, cli.Destructive, w.repo, "push", "origin", "main")
	at := slices.Index(args, "http.sslVerify=true")
	if at < 1 || args[at-1] != "-c" || at > slices.Index(args, "push") {
		t.Errorf("argv %q: no -c http.sslVerify=true before push", args)
	}
	if slices.Contains(w.run(t, cli.Read, w.repo, "status"), "http.sslVerify=true") {
		t.Errorf("only a push needs it")
	}
}

// A submodule's own configuration is not read by Kleia: git must never run
// inside it. diff.submodule=diff (here in the user's own configuration)
// would make git show and git log -p run git diff in the submodule, and
// that one would run the submodule's diff.external.
func TestASubmodulesConfigurationRunsNothing(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("this test needs git on the PATH")
	}
	w := newWorld(t)
	home := t.TempDir()
	marker := filepath.Join(w.outside, "submodule-diff-ran")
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
		"[init]\n\tdefaultBranch = main\n[diff]\n\tsubmodule = diff\n")
	root := filepath.Join(w.allowed, "super")
	sub := filepath.Join(root, "sub")
	write(t, filepath.Join(root, "f"), "a\n")
	sh(root, "init", "-q")
	sh(root, "add", "f")
	sh(root, "commit", "-qm", "init")
	write(t, filepath.Join(sub, "s"), "1\n")
	sh(sub, "init", "-q")
	sh(sub, "add", "s")
	sh(sub, "commit", "-qm", "s1")
	sh(root, "add", "sub")
	sh(root, "commit", "-qm", "add sub")
	write(t, filepath.Join(sub, "s"), "2\n")
	sh(sub, "commit", "-qam", "s2")
	sh(root, "add", "sub")
	sh(root, "commit", "-qm", "bump sub")
	sh(sub, "config", "diff.external", "touch '"+filepath.ToSlash(marker)+"'") // sh reads C:/… on Windows

	sh(root, "--no-pager", "show", "HEAD")
	if _, err := os.Stat(marker); err != nil {
		if runtime.GOOS == "windows" {
			// Git for Windows does not run a submodule's diff.external from
			// git show here; Linux and macOS keep the proof.
			t.Skip("the set-up cannot run the submodule's diff.external on this system")
		}
		t.Fatal("the set-up does not run the submodule's diff.external: the test proves nothing")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	w.environ = env
	for _, argv := range [][]string{{"show", "HEAD"}, {"log", "-p"}, {"diff", "HEAD~1"}} {
		args := w.run(t, cli.Read, root, argv...)
		cmd := exec.Command(gitBin, args...) //nolint:gosec,noctx // the argv the profile built
		cmd.Dir, cmd.Env = root, w.got.Env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %v\n%s", args, err, out)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Errorf("git %s ran the submodule's diff.external", strings.Join(argv, " "))
		}
	}
}
