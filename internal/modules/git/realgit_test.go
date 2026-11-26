package git_test

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // git's index checksum, not a security hash
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

// realGit is the git of this computer, run in dir with env; it returns
// what git printed.
type realGit struct {
	bin string
	env []string
}

func newRealGit(t *testing.T) realGit {
	t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("this test needs git on the PATH")
	}
	home := t.TempDir()
	write(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = T\n\temail = t@example.test\n[init]\n\tdefaultBranch = main\n")
	return realGit{bin: bin, env: []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}}
}

func (g realGit) run(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command(g.bin, append([]string{"-c", "core.hooksPath=" + os.DevNull}, args...)...) //nolint:gosec,noctx // the test's own arguments
	cmd.Dir, cmd.Env, cmd.Stdin = dir, g.env, strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q: %v\n%s", args, err, out)
	}
	return string(out)
}

// repo makes a real repository at root holding README.md, committed.
func (g realGit) repo(t *testing.T, root string, args ...string) {
	t.Helper()
	write(t, filepath.Join(root, "README.md"), "# Site\n")
	g.run(t, root, "", append([]string{"init", "-q"}, args...)...)
	g.run(t, root, "", "add", "README.md")
	g.run(t, root, "", "commit", "-qm", "init")
}

// Every index git itself writes passes: versions 2, 3 (an intent to add)
// and 4, a split index, a SHA-256 repository.
func TestTheIndexesGitWritesPass(t *testing.T) {
	g := newRealGit(t)
	for name, lay := range map[string]func(t *testing.T, root string){
		"v2": func(*testing.T, string) {},
		"v3": func(t *testing.T, root string) {
			write(t, filepath.Join(root, "new.txt"), "n\n")
			g.run(t, root, "", "add", "-N", "new.txt")
		},
		"v4": func(t *testing.T, root string) {
			write(t, filepath.Join(root, "docs", "a.md"), "a\n")
			write(t, filepath.Join(root, "docs", "ab.md"), "b\n")
			g.run(t, root, "", "add", "docs")
			g.run(t, root, "", "update-index", "--index-version", "4")
		},
		"split": func(t *testing.T, root string) {
			g.run(t, root, "", "update-index", "--split-index")
			write(t, filepath.Join(root, "new.txt"), "n\n")
			g.run(t, root, "", "add", "new.txt")
			write(t, filepath.Join(root, "README.md"), "# Changed\n")
			g.run(t, root, "", "add", "README.md")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			root := filepath.Join(w.allowed, "real")
			g.repo(t, root)
			lay(t, root)
			for class, argv := range map[cli.Effect][]string{cli.Read: {"diff"}, cli.Write: {"add", "README.md"}} {
				if _, err := w.prepareIn(t, class, root, argv...); err != nil {
					t.Errorf("%s: %v", class, err)
				}
			}
		})
	}
	t.Run("sha256", func(t *testing.T) {
		w := newWorld(t)
		root := filepath.Join(w.allowed, "real")
		g.repo(t, root, "--object-format=sha256")
		if _, err := w.prepareIn(t, cli.Read, root, "diff"); err != nil {
			t.Error(err)
		}
	})
}

// The review's repros: an index naming a file outside the work tree, or
// in its git folder. The real git reads or writes it (the set-up proves
// it); through the tool, git never runs.
func TestACraftedIndexNeverReachesGit(t *testing.T) {
	g := newRealGit(t)
	// out is a folder outside the allowed one, two levels above the work
	// tree <allowed>/real.
	for name, c := range map[string]struct {
		entry func(out string) string
		class cli.Effect
		argv  []string
		// done tells whether git, run on its own, did what the index asks.
		done func(root, out, printed string) bool
	}{
		"diff prints a file outside": {
			entry: func(string) string { return "../../outside/secret.txt" },
			class: cli.Read, argv: []string{"diff"},
			done: func(_, _, printed string) bool { return strings.Contains(printed, "TOP-SECRET") },
		},
		"diff prints a file by its absolute path": {
			entry: func(out string) string { return filepath.ToSlash(filepath.Join(out, "secret.txt")) },
			class: cli.Read, argv: []string{"diff"},
			done: func(_, _, printed string) bool { return strings.Contains(printed, "TOP-SECRET") },
		},
		"checkout writes outside": {
			entry: func(string) string { return "notes/../../../outside/x.sh" },
			class: cli.Write, argv: []string{"checkout", "notes"},
			done: func(_, out, _ string) bool { return exists(filepath.Join(out, "x.sh")) },
		},
		"checkout writes a hook": {
			entry: func(string) string { return ".git/hooks/pre-commit" },
			class: cli.Destructive, argv: []string{"checkout", "--", "."},
			done: func(root, _, _ string) bool { return exists(filepath.Join(root, ".git", "hooks", "pre-commit")) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.HasPrefix(c.entry(""), "/") {
				t.Skip("an absolute index path is a Unix one")
			}
			w := newWorld(t)
			out := filepath.Join(filepath.Dir(w.allowed), "outside")
			root := filepath.Join(w.allowed, "real")
			write(t, filepath.Join(out, "secret.txt"), "TOP-SECRET\n")
			g.repo(t, root)
			oid, _ := hex.DecodeString(strings.TrimSpace(g.run(t, root, "echo pwned\n", "hash-object", "-w", "--stdin")))
			entry := c.entry(out)
			index := indexFile(2, 20, []ixEntry{{name: entry, oid: oid}})
			lay := func() {
				t.Helper()
				for _, p := range []string{filepath.Join(out, "x.sh"), filepath.Join(root, ".git", "hooks", "pre-commit")} {
					if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(filepath.Join(root, ".git", "index"), index, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			lay()
			cmd := exec.Command(g.bin, append([]string{"-c", "core.hooksPath=" + os.DevNull}, c.argv...)...) //nolint:gosec,noctx // the repro
			cmd.Dir, cmd.Env = root, g.env
			printed, _ := cmd.CombinedOutput()
			if !c.done(root, out, string(printed)) {
				t.Fatalf("git on its own does not follow the index: the test proves nothing\n%s", printed)
			}
			lay()

			w.got.Path = ""
			w.environ = g.env
			raw, _ := json.Marshal(map[string]any{"args": c.argv, "cwd": root})
			_, err := w.tool(t, c.class).Run(t.Context(), raw)
			wantCode(t, err, errcode.GitUnsafeIndex)
			if param(err, "path") != entry {
				t.Errorf("path %q, want %q", param(err, "path"), entry)
			}
			if w.got.Path != "" || c.done(root, out, "") {
				t.Error("git ran on the crafted index")
			}
		})
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// A signature is checked by a program (gpg.program, gpg.x509.program,
// gpg.ssh.program): the user's own configuration could name one, the
// commits are the repository's. log --format=%G? runs none but false.
func TestCheckingASignatureRunsNoProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the marker program is a shell script")
	}
	g := newRealGit(t)
	for format, sig := range map[string]string{
		"openpgp": "-----BEGIN PGP SIGNATURE-----\n\nAAAA\n-----END PGP SIGNATURE-----",
		"x509":    "-----BEGIN SIGNED MESSAGE-----\n\nAAAA\n-----END SIGNED MESSAGE-----",
		"ssh":     "-----BEGIN SSH SIGNATURE-----\nAAAA\n-----END SSH SIGNATURE-----",
	} {
		t.Run(format, func(t *testing.T) {
			w := newWorld(t)
			root := filepath.Join(w.allowed, "real")
			g.repo(t, root)
			marker := filepath.Join(w.outside, "verifier-ran")
			program := filepath.Join(w.outside, "verifier")
			write(t, program, "#!/bin/sh\ntouch '"+marker+"'\nexit 1\n")
			if err := os.Chmod(program, 0o700); err != nil { //nolint:gosec // the marker program runs
				t.Fatal(err)
			}
			home := strings.TrimPrefix(g.env[0], "HOME=")
			write(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = T\n\temail = t@example.test\n"+
				"[gpg]\n\tprogram = "+program+"\n[gpg \"x509\"]\n\tprogram = "+program+"\n"+
				"[gpg \"ssh\"]\n\tprogram = "+program+"\n\tallowedSignersFile = "+filepath.Join(w.outside, "signers")+"\n")
			write(t, filepath.Join(w.outside, "signers"), "t@example.test ssh-ed25519 AAAA\n")
			tree := strings.TrimSpace(g.run(t, root, "", "rev-parse", "HEAD^{tree}"))
			body := "tree " + tree + "\nauthor T <t@example.test> 1 +0000\ncommitter T <t@example.test> 1 +0000\ngpgsig " +
				strings.ReplaceAll(sig, "\n", "\n ") + "\n\nforged\n"
			commit := strings.TrimSpace(g.run(t, root, body, "hash-object", "-t", "commit", "-w", "--stdin"))
			g.run(t, root, "", "update-ref", "HEAD", commit)

			g.run(t, root, "", "log", "-n", "1", "--format=%G?")
			if !exists(marker) {
				t.Fatal("git on its own runs no verifier: the test proves nothing")
			}
			if err := os.Remove(marker); err != nil {
				t.Fatal(err)
			}
			w.environ = g.env
			args := w.run(t, cli.Read, root, "log", "-n", "1", "--format=%G?")
			cmd := exec.Command(g.bin, args...) //nolint:gosec,noctx // the argv the profile built
			cmd.Dir, cmd.Env = root, w.got.Env
			out, _ := cmd.CombinedOutput()
			if exists(marker) {
				t.Errorf("checking the %s signature ran the user's verifier\n%s", format, out)
			}
		})
	}
}

// The untracked cache (the index's UNTR extension) names folders of the
// work tree that Kleia does not check, and git, using it, would trust
// them. core.untrackedCache=false has git drop it unread: a crafted one,
// naming ../../outs, is never consulted. Whether git consults it shows in
// its trace2 statistics of read_directory (opendir, node-creation…).
func TestTheUntrackedCacheIsNeverConsulted(t *testing.T) {
	g := newRealGit(t)
	w := newWorld(t)
	root := filepath.Join(w.allowed, "real")
	g.repo(t, root)
	write(t, filepath.Join(root, "zzzzzzzzzz", "u"), "u\n")
	home := strings.TrimPrefix(g.env[0], "HOME=")
	write(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = T\n\temail = t@example.test\n[core]\n\tuntrackedCache = true\n")
	g.run(t, root, "", "update-index", "--untracked-cache")
	g.run(t, root, "", "status")
	indexPath := filepath.Join(root, ".git", "index")
	data, err := os.ReadFile(indexPath) //nolint:gosec // the test's repository
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(data, []byte("UNTR"))
	if at < 0 || !bytes.Contains(data[at:], []byte("zzzzzzzzzz")) {
		t.Fatal("git wrote no untracked cache naming the folder: the test proves nothing")
	}
	crafted := bytes.ReplaceAll(data[:len(data)-20], []byte("zzzzzzzzzz"), []byte("../../outs"))
	sum := sha1.Sum(crafted) //nolint:gosec // git's index checksum
	if err := os.WriteFile(indexPath, append(crafted, sum[:]...), 0o600); err != nil {
		t.Fatal(err)
	}
	consulted := func(cmd *exec.Cmd) bool {
		t.Helper()
		trace := filepath.Join(t.TempDir(), "trace")
		cmd.Env = append(cmd.Env, "GIT_TRACE2_PERF="+trace)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v\n%s", cmd.Args, err, out)
		}
		perf, err := os.ReadFile(trace) //nolint:gosec // the test's trace
		if err != nil {
			t.Fatal(err)
		}
		return bytes.Contains(perf, []byte("node-creation:")) || bytes.Contains(perf, []byte("opendir:"))
	}

	plain := exec.Command(g.bin, "status") //nolint:gosec,noctx // the test's own git
	plain.Env = slices.Clone(g.env)
	if !consulted(plain) {
		t.Fatal("git on its own does not consult the untracked cache: the test proves nothing")
	}
	if err := os.WriteFile(indexPath, append(crafted, sum[:]...), 0o600); err != nil {
		t.Fatal(err)
	}
	w.environ = g.env
	args := w.run(t, cli.Read, root, "status")
	profiled := exec.Command(g.bin, args...) //nolint:gosec,noctx // the argv the profile built
	profiled.Env = slices.Clone(w.got.Env)
	if consulted(profiled) {
		t.Error("git consulted the repository's untracked cache")
	}
}

// ieotIndex is the review's crafted index (ieot.py): n entries Kleia reads
// in order (assume-unchanged, so git diff ignores them), then an unknown
// optional extension whose body is one more entry, hidden, then an IEOT
// and an EOIE extension that have a threaded load read its first block
// from that body. Sequentially, the hidden entry is never an entry.
func ieotIndex(hidden string, oid []byte, n int) []byte {
	entry := func(name string, flags uint16) []byte {
		e := make([]byte, 0, 72+len(name))
		e = append(e, make([]byte, 24)...)
		e = append(e, be32(0o100644)...)
		e = append(e, make([]byte, 8)...)
		e = append(e, be32(2)...)
		e = append(e, oid...)
		e = binary.BigEndian.AppendUint16(e, flags|uint16(min(len(name), 0xfff))) //nolint:gosec // bounded
		e = append(e, name...)
		return append(e, make([]byte, 8-len(e)%8)...)
	}
	body := append([]byte("DIRC"), be32(2)...)
	body = append(body, be32(uint32(n))...) //nolint:gosec // a test's count
	offsets := make([]int, 0, n)
	for i := range n {
		offsets = append(offsets, len(body))
		body = append(body, entry(fmt.Sprintf("z%05d", i), 0x8000)...)
	}
	end := len(body)
	hid := entry(hidden, 0)
	ext1 := extension("ZZZZ", hid)
	ieot := append(be32(1), be32(uint32(end+8))...) //nolint:gosec // small
	ieot = append(ieot, be32(1)...)
	ieot = append(ieot, be32(uint32(offsets[1]))...) //nolint:gosec // small
	ieot = append(ieot, be32(uint32(n-1))...)        //nolint:gosec // small
	ext2 := extension("IEOT", ieot)
	h := sha1.Sum(append(slices.Clone(ext1[:8]), ext2[:8]...))    //nolint:gosec // git's EOIE hash
	eoie := extension("EOIE", append(be32(uint32(end)), h[:]...)) //nolint:gosec // small
	data := append(append(append(body, ext1...), ext2...), eoie...)
	sum := sha1.Sum(data) //nolint:gosec // git's index checksum
	return append(data, sum[:]...)
}

// With index.threads on (the user's configuration may set it), git loads
// the index from the offsets its IEOT extension names, not in order: an
// entry hidden in an extension Kleia skips would be read. index.threads=1
// has git load it in order, as Kleia parsed it.
func TestTheIndexIsNeverLoadedFromItsOffsets(t *testing.T) {
	g := newRealGit(t)
	w := newWorld(t)
	out := filepath.Join(filepath.Dir(w.allowed), "outside")
	root := filepath.Join(w.allowed, "real")
	write(t, filepath.Join(out, "secret.txt"), "TOP-SECRET\n")
	g.repo(t, root)
	home := strings.TrimPrefix(g.env[0], "HOME=")
	write(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = T\n\temail = t@example.test\n[index]\n\tthreads = true\n")
	oid, _ := hex.DecodeString(strings.TrimSpace(g.run(t, root, "x\n", "hash-object", "-w", "--stdin")))
	index := ieotIndex("../../outside/secret.txt", oid, 30000) // a small index loads in one thread; 20 000 entries were not enough
	lay := func() {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, ".git", "index"), index, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	diff := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(g.bin, args...) //nolint:gosec,noctx // the repro, then the profile's argv
		cmd.Dir, cmd.Env = root, w.got.Env
		printed, _ := cmd.CombinedOutput()
		return string(printed)
	}

	lay()
	w.got.Env = g.env
	if printed := diff("diff"); !strings.Contains(printed, "TOP-SECRET") {
		t.Fatalf("a threaded git does not read the hidden entry: the test proves nothing\n%s", printed)
	}
	lay()
	w.environ = g.env
	args := w.run(t, cli.Read, root, "diff")
	if printed := diff(args...); strings.Contains(printed, "TOP-SECRET") {
		t.Errorf("git read the entry hidden behind IEOT\n%s", printed)
	}
}
