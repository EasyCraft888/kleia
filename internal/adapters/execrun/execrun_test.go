package execrun_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/modules/cli/clitest"
	"github.com/easycraft/kleia/internal/ports"
)

func installed(t *testing.T, name string) (string, string) {
	t.Helper()
	directory := t.TempDir()
	if err := clitest.Install(directory, name); err != nil {
		t.Fatal(err)
	}
	path, err := execrun.NewLocator(func() []string { return []string{"relative", directory} }).Locate(name)
	if err != nil {
		t.Fatal(err)
	}
	return directory, path
}

func TestRunPassesExactlyTheArgsAndTheEnv(t *testing.T) {
	_, path := installed(t, "demo")
	result, err := execrun.New().Run(context.Background(), ports.ProcessRequest{
		Path: path, Args: []string{"echo", "a; b | $(c)"}, Dir: t.TempDir(), Env: []string{"ONLY=1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got clitest.Call
	if err := json.Unmarshal(result.Stdout, &got); err != nil {
		t.Fatalf("%v: %s", err, result.Stdout)
	}
	if strings.Join(got.Args, "|") != "echo|a; b | $(c)" {
		t.Fatalf("args %q", got.Args)
	}
	for _, variable := range got.Env {
		if strings.HasPrefix(variable, "PATH=") || strings.HasPrefix(variable, "HOME=") {
			t.Fatalf("inherited %s", variable)
		}
	}
}

func TestNilEnvInheritsNothing(t *testing.T) {
	t.Setenv("KLEIA_EXECRUN_SECRET", "x")
	_, path := installed(t, "demo")
	result, err := execrun.New().Run(context.Background(), ports.ProcessRequest{Path: path, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(result.Stdout), "KLEIA_EXECRUN_SECRET") {
		t.Fatal("Kleia's environment leaked")
	}
}

func TestExitCodeAndCap(t *testing.T) {
	_, path := installed(t, "demo")
	runner := execrun.New()
	result, err := runner.Run(context.Background(), ports.ProcessRequest{Path: path, Args: []string{"fail"}, Dir: t.TempDir()})
	if err != nil || result.ExitCode != 3 || strings.TrimSpace(string(result.Stderr)) != "boom" {
		t.Fatalf("%+v %v", result, err)
	}
	result, err = runner.Run(context.Background(), ports.ProcessRequest{Path: path, Args: []string{"big"}, Dir: t.TempDir(), MaxOutput: 10})
	if err != nil || len(result.Stdout) != 10 || !result.Truncated {
		t.Fatalf("%d %v %v", len(result.Stdout), result.Truncated, err)
	}
}

func TestCancelKills(t *testing.T) {
	_, path := installed(t, "demo")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := execrun.New().Run(ctx, ports.ProcessRequest{Path: path, Args: []string{"sleep"}, Dir: t.TempDir()})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("not killed")
	}
	if _, err := execrun.New().Run(ctx, ports.ProcessRequest{Path: path}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
}

func TestRelativePathAndStartFailure(t *testing.T) {
	runner := execrun.New()
	if _, err := runner.Run(context.Background(), ports.ProcessRequest{Path: "demo"}); !errors.Is(err, ports.ErrProcessStart) {
		t.Fatalf("err %v", err)
	}
	missing := filepath.Join(t.TempDir(), "nothing")
	if _, err := runner.Run(context.Background(), ports.ProcessRequest{Path: missing}); !errors.Is(err, ports.ErrProcessStart) {
		t.Fatalf("err %v", err)
	}
}

func TestLocator(t *testing.T) {
	directory, path := installed(t, "demo")
	directories := []string{directory}
	locator := execrun.NewLocator(func() []string { return directories })
	if got, err := locator.Locate("demo"); err != nil || got != path {
		t.Fatalf("%s %v", got, err)
	}
	directories = nil // resolved once: remembered
	if got, err := locator.Locate("demo"); err != nil || got != path {
		t.Fatalf("%s %v", got, err)
	}
	for _, bad := range []string{"", "..", "../demo", `a\b`, "nope"} {
		if _, err := locator.Locate(bad); !errors.Is(err, ports.ErrBinaryMissing) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if runtime.GOOS != "windows" {
		plain := filepath.Join(directory, "plain")
		if err := os.WriteFile(plain, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		directories = []string{directory}
		if _, err := locator.Locate("plain"); !errors.Is(err, ports.ErrBinaryMissing) {
			t.Fatal("a file that is not executable is not a program")
		}
	}
	if len(execrun.SearchDirs()) == 0 {
		t.Fatal("no search folder")
	}
	if execrun.NewLocator(nil) == nil {
		t.Fatal("default locator")
	}
}
