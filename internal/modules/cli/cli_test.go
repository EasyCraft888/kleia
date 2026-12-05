package cli_test

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeRunner struct {
	got    ports.ProcessRequest
	result ports.ProcessResult
	err    error
}

func (runner *fakeRunner) Run(_ context.Context, request ports.ProcessRequest) (ports.ProcessResult, error) {
	runner.got = request
	return runner.result, runner.err
}

type fakeLocator struct{ err error }

func (locator fakeLocator) Locate(name string) (string, error) {
	if locator.err != nil {
		return "", locator.err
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
		Refine: func(call *cli.Call, _ json.RawMessage) error {
			if call.Has("--quiet") {
				call.Details = map[string]string{"quiet": "yes"}
			}
			return nil
		},
	}
}

func tool(t *testing.T, class cli.Effect, toolDeps cli.Deps) command.Handler {
	t.Helper()
	for _, handler := range cli.Handlers(profile(), toolDeps) {
		if handler.Spec().Name == cli.ToolName("tool", class) {
			return handler
		}
	}
	t.Fatalf("no tool of class %s", class)
	return nil
}

func deps(t *testing.T, runner *fakeRunner) cli.Deps {
	t.Helper()
	folder := t.TempDir()
	return cli.Deps{
		Runner: runner, Locator: fakeLocator{},
		Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{folder}} },
		Environ:  func() []string { return []string{"LANG=C", "SECRET=x", "broken"} },
	}
}

func args(argv ...string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"args": argv})
	return raw
}

func TestHandlersOnePerClassPresent(t *testing.T) {
	handlers := cli.Handlers(profile(), cli.Deps{})
	var names []string
	for _, handler := range handlers {
		names = append(names, handler.Spec().Name)
	}
	// --save raises a get to a write: the class has its tool.
	if strings.Join(names, ",") != "tool.read,tool.write,tool.destructive" {
		t.Fatalf("tools %v", names)
	}
	if !strings.Contains(handlers[1].Spec().Description, "any allowed call with --save") {
		t.Fatalf("description %s", handlers[1].Spec().Description)
	}
	handlers = []command.Handler{handlers[0], handlers[2]}
	if !handlers[1].Spec().OnceOnly || handlers[0].Spec().OnceOnly {
		t.Fatal("only the destructive tool is once-only")
	}
	if handlers[0].Effects().Impact != command.ReadOnly || handlers[1].Effects().Impact != command.SideEffect {
		t.Fatal("impacts")
	}
	if handlers[0].Effects().Source != ports.SourceCLI || handlers[0].Effects().Output != command.Untrusted {
		t.Fatal("the output is untrusted, from the cli source")
	}
}

func TestAFlagRaisesTheClass(t *testing.T) {
	runner := &fakeRunner{}
	_, err := tool(t, cli.Read, deps(t, runner)).Run(context.Background(), args("get", "--save", "out.txt"))
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.CLIWrongEffect || coded.Params["tool"] != "tool.write" {
		t.Fatalf("err %v", err)
	}
}

func TestRepeatAndDetails(t *testing.T) {
	runner := &fakeRunner{result: ports.ProcessResult{Stdout: []byte("ok")}}
	handler := tool(t, cli.Read, deps(t, runner))
	prepared, err := handler.(command.Preparer).Prepare(context.Background(), args("get", "--tag", "a", "--tag=b", "-q", "x y"))
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Details["command"] != `tool get --tag a --tag=b -q "x y"` || prepared.Details["quiet"] != "yes" || prepared.Details["effect"] != "read" {
		t.Fatalf("details %v", prepared.Details)
	}
	output, err := handler.Run(context.Background(), args("get", "--tag", "a"))
	if err != nil {
		t.Fatal(err)
	}
	if output.Text != "exit code: 0\nstdout:\nok\n" {
		t.Fatalf("text %q", output.Text)
	}
	if strings.Join(runner.got.Env, ",") != "" || runner.got.Path != "/usr/bin/tool" {
		t.Fatalf("request %+v", runner.got)
	}
}

func TestDashDashWhereAllowed(t *testing.T) {
	runner := &fakeRunner{}
	if _, err := tool(t, cli.Destructive, deps(t, runner)).Run(context.Background(), args("rm", "--", "-weird")); err != nil {
		t.Fatal(err)
	}
	if strings.Join(runner.got.Args, " ") != "rm -- -weird" {
		t.Fatalf("args %v", runner.got.Args)
	}
}

func TestSwitchWithValueRefused(t *testing.T) {
	_, err := tool(t, cli.Read, deps(t, &fakeRunner{})).Run(context.Background(), args("get", "--quiet=yes"))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.CLIFlagValue || !errors.Is(err, command.ErrInvalidArgs) {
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
	toolDeps := deps(t, &fakeRunner{})
	toolDeps.Settings = func() ports.Settings { return ports.Settings{} }
	_, err := tool(t, cli.Read, toolDeps).Run(context.Background(), args("get"))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.FilesNoFolder {
		t.Fatalf("err %v", err)
	}
}

func TestStartFailureAndMissing(t *testing.T) {
	runner := &fakeRunner{err: ports.ErrProcessStart}
	_, err := tool(t, cli.Read, deps(t, runner)).Run(context.Background(), args("get"))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.CLIProcessFailed {
		t.Fatalf("err %v", err)
	}
	toolDeps := deps(t, runner)
	toolDeps.Locator = fakeLocator{err: errors.New("disk")}
	_, err = tool(t, cli.Read, toolDeps).Run(context.Background(), args("get"))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.CLIProcessFailed {
		t.Fatalf("err %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runner.err = context.Canceled
	if _, err := tool(t, cli.Read, deps(t, runner)).Run(ctx, args("get")); !errors.Is(err, context.Canceled) {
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

func TestManifestAndDefaults(t *testing.T) {
	manifest := cli.Manifest(profile())
	if manifest.ID != "tool" || !manifest.Privileged || manifest.EnabledByDefault || len(manifest.Programs) != 1 || string(manifest.DefaultConfig) != "{}" {
		t.Fatalf("%+v", manifest)
	}
	levels := map[string]ports.PermissionLevel{}
	for _, rule := range cli.Defaults(profile()) {
		levels[rule.Pattern] = rule.Level
	}
	if levels["tool.read"] != ports.LevelAuto || levels["tool.write"] != ports.LevelConfirm || levels["tool.destructive"] != ports.LevelConfirm {
		t.Fatalf("%v", levels)
	}
	if cli.Effect(0).String() != "invalid" {
		t.Fatal("zero effect")
	}
}
