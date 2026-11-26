package cli_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeRunner struct {
	got ports.ProcessRequest
	res ports.ProcessResult
	err error
}

func (f *fakeRunner) Run(_ context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	f.got = req
	return f.res, f.err
}

type fakeLocator struct{ err error }

func (f fakeLocator) Locate(name string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return "/usr/bin/" + name, nil
}

func profile() cli.Profile {
	return cli.Profile{
		ID: "tool", Binary: "tool", Description: "A tool.",
		Commands: []cli.Command{
			{Path: []string{"get"}, Effect: cli.Read, Args: -1, Flags: []cli.Flag{
				{Names: []string{"--tag"}, Value: true, Repeat: true},
				{Names: []string{"--save"}, Value: true, Kind: cli.PathOut, Effect: cli.Write},
				{Names: []string{"--quiet", "-q"}},
			}},
			{Path: []string{"rm"}, Effect: cli.Destructive, Args: 1, DashDash: true},
		},
		Refine: func(call *cli.Call, _ json.RawMessage, _ *fsguard.Guard) error {
			if call.Has("--quiet") {
				call.Details = map[string]string{"quiet": "yes"}
			}
			return nil
		},
	}
}

func tool(t *testing.T, class cli.Effect, d cli.Deps) command.Handler {
	t.Helper()
	for _, h := range cli.Handlers(profile(), d) {
		if h.Spec().Name == cli.ToolName("tool", class) {
			return h
		}
	}
	t.Fatalf("no tool of class %s", class)
	return nil
}

func deps(t *testing.T, r *fakeRunner) cli.Deps {
	t.Helper()
	dir := t.TempDir()
	return cli.Deps{
		Runner: r, Locator: fakeLocator{},
		Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{dir}} },
		Environ:  func() []string { return []string{"LANG=C", "SECRET=x", "broken"} },
	}
}

func args(argv ...string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"args": argv})
	return raw
}

func TestHandlersOnePerClassPresent(t *testing.T) {
	hs := cli.Handlers(profile(), cli.Deps{})
	var names []string
	for _, h := range hs {
		names = append(names, h.Spec().Name)
	}
	// --save raises a get to a write: the class has its tool.
	if strings.Join(names, ",") != "tool.read,tool.write,tool.destructive" {
		t.Fatalf("tools %v", names)
	}
	if !strings.Contains(hs[1].Spec().Description, "any allowed call with --save") {
		t.Fatalf("description %s", hs[1].Spec().Description)
	}
	hs = []command.Handler{hs[0], hs[2]}
	if !hs[1].Spec().OnceOnly || hs[0].Spec().OnceOnly {
		t.Fatal("only the destructive tool is once-only")
	}
	if hs[0].Effects().Impact != command.ReadOnly || hs[1].Effects().Impact != command.SideEffect {
		t.Fatal("impacts")
	}
	if hs[0].Effects().Source != ports.SourceCLI || hs[0].Effects().Output != command.Untrusted {
		t.Fatal("the output is untrusted, from the cli source")
	}
}

func TestAFlagRaisesTheClass(t *testing.T) {
	r := &fakeRunner{}
	_, err := tool(t, cli.Read, deps(t, r)).Run(context.Background(), args("get", "--save", "out.txt"))
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.CLIWrongEffect || coded.Params["tool"] != "tool.write" {
		t.Fatalf("err %v", err)
	}
}

func TestRepeatAndDetails(t *testing.T) {
	r := &fakeRunner{res: ports.ProcessResult{Stdout: []byte("ok")}}
	h := tool(t, cli.Read, deps(t, r))
	prep, err := h.(command.Preparer).Prepare(context.Background(), args("get", "--tag", "a", "--tag=b", "-q", "x y"))
	if err != nil {
		t.Fatal(err)
	}
	if prep.Details["command"] != `tool get --tag a --tag=b -q "x y"` || prep.Details["quiet"] != "yes" || prep.Details["effect"] != "read" {
		t.Fatalf("details %v", prep.Details)
	}
	out, err := h.Run(context.Background(), args("get", "--tag", "a"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "exit code: 0\nstdout:\nok\n" {
		t.Fatalf("text %q", out.Text)
	}
	if strings.Join(r.got.Env, ",") != "" || r.got.Path != "/usr/bin/tool" {
		t.Fatalf("request %+v", r.got)
	}
}

func TestDashDashWhereAllowed(t *testing.T) {
	r := &fakeRunner{}
	if _, err := tool(t, cli.Destructive, deps(t, r)).Run(context.Background(), args("rm", "--", "-weird")); err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.got.Args, " ") != "rm -- -weird" {
		t.Fatalf("args %v", r.got.Args)
	}
}

func TestSwitchWithValueRefused(t *testing.T) {
	_, err := tool(t, cli.Read, deps(t, &fakeRunner{})).Run(context.Background(), args("get", "--quiet=yes"))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.CLIFlagValue || !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatalf("err %v", err)
	}
}

func TestNULRefused(t *testing.T) {
	_, err := tool(t, cli.Read, deps(t, &fakeRunner{})).Run(context.Background(), args("get", "a\x00b"))
	if !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatalf("err %v", err)
	}
}

func TestNoFolderAllowed(t *testing.T) {
	d := deps(t, &fakeRunner{})
	d.Settings = func() ports.Settings { return ports.Settings{} }
	_, err := tool(t, cli.Read, d).Run(context.Background(), args("get"))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.FilesNoFolder {
		t.Fatalf("err %v", err)
	}
}

func TestStartFailureAndMissing(t *testing.T) {
	r := &fakeRunner{err: ports.ErrProcessStart}
	_, err := tool(t, cli.Read, deps(t, r)).Run(context.Background(), args("get"))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.CLIProcessFailed {
		t.Fatalf("err %v", err)
	}
	d := deps(t, r)
	d.Locator = fakeLocator{err: errors.New("disk")}
	_, err = tool(t, cli.Read, d).Run(context.Background(), args("get"))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.CLIProcessFailed {
		t.Fatalf("err %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.err = context.Canceled
	if _, err := tool(t, cli.Read, deps(t, r)).Run(ctx, args("get")); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
}

func TestBadJSON(t *testing.T) {
	if _, err := tool(t, cli.Read, deps(t, &fakeRunner{})).Run(context.Background(), json.RawMessage(`{`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatalf("err %v", err)
	}
}

func TestFormat(t *testing.T) {
	got := cli.Format(ports.ProcessResult{ExitCode: 1, Stderr: []byte("bad\xff"), Truncated: true})
	want := "exit code: 1\nstderr:\nbad�\n[The output was longer and was cut.]\n"
	if got != want {
		t.Fatalf("%q", got)
	}
	if cli.Format(ports.ProcessResult{}) != "exit code: 0\n(no output)\n" {
		t.Fatal("empty output")
	}
}

func TestDisplayQuotes(t *testing.T) {
	got := cli.Display("gh", []string{"issue", "create", "--title", "Fix; rm", "", "é", "a=b"})
	if got != `gh issue create --title "Fix; rm" "" "é" a=b` {
		t.Fatalf("%s", got)
	}
	// A Windows path reads as it is; elsewhere a backslash is no separator.
	want := `pandoc "C:\\a\\b.md"`
	if runtime.GOOS == "windows" {
		want = `pandoc C:\a\b.md`
	}
	if got := cli.Display("pandoc", []string{`C:\a\b.md`}); got != want {
		t.Fatalf("%s, want %s", got, want)
	}
}

func TestEnvironment(t *testing.T) {
	got := cli.Environment([]string{"LANG"}, func() []string { return []string{"LANG=C", "LANGUAGE=x", "noequal"} })
	if strings.Join(got, ",") != "LANG=C" {
		t.Fatalf("%v", got)
	}
	if got := cli.Environment(nil, nil); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

// A relative XDG_* variable is invalid (XDG spec) and would follow the
// working folder the model chose: it never reaches the program.
func TestARelativeXDGVariableIsDropped(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "config")
	env := []string{"XDG_CONFIG_HOME=evil", "XDG_CACHE_HOME=" + abs, "XDG_DATA_HOME=", "HOME=" + abs}
	got := cli.Environment([]string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "HOME"}, func() []string { return env })
	if want := []string{"XDG_CACHE_HOME=" + abs, "HOME=" + abs}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestManifestAndDefaults(t *testing.T) {
	m := cli.Manifest(profile())
	if m.ID != "tool" || !m.Privileged || m.EnabledByDefault || len(m.Programs) != 1 || string(m.DefaultConfig) != "{}" {
		t.Fatalf("%+v", m)
	}
	levels := map[string]ports.PermissionLevel{}
	for _, r := range cli.Defaults(profile()) {
		levels[r.Pattern] = r.Level
	}
	if levels["tool.read"] != ports.LevelAuto || levels["tool.write"] != ports.LevelConfirm || levels["tool.destructive"] != ports.LevelConfirm {
		t.Fatalf("%v", levels)
	}
	if cli.Effect(0).String() != "invalid" {
		t.Fatal("zero effect")
	}
}

// A PathOut into a git folder would let a later git run a command: refused
// (ADR 0078) before the program starts.
func TestPathOutIntoGitFolderRefused(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", "") // empty: ignored, like a relative one
	r := &fakeRunner{}
	d := deps(t, r)
	dir := d.Settings().AllowedFolders[0]
	if err := os.MkdirAll(filepath.Join(dir, "repo", ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := tool(t, cli.Write, d).Run(context.Background(), args("get", "--save", "repo/.git/hooks/pre-commit"))
	if c, ok := errcode.As(err); !ok || c.Code != errcode.FilesProtectedZone || c.Params["path"] != "repo/.git/hooks/pre-commit" {
		t.Fatalf("err %v", err)
	}
	if r.got.Path != "" {
		t.Fatal("the program ran")
	}
}
