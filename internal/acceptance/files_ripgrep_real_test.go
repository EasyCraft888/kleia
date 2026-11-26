package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// recordingRunner is execrun's runner, as cmd/assistant wires it, keeping
// what the last run of rg printed and whether it was stopped at the cap.
type recordingRunner struct {
	ports.ProcessRunner
	last ports.ProcessResult
}

func (r *recordingRunner) Run(ctx context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	res, err := r.ProcessRunner.Run(ctx, req)
	r.last = res
	return res, err //nolint:wrapcheck // a test double passing the runner's answer through
}

// realRipgrep is a folder searched by files.search through the real rg
// (E13-9), and through the walker alone, for comparison.
type realRipgrep struct {
	root, outside string
	deps          files.Deps
	runner        *recordingRunner
}

func newRealRipgrep(t *testing.T) *realRipgrep {
	t.Helper()
	bin, err := exec.LookPath("rg")
	if err != nil {
		// CI installs rg on Linux and macOS: there it must run, not skip.
		if os.Getenv("KLEIA_REQUIRE_RIPGREP") != "" {
			t.Fatal("ripgrep is not installed, and KLEIA_REQUIRE_RIPGREP is set")
		}
		t.Skip("ripgrep is not installed")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &realRipgrep{root: root, outside: outside, runner: &recordingRunner{ProcessRunner: execrun.New()}}
	r.deps = files.Deps{
		Settings:  func() ports.Settings { return ports.Settings{AllowedFolders: []string{root}} },
		Protected: []string{filepath.Join(root, ".kleia")},
		Locator:   execrun.NewLocator(func() []string { return []string{filepath.Dir(bin)} }),
		Runner:    r.runner,
	}
	return r
}

func (r *realRipgrep) write(t *testing.T, rel, content string) string {
	t.Helper()
	path := filepath.Join(r.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// search runs files.search with deps and returns the paths found, sorted,
// and the text the model reads.
func search(t *testing.T, deps files.Deps, args string) ([]string, string) {
	t.Helper()
	for _, h := range files.Handlers(deps) {
		if h.Spec().Name != files.SearchName {
			continue
		}
		out, err := h.Run(context.Background(), json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		var matches []files.Match
		if err := json.Unmarshal(out.Data, &matches); err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, m := range matches {
			paths = append(paths, m.Path)
		}
		slices.Sort(paths)
		return paths, out.Text
	}
	t.Fatal("no files.search")
	return nil, ""
}

// walked is what the walker alone finds.
func (r *realRipgrep) walked(t *testing.T, args string) ([]string, string) {
	t.Helper()
	deps := r.deps
	deps.Locator, deps.Runner = nil, nil
	return search(t, deps, args)
}

func TestRealRipgrepNeverReadsAZoneNorFollowsALink(t *testing.T) {
	r := newRealRipgrep(t)
	meeting := r.write(t, "notes/meeting.txt", "Budget review\n")
	hidden := r.write(t, ".hidden/budget.txt", "budget\n")
	r.write(t, ".gitignore", "notes/\n.hidden/\n")
	r.write(t, ".kleia/budget.txt", "budget\n")
	r.write(t, ".kleia/kleia-budget.txt", "budget\n")
	if err := os.WriteFile(filepath.Join(r.outside, "budget.txt"), []byte("budget\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(r.outside, filepath.Join(r.root, "elsewhere")); err != nil {
		t.Skip("no symbolic links here")
	}
	cases := map[string][]string{
		`{"content":"budget"}`:                 {hidden, meeting},
		`{"content":"budget","name":"budget"}`: {hidden},
		`{"name":"budget"}`:                    {hidden},
		// The zone's own name matches: it stays excluded all the same.
		`{"name":"kleia"}`:                    nil,
		`{"content":"budget","name":"kleia"}`: nil,
	}
	for args, want := range cases {
		paths, _ := search(t, r.deps, args)
		if raw := string(r.runner.last.Stdout); strings.Contains(raw, ".kleia") || strings.Contains(raw, "elsewhere") {
			t.Errorf("%s: rg reported %q", args, raw)
		}
		if !slices.Equal(paths, want) {
			t.Errorf("%s: %q, want %q", args, paths, want)
		}
	}
}

// A run stopped at the cap short of the limit leaves the search to the
// walker: what the cut dropped is found all the same.
func TestRealRipgrepStoppedShortOfTheLimitFindsWhatTheWalkerFinds(t *testing.T) {
	cases := map[string]func(r *realRipgrep, t *testing.T) string{
		// One line longer than the cap: rg's only record is cut.
		"a minified file": func(r *realRipgrep, t *testing.T) string {
			return r.write(t, "data.json", "budget "+strings.Repeat("x", 200<<10)+"\n")
		},
		// Records of files the walker rejects (Latin-1) fill the cap first.
		"rejected files first": func(r *realRipgrep, t *testing.T) string {
			line := strings.Repeat("budget caf\xe9 "+strings.Repeat("z", 300)+"\n", 6)
			for i := range 400 {
				r.write(t, fmt.Sprintf("old/l%03d-%s.txt", i, strings.Repeat("p", 150)), line)
			}
			return r.write(t, "old/zzz/a.txt", "budget\n")
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRealRipgrep(t)
			want := setup(r, t)
			args := `{"content":"budget","limit":5}`
			paths, text := search(t, r.deps, args)
			if !r.runner.last.Stopped {
				t.Fatalf("rg was not stopped at the cap: the case tests nothing")
			}
			walked, walkedText := r.walked(t, args)
			if !slices.Equal(paths, []string{want}) || !slices.Equal(paths, walked) || text != walkedText {
				t.Errorf("rg %q %q, walker %q %q", paths, text, walked, walkedText)
			}
		})
	}
}

func TestRealRipgrepListsANameHoldingANewlineWhole(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no newline in a Windows file name")
	}
	r := newRealRipgrep(t)
	odd := r.write(t, "meeting\nnotes.txt", "x")
	for _, args := range []string{`{"name":"meeting"}`, `{"name":"[m]eeting*"}`} {
		paths, _ := search(t, r.deps, args)
		if !slices.Equal(paths, []string{odd}) || r.runner.last.Stdout == nil {
			t.Errorf("%s: %q", args, paths)
		}
	}
}
