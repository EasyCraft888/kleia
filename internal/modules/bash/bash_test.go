package bash_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/modules/bash"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

type nopRunner struct{}

func (nopRunner) Run(context.Context, ports.ProcessRequest) (ports.ProcessResult, error) {
	return ports.ProcessResult{}, nil
}

type locator struct{}

func (locator) Locate(name string) (string, error) { return "/bin/" + name, nil }

// recorder is a sandbox that keeps the policy it is asked for.
type recorder struct{ policy ports.SandboxPolicy }

func (*recorder) Name() string    { return "recorder" }
func (*recorder) Available() bool { return true }
func (r *recorder) Wrap(req ports.ProcessRequest, p ports.SandboxPolicy) (ports.ProcessRequest, error) {
	r.policy = p
	return req, nil
}

// A script sees neither Kleia's folders nor the user's secrets (ADR 0078).
func TestSandboxHidesSecretZones(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	allowed, app := t.TempDir(), t.TempDir()
	sb := &recorder{}
	tool := bash.New(bash.Deps{
		Deps: cli.Deps{
			Runner: nopRunner{}, Locator: locator{}, Protected: []string{app},
			Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{allowed}} },
		},
		Sandbox: sb,
		Temp:    func() (string, error) { return t.TempDir(), nil },
	})
	args, _ := json.Marshal(map[string]string{"script": "true"})
	if _, err := tool.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{app, filepath.Join(real, ".ssh"), filepath.Join(real, ".git-credentials")} {
		if !slices.Contains(sb.policy.Hidden, want) {
			t.Errorf("%s not hidden: %v", want, sb.policy.Hidden)
		}
	}
}

// Without a home folder the secret zones are unknown: the script does not
// run.
func TestNoHomeNoScript(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	allowed := t.TempDir()
	tool := bash.New(bash.Deps{
		Deps: cli.Deps{
			Runner: nopRunner{}, Locator: locator{},
			Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{allowed}} },
		},
		Sandbox: &recorder{},
	})
	args, _ := json.Marshal(map[string]string{"script": "true"})
	if _, err := tool.Run(context.Background(), args); err == nil {
		t.Fatal("a script ran without a home folder")
	}
}
