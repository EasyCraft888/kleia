package bash_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/bash"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeRunner struct {
	got    *ports.ProcessRequest
	result ports.ProcessResult
	err    error
	// tempExisted: the folder of TMPDIR existed while the script ran.
	tempExisted bool
}

func (runner *fakeRunner) Run(_ context.Context, request ports.ProcessRequest) (ports.ProcessResult, error) {
	runner.got = &request
	for _, variable := range request.Env {
		if folder, ok := strings.CutPrefix(variable, "TMPDIR="); ok {
			_, err := os.Stat(folder)
			runner.tempExisted = err == nil
		}
	}
	return runner.result, runner.err
}

type fakeLocator struct{ err error }

func (locator fakeLocator) Locate(name string) (string, error) {
	if locator.err != nil {
		return "", locator.err
	}
	return "/bin/" + name, nil
}

type fakeSandbox struct {
	absent   bool
	err      error
	policies []ports.SandboxPolicy
}

func (sandbox *fakeSandbox) Name() string { return "test-sandbox" }

func (sandbox *fakeSandbox) Available() bool { return !sandbox.absent }

func (sandbox *fakeSandbox) Wrap(request ports.ProcessRequest, policy ports.SandboxPolicy) (ports.ProcessRequest, error) {
	sandbox.policies = append(sandbox.policies, policy)
	if sandbox.err != nil {
		return ports.ProcessRequest{}, sandbox.err
	}
	request.Args = append([]string{"wrapped", request.Path}, request.Args...)
	request.Path = "/sandbox"
	return request, nil
}

// fixture is a tool on fakes, in one allowed folder.
type fixture struct {
	tool    *bash.Tool
	runner  *fakeRunner
	sandbox *fakeSandbox
	folder  string
	config  string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	current := &fixture{
		runner:  &fakeRunner{result: ports.ProcessResult{Stdout: []byte("hello\n"), Stderr: []byte("!")}},
		sandbox: &fakeSandbox{}, folder: t.TempDir(), config: `{"network": false, "unsandboxed": false}`,
	}
	current.tool = current.build(bash.Deps{})
	return current
}

// build makes the tool on the fixture's fakes; extra sets the fields a
// test changes.
func (current *fixture) build(extra bash.Deps) *bash.Tool {
	deps := extra
	deps.Runner, deps.Sandbox = current.runner, current.sandbox
	if deps.Locator == nil {
		deps.Locator = fakeLocator{}
	}
	deps.Settings = func() ports.Settings {
		return ports.Settings{
			AllowedFolders: []string{current.folder},
			Modules:        map[string]ports.ModuleConfig{bash.ID: {Enabled: true, Config: json.RawMessage(current.config)}},
		}
	}
	deps.Environ = func() []string {
		return []string{"HOME=/home/me", "PATH=/bin", "ANTHROPIC_API_KEY=secret", "TMPDIR=/tmp"}
	}
	return bash.New(deps)
}

func script(text string) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"script": text})
	return raw
}

func coded(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	var codedErr *errcode.Error
	if !errors.As(err, &codedErr) || codedErr.Code != code {
		t.Fatalf("error %v, want the code %s", err, code)
	}
}

func TestSpecEffectsManifestDefaults(t *testing.T) {
	tool := newFixture(t).tool
	spec := tool.Spec()
	if spec.Name != bash.RunName || spec.View != cli.View || !spec.OnceOnly || spec.Timeout != 5*time.Minute || spec.Activity == nil {
		t.Errorf("spec %+v", spec)
	}
	if effects := tool.Effects(); effects.Impact != command.SideEffect || effects.Output != command.Untrusted || effects.Source != ports.SourceCLI {
		t.Errorf("effects %+v", effects)
	}
	manifest := bash.Manifest()
	if manifest.ID != bash.ID || !manifest.Privileged || manifest.EnabledByDefault || !slices.Equal(manifest.Programs, []string{"bash"}) {
		t.Errorf("manifest %+v", manifest)
	}
	var config bash.Config
	if err := json.Unmarshal(manifest.DefaultConfig, &config); err != nil || config.Network || config.Unsandboxed {
		t.Errorf("default config %s (%v)", manifest.DefaultConfig, err)
	}
	if rules := bash.Defaults(); len(rules) != 1 || rules[0] != (ports.PermissionRule{Pattern: bash.RunName, Level: ports.LevelConfirm}) {
		t.Errorf("defaults %+v", rules)
	}
}

func TestPrepareShowsScriptFolderSandboxNetwork(t *testing.T) {
	current := newFixture(t)
	current.config = `{"network": true}`
	prepared, err := current.tool.Prepare(context.Background(), script("ls -la"))
	if err != nil {
		t.Fatal(err)
	}
	folder, _ := filepath.EvalSymlinks(current.folder)
	want := map[string]string{"command": "ls -la", "folder": folder, "sandbox": "test-sandbox", "network": "on"}
	if len(prepared.Details) != len(want) {
		t.Fatalf("details %v, want %v", prepared.Details, want)
	}
	for key, value := range want {
		if prepared.Details[key] != value {
			t.Errorf("details %v, want %v", prepared.Details, want)
		}
	}
}

// No sandbox and unsandboxed off: the call fails before any confirmation,
// and again at run time if the settings changed meanwhile.
func TestNoSandboxFailsInPrepareAndRun(t *testing.T) {
	current := newFixture(t)
	current.sandbox.absent = true
	_, err := current.tool.Prepare(context.Background(), script("ls"))
	coded(t, err, errcode.BashSandboxUnavailable)
	if errors.Is(err, command.ErrInvalidArgs) {
		t.Error("a missing sandbox is not a fault of the arguments")
	}
	_, err = current.tool.Run(context.Background(), script("ls"))
	coded(t, err, errcode.BashSandboxUnavailable)
	if current.runner.got != nil || len(current.sandbox.policies) != 0 {
		t.Error("something ran without a sandbox")
	}
}

func TestUnsandboxedRunsWithoutWrap(t *testing.T) {
	current := newFixture(t)
	current.sandbox.absent = true
	current.config = `{"unsandboxed": true}`
	prepared, err := current.tool.Prepare(context.Background(), script("ls"))
	if err != nil || prepared.Details["sandbox"] != "none" || prepared.Details["network"] != "off" {
		t.Fatalf("details %v, %v", prepared.Details, err)
	}
	if _, err := current.tool.Run(context.Background(), script("ls")); err != nil {
		t.Fatal(err)
	}
	if current.runner.got.Path != "/bin/bash" || len(current.sandbox.policies) != 0 {
		t.Errorf("ran %+v, sandbox asked %d times", current.runner.got, len(current.sandbox.policies))
	}
}

// A nil sandbox is a system without one.
func TestNilSandboxIsNone(t *testing.T) {
	current := newFixture(t)
	current.config = `{"unsandboxed": true}`
	tool := bash.New(bash.Deps{Deps: cli.Deps{
		Runner: current.runner, Locator: fakeLocator{},
		Settings: func() ports.Settings {
			return ports.Settings{AllowedFolders: []string{current.folder}, Modules: map[string]ports.ModuleConfig{
				bash.ID: {Config: json.RawMessage(current.config)},
			}}
		},
	}})
	prepared, err := tool.Prepare(context.Background(), script("ls"))
	if err != nil || prepared.Details["sandbox"] != "none" {
		t.Fatalf("details %v, %v", prepared.Details, err)
	}
}

func TestRunConfinesTheScript(t *testing.T) {
	current := newFixture(t)
	output, err := current.tool.Run(context.Background(), script("echo hello"))
	if err != nil {
		t.Fatal(err)
	}
	if len(current.sandbox.policies) != 1 {
		t.Fatalf("sandbox asked %d times", len(current.sandbox.policies))
	}
	policy := current.sandbox.policies[0]
	folder, _ := filepath.EvalSymlinks(current.folder)
	if !slices.Equal(policy.Writable, []string{folder}) || policy.Temp == "" || policy.Network {
		t.Errorf("policy %+v", policy)
	}
	request := current.runner.got
	if request.Path != "/sandbox" || !slices.Equal(request.Args, []string{"wrapped", "/bin/bash", "--noprofile", "--norc", "-c", "echo hello"}) {
		t.Errorf("request %+v", request)
	}
	if request.MaxOutput != 64<<10 {
		t.Errorf("each output capped at %d", request.MaxOutput)
	}
	if !slices.Equal(request.Env, []string{"HOME=/home/me", "PATH=/bin", "TMPDIR=" + policy.Temp}) {
		t.Errorf("environment %v", request.Env)
	}
	if !current.runner.tempExisted {
		t.Error("the private folder did not exist while the script ran")
	}
	if _, err := os.Stat(policy.Temp); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the private folder %s is still there (%v)", policy.Temp, err)
	}
	want := map[string]string{"script": "echo hello", "exit_code": "0", "output_bytes": "7"}
	if len(output.Journal) != len(want) || output.Journal["script"] != want["script"] ||
		output.Journal["exit_code"] != want["exit_code"] || output.Journal["output_bytes"] != want["output_bytes"] {
		t.Errorf("journal %v, want %v", output.Journal, want)
	}
	if output.Text == "" {
		t.Error("no output for the model")
	}
}

// The sandbox gets the folders as fsguard resolves them: "~" expanded and
// symbolic links resolved, the protected zones too. Written raw, a folder
// "~/Documents" would never match in the sandbox's profile.
func TestSandboxGetsResolvedFolders(t *testing.T) {
	home, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	documents := filepath.Join(home, "Documents")
	target := filepath.Join(home, "real")
	for _, folder := range []string{documents, target, filepath.Join(target, "data")} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(home, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	current := newFixture(t)
	current.folder = "~/Documents"
	tool := current.build(bash.Deps{Deps: cli.Deps{Protected: []string{"~/link/data"}}})
	if _, err := tool.Run(context.Background(), script("ls")); err != nil {
		t.Fatal(err)
	}
	policy := current.sandbox.policies[0]
	if !slices.Equal(policy.Writable, []string{documents}) || !slices.Equal(policy.Hidden, []string{filepath.Join(target, "data")}) {
		t.Errorf("policy %+v", policy)
	}
	if current.runner.got.Dir != documents {
		t.Errorf("ran in %s", current.runner.got.Dir)
	}

	current.folder = link
	if _, err := tool.Run(context.Background(), script("ls")); err != nil {
		t.Fatal(err)
	}
	if policy := current.sandbox.policies[1]; !slices.Equal(policy.Writable, []string{target}) {
		t.Errorf("a symlinked folder reaches the sandbox as %v, want %s", policy.Writable, target)
	}
}

func TestRunFailures(t *testing.T) {
	t.Run("no network", func(t *testing.T) {
		current := newFixture(t)
		current.config = `{"network": true}`
		current.sandbox.err = fmt.Errorf("sandbox: %w", ports.ErrSandboxNoNetwork)
		_, err := current.tool.Run(context.Background(), script("curl example.com"))
		coded(t, err, errcode.BashNetworkUnavailable)
		if current.runner.got != nil {
			t.Error("ran without the network it was allowed")
		}
	})
	t.Run("wrap", func(t *testing.T) {
		current := newFixture(t)
		current.sandbox.err = ports.ErrSandboxUnavailable
		_, err := current.tool.Run(context.Background(), script("ls"))
		coded(t, err, errcode.BashSandboxUnavailable)
		if current.runner.got != nil {
			t.Error("ran without its sandbox")
		}
	})
	t.Run("missing bash", func(t *testing.T) {
		current := newFixture(t)
		tool := current.build(bash.Deps{Deps: cli.Deps{Locator: fakeLocator{err: ports.ErrBinaryMissing}}})
		_, err := tool.Run(context.Background(), script("ls"))
		coded(t, err, errcode.CLIBinaryMissing)
	})
	t.Run("temporary folder", func(t *testing.T) {
		current := newFixture(t)
		tool := current.build(bash.Deps{Temp: func() (string, error) { return "", errors.New("disk full") }})
		if _, err := tool.Run(context.Background(), script("ls")); err == nil || current.runner.got != nil {
			t.Errorf("ran without a private folder: %v", err)
		}
	})
	t.Run("start", func(t *testing.T) {
		current := newFixture(t)
		current.runner.err = ports.ErrProcessStart
		_, err := current.tool.Run(context.Background(), script("ls"))
		coded(t, err, errcode.CLIProcessFailed)
	})
	t.Run("cancelled", func(t *testing.T) {
		current := newFixture(t)
		current.runner.err = context.Canceled
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := current.tool.Run(ctx, script("ls")); !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
	})
}

func TestArgumentsAreChecked(t *testing.T) {
	current := newFixture(t)
	if _, err := current.tool.Prepare(context.Background(), json.RawMessage(`[`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("bad JSON: %v", err)
	}
	outside, _ := json.Marshal(map[string]string{"script": "ls", "cwd": t.TempDir()})
	_, err := current.tool.Prepare(context.Background(), outside)
	coded(t, err, errcode.FilesOutsideFolders)
	noFolder := bash.New(bash.Deps{Deps: cli.Deps{Runner: current.runner, Locator: fakeLocator{}}, Sandbox: current.sandbox})
	_, err = noFolder.Run(context.Background(), script("ls"))
	coded(t, err, errcode.FilesNoFolder)
}
