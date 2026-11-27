package files

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// fakeRG is the locator and the runner of rg in the tests: it records the
// requests and answers what the test scripted.
type fakeRG struct {
	locateErr error
	run       func(ctx context.Context, req ports.ProcessRequest) (ports.ProcessResult, error)
	requests  []ports.ProcessRequest
}

func (f *fakeRG) Locate(name string) (string, error) {
	if f.locateErr != nil {
		return "", f.locateErr
	}
	return "/opt/bin/" + name, nil
}

func (f *fakeRG) Run(ctx context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	f.requests = append(f.requests, req)
	return f.run(ctx, req)
}

// answers makes a runner that prints out and exits with code.
func answers(out string, code int) func(context.Context, ports.ProcessRequest) (ports.ProcessResult, error) {
	return func(context.Context, ports.ProcessRequest) (ports.ProcessResult, error) {
		return ports.ProcessResult{Stdout: []byte(out), ExitCode: code}, nil
	}
}

// rgFixture is a fixture with a protected zone inside the allowed folder, a
// folder outside it, and rg installed as fake.
type rgFixture struct {
	*fixture
	zone, outside string
	rg            *fakeRG
}

func newRGFixture(t *testing.T) *rgFixture {
	t.Helper()
	f := &rgFixture{fixture: newFixture(t), rg: &fakeRG{}}
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.outside = outside
	f.zone = filepath.Join(f.root, ".kleia")
	f.deps.Protected = []string{f.zone}
	f.deps.Locator, f.deps.Runner = f.rg, f.rg
	return f
}

// recorded is a recorded rg --json output of testdata, its folders
// replaced by the fixture's.
func (f *rgFixture) recorded(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer("{root}", jsonText(t, f.root), "{outside}", jsonText(t, f.outside)).Replace(string(data))
}

func jsonText(t *testing.T, s string) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(data[1 : len(data)-1])
}

// match is one `rg --json` match line.
func match(t *testing.T, path string, line int, text string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"type": "match", "data": map[string]any{
		"path": map[string]string{"text": path}, "lines": map[string]string{"text": text + "\n"},
		"line_number": line, "submatches": []map[string]int{{"start": 0, "end": 1}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

func TestRipgrepKeepsOnlyTheMatchesThatPassTheGuard(t *testing.T) {
	f := newRGFixture(t)
	f.write(t, "notes/meeting.txt", "Agenda\nBudget review on Monday\n")
	f.write(t, ".kleia/config.yaml", "# budget limit\n")
	if err := os.WriteFile(filepath.Join(f.outside, "budget.txt"), []byte("budget\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.rg.run = answers(f.recorded(t, "rg-content.jsonl"), 0)
	res, out := f.search(t, `{"content":"budget"}`)
	if res.Status != command.StatusSuccess || res.Untrusted {
		t.Fatalf("%+v", res)
	}
	want := []Match{{Path: filepath.Join(f.root, "notes", "meeting.txt"), Name: "meeting.txt", Line: 2, Snippet: "Budget review on Monday"}}
	if len(out) != 1 || out[0].Path != want[0].Path || out[0].Name != want[0].Name ||
		out[0].Line != 2 || out[0].Snippet != want[0].Snippet || out[0].Size == 0 || out[0].Modified.IsZero() {
		t.Fatalf("%+v", out)
	}
	if !strings.HasPrefix(res.Output.Text, "1 results:\n"+want[0].Path+":2: Budget review on Monday") {
		t.Errorf("%q", res.Output.Text)
	}
}

func TestRipgrepArgsAreBuiltByKleia(t *testing.T) {
	f := newRGFixture(t)
	t.Setenv("RIPGREP_CONFIG_PATH", "/tmp/evil")
	f.rg.run = answers("", 1)
	res, out := f.search(t, `{"content":"--pre=sh","name":"*.TXT"}`)
	if res.Status != command.StatusSuccess || len(out) != 0 || res.Output.Text != "No file matches." {
		t.Fatalf("%+v", res)
	}
	if len(f.rg.requests) != 1 {
		t.Fatalf("%d runs", len(f.rg.requests))
	}
	req := f.rg.requests[0]
	want := []string{
		"--no-config", "--json", "--fixed-strings", "--ignore-case", "--max-count", "5", "--max-filesize", "4M",
		"--hidden", "--no-ignore", "--no-follow", "--no-messages", "--color", "never",
		"--glob=*.[tT][xX][tT]", "--glob=!/.kleia", "--glob=!/.kleia/**",
		"--regexp=--pre=sh", "--", f.root,
	}
	if !slices.Equal(req.Args, want) {
		t.Errorf("args\n%q\nwant\n%q", req.Args, want)
	}
	if req.Path != "/opt/bin/rg" || req.Dir != f.root || req.MaxOutput != DefaultLimit*MatchesPerFile*ripgrepRecordBytes || !req.StopAtCap {
		t.Errorf("%+v", req)
	}
	for _, e := range req.Env {
		if strings.HasPrefix(e, "RIPGREP_CONFIG_PATH=") {
			t.Errorf("env %q", e)
		}
	}
}

func TestRipgrepListsTheFilesForANameSearch(t *testing.T) {
	f := newRGFixture(t)
	meeting := f.write(t, "notes/Meeting-notes.txt", "x")
	report := f.write(t, "report.md", "x")
	zone := f.write(t, ".kleia/meeting.log", "x")
	f.rg.run = answers(strings.Join([]string{meeting, report, zone, filepath.Join(f.outside, "meeting.txt"), "relative/meeting.txt"}, "\x00")+"\x00", 0)
	res, out := f.search(t, `{"name":"meeting"}`)
	if res.Status != command.StatusSuccess || len(out) != 1 || out[0].Path != meeting || out[0].Line != 0 {
		t.Fatalf("%+v %+v", res, out)
	}
	want := []string{
		"--no-config", "--files", "-0", "--hidden", "--no-ignore", "--no-follow", "--no-messages", "--color", "never",
		"--glob=*[mM][eE][eE][tT][iI][nN][gG]*", "--glob=!/.kleia", "--glob=!/.kleia/**", "--", f.root,
	}
	if args := f.rg.requests[0].Args; !slices.Equal(args, want) {
		t.Errorf("args %q", args)
	}
}

func TestRipgrepListsANameHoldingANewlineWhole(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no newline in a Windows file name")
	}
	f := newRGFixture(t)
	odd := f.write(t, "meeting\nnotes.txt", "x")
	f.rg.run = answers(odd+"\x00", 0)
	if _, out := f.search(t, `{"name":"meeting"}`); len(out) != 1 || out[0].Path != odd {
		t.Fatalf("%+v", out)
	}
}

// cutAnswer makes a runner that prints out followed by half of a record,
// cut at the cap; stopped says whether rg was killed there.
func cutAnswer(t *testing.T, out string, stopped bool) func(context.Context, ports.ProcessRequest) (ports.ProcessResult, error) {
	t.Helper()
	return func(context.Context, ports.ProcessRequest) (ports.ProcessResult, error) {
		res := ports.ProcessResult{Stdout: []byte(out + `{"type":"match","data":{"pa`), Truncated: true, Stopped: stopped}
		if stopped {
			res.ExitCode = -1
		}
		return res, nil
	}
}

func TestRipgrepCutAtTheLimitIsTheLimitReached(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		f := newRGFixture(t)
		// rg says line 1, the file holds "budget" at line 2: the line tells
		// which backend answered.
		a := f.write(t, "a.txt", "intro\nbudget\n")
		f.write(t, "b.txt", "budget\n")
		f.rg.run = cutAnswer(t, match(t, a, 1, "budget"), stopped)
		res, out := f.search(t, `{"content":"budget","limit":1}`)
		if len(out) != 1 || out[0].Path != a || out[0].Line != 1 || !strings.HasPrefix(res.Output.Text, "First 1 results (limit reached") {
			t.Fatalf("stopped %v: %+v %q", stopped, out, res.Output.Text)
		}
	}
}

func TestRipgrepCutShortOfTheLimitWalks(t *testing.T) {
	for _, c := range []struct {
		name    string
		kept    int
		stopped bool
	}{
		{name: "stopped, nothing kept", kept: 0, stopped: true},
		{name: "stopped, fewer than the limit", kept: 1, stopped: true},
		{name: "truncated, fewer than the limit", kept: 1, stopped: false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newRGFixture(t)
			a := f.write(t, "a.txt", "intro\nbudget\n")
			b := f.write(t, "b.txt", "intro\nbudget\n")
			out := ""
			if c.kept > 0 {
				out = match(t, a, 1, "budget")
			}
			f.rg.run = cutAnswer(t, out, c.stopped)
			res, got := f.search(t, `{"content":"budget","limit":5}`)
			if len(got) != 2 || got[0].Path != a || got[0].Line != 2 || got[1].Path != b || res.Output.Text[:11] != "2 results:\n" {
				t.Fatalf("%+v %q", got, res.Output.Text)
			}
		})
	}
}

func TestRipgrepCutAcrossRoots(t *testing.T) {
	f := newRGFixture(t)
	other := t.TempDir()
	other, err := filepath.EvalSymlinks(other)
	if err != nil {
		t.Fatal(err)
	}
	f.settings.AllowedFolders = []string{f.root, other}
	a := f.write(t, "a.txt", "intro\nbudget\n")
	b := filepath.Join(other, "b.txt")
	if err := os.WriteFile(b, []byte("intro\nbudget\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The first root stops at the limit: the search ends there.
	f.rg.run = cutAnswer(t, match(t, a, 1, "budget"), true)
	res, out := f.search(t, `{"content":"budget","limit":1}`)
	if len(out) != 1 || out[0].Line != 1 || len(f.rg.requests) != 1 || !strings.HasPrefix(res.Output.Text, "First 1 results (limit reached") {
		t.Fatalf("at the limit: %+v %q, %d runs", out, res.Output.Text, len(f.rg.requests))
	}
	// The first root stops short of it: the walker searches every root.
	f.rg.requests = nil
	res, out = f.search(t, `{"content":"budget","limit":5}`)
	if len(out) != 2 || out[0].Line != 2 || out[1].Path != b || len(f.rg.requests) != 1 || !strings.HasPrefix(res.Output.Text, "2 results:") {
		t.Fatalf("short of the limit: %+v %q, %d runs", out, res.Output.Text, len(f.rg.requests))
	}
}

func TestRipgrepStopsAtTheLimitAndAtFiveMatchesAFile(t *testing.T) {
	f := newRGFixture(t)
	a := f.write(t, "a.txt", strings.Repeat("budget\n", 7))
	b := f.write(t, "b.txt", "budget\n")
	var out strings.Builder
	for i := 1; i <= 7; i++ {
		out.WriteString(match(t, a, i, "budget"))
	}
	out.WriteString(match(t, b, 1, "budget"))
	f.rg.run = answers(out.String(), 0)
	res, got := f.search(t, `{"content":"budget"}`)
	if len(got) != 6 || got[4].Line != 5 || got[5].Path != b || !strings.HasPrefix(res.Output.Text, "6 results:") {
		t.Fatalf("%+v", got)
	}
	res, got = f.search(t, `{"content":"budget","limit":3}`)
	if len(got) != 3 || !strings.HasPrefix(res.Output.Text, "First 3 results (limit reached") {
		t.Fatalf("%+v %q", got, res.Output.Text)
	}
}

func TestRipgrepCapFollowsTheLimit(t *testing.T) {
	for args, want := range map[query]int{
		{Content: "x", Limit: 10}:  10 * MatchesPerFile * ripgrepRecordBytes,
		{Content: "x", Limit: 200}: 200 * MatchesPerFile * ripgrepRecordBytes,
		{Content: "x", Limit: 300}: ripgrepMaxOutput,
		{Name: "a", Limit: 10}:     10 * ripgrepRecordBytes,
		{Name: "[ab]", Limit: 10}:  ripgrepMaxOutput,
	} {
		if got := ripgrepCap(args); got != want {
			t.Errorf("%+v: %d, want %d", args, got, want)
		}
	}
}

func TestRipgrepKeepsTheDownloadedMark(t *testing.T) {
	f := newRGFixture(t)
	path := f.write(t, "Downloads/invoice.txt", "Budget transfer\n")
	f.deps.Downloaded = DownloadDetector(filepath.Join(f.root, "Downloads"))
	f.rg.run = answers(match(t, path, 1, "Budget transfer"), 0)
	res, out := f.search(t, `{"content":"budget"}`)
	if len(out) != 1 || !res.Untrusted {
		t.Fatalf("%+v %+v", res, out)
	}
}

func TestRipgrepDropsWhatTheWalkerWouldNotKeep(t *testing.T) {
	f := newRGFixture(t)
	latin := f.write(t, "latin1.txt", "budget caf\xe9\n")
	big := f.write(t, "big.txt", "budget\n"+strings.Repeat("x", MaxScanBytes))
	text := f.write(t, "a.txt", "budget\n")
	f.rg.run = answers(match(t, latin, 1, "budget")+match(t, big, 1, "budget")+match(t, text, 1, "budget"), 0)
	if _, out := f.search(t, `{"content":"budget"}`); len(out) != 1 || out[0].Path != text {
		t.Fatalf("%+v", out)
	}
}

func TestRipgrepReportsAFileOnceAcrossRoots(t *testing.T) {
	f := newRGFixture(t)
	path := f.write(t, "sub/a.txt", "budget\n")
	f.settings.AllowedFolders = []string{f.root, filepath.Join(f.root, "sub")}
	f.rg.run = answers(match(t, path, 1, "budget"), 0)
	if _, out := f.search(t, `{"content":"budget"}`); len(out) != 1 || len(f.rg.requests) != 2 {
		t.Fatalf("%+v, %d runs", out, len(f.rg.requests))
	}
}

func TestRipgrepAnswerOrWalkerByOutcome(t *testing.T) {
	// The file holds "budget" at line 2; rg's scripted answer says line 1:
	// the line tells which backend answered.
	cases := []struct {
		name      string
		locateErr error
		out       string
		code      int
		runErr    error
		wantLine  int // 0: no match
	}{
		{name: "exit 0", code: 0, out: "rg", wantLine: 1},
		{name: "exit 1, nothing found", code: 1, wantLine: 0},
		{name: "exit 2 with records", code: 2, out: "rg", wantLine: 1},
		{name: "exit 2 without records", code: 2, out: "rg: error\n", wantLine: 2},
		{name: "exit 3", code: 3, out: "rg", wantLine: 2},
		{name: "rg missing", locateErr: fmt.Errorf("x: %w", ports.ErrBinaryMissing), wantLine: 2},
		{name: "rg cannot start", runErr: fmt.Errorf("x: %w", ports.ErrProcessStart), wantLine: 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newRGFixture(t)
			path := f.write(t, "a.txt", "intro\nbudget\n")
			out := c.out
			if out == "rg" {
				out = match(t, path, 1, "budget")
			}
			f.rg.locateErr = c.locateErr
			f.rg.run = func(context.Context, ports.ProcessRequest) (ports.ProcessResult, error) {
				return ports.ProcessResult{Stdout: []byte(out), ExitCode: c.code}, c.runErr
			}
			res, got := f.search(t, `{"content":"budget"}`)
			if res.Status != command.StatusSuccess {
				t.Fatalf("%+v", res)
			}
			line := 0
			if len(got) == 1 {
				line = got[0].Line
			}
			if len(got) > 1 || line != c.wantLine {
				t.Errorf("%+v, want line %d", got, c.wantLine)
			}
		})
	}
}

func TestRipgrepFailuresStopTheSearch(t *testing.T) {
	f := newRGFixture(t)
	f.write(t, "a.txt", "budget\n")
	f.rg.run = func(ctx context.Context, _ ports.ProcessRequest) (ports.ProcessResult, error) {
		<-ctx.Done()
		return ports.ProcessResult{}, fmt.Errorf("killed: %w", ctx.Err())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	s := &Search{deps: f.deps}
	if _, err := s.Run(ctx, json.RawMessage(`{"content":"budget"}`)); err == nil || !strings.Contains(err.Error(), "search stopped") {
		t.Errorf("timeout: %v", err)
	}
	other := errors.New("broken pipe")
	f.rg.run = func(context.Context, ports.ProcessRequest) (ports.ProcessResult, error) {
		return ports.ProcessResult{}, other
	}
	if _, err := s.Run(context.Background(), json.RawMessage(`{"content":"budget"}`)); !errors.Is(err, other) {
		t.Errorf("run error: %v", err)
	}
	f.rg.locateErr = other
	if _, err := s.Run(context.Background(), json.RawMessage(`{"content":"budget"}`)); !errors.Is(err, other) {
		t.Errorf("locate error: %v", err)
	}
}

func TestRipgrepWithoutLocatorWalks(t *testing.T) {
	f := newRGFixture(t)
	f.deps.Locator = nil
	f.write(t, "a.txt", "budget\n")
	if _, out := f.search(t, `{"content":"budget"}`); len(out) != 1 || len(f.rg.requests) != 0 {
		t.Fatalf("%+v", out)
	}
}

func TestNameGlob(t *testing.T) {
	for name, want := range map[string]string{
		"Ab":      "*[aA][bB]*",
		"*.pdf":   "*.[pP][dD][fF]",
		"a?1":     "[aA]?1",
		"x{y}]":   "*[xX][{][yY][}][]]*",
		"k":       "*[k\u212aK]*",
		"[ab]*":   "",
		"!draft":  "",
		`back\sl`: "",
	} {
		got, ok := nameGlob(name)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v, want %q", name, got, ok, want)
		}
	}
}

func TestZoneGlobsEscapeThePath(t *testing.T) {
	root := filepath.FromSlash("/home/u")
	s := &Search{deps: Deps{Protected: []string{
		filepath.FromSlash("/home/u/a[1]/*kleia"), filepath.FromSlash("/elsewhere"), root,
	}}}
	got, ok := s.zoneGlobs(root)
	want := []string{"--glob=!/a[[]1[]]/[*]kleia", "--glob=!/a[[]1[]]/[*]kleia/**"}
	if !ok || !slices.Equal(got, want) {
		t.Errorf("%q %v", got, ok)
	}
}
