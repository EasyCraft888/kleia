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
	dir := t.TempDir()
	if err := clitest.Install(dir, name); err != nil {
		t.Fatal(err)
	}
	p, err := execrun.NewLocator(func() []string { return []string{"relative", dir} }).Locate(name)
	if err != nil {
		t.Fatal(err)
	}
	return dir, p
}

func TestRunPassesExactlyTheArgsAndTheEnv(t *testing.T) {
	_, p := installed(t, "demo")
	res, err := execrun.New().Run(context.Background(), ports.ProcessRequest{
		Path: p, Args: []string{"echo", "a; b | $(c)"}, Dir: t.TempDir(), Env: []string{"ONLY=1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got clitest.Call
	if err := json.Unmarshal(res.Stdout, &got); err != nil {
		t.Fatalf("%v: %s", err, res.Stdout)
	}
	if strings.Join(got.Args, "|") != "echo|a; b | $(c)" {
		t.Fatalf("args %q", got.Args)
	}
	for _, kv := range got.Env {
		if strings.HasPrefix(kv, "PATH=") || strings.HasPrefix(kv, "HOME=") {
			t.Fatalf("inherited %s", kv)
		}
	}
}

func TestNilEnvInheritsNothing(t *testing.T) {
	t.Setenv("KLEIA_EXECRUN_SECRET", "x")
	_, p := installed(t, "demo")
	res, err := execrun.New().Run(context.Background(), ports.ProcessRequest{Path: p, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(res.Stdout), "KLEIA_EXECRUN_SECRET") {
		t.Fatal("Kleia's environment leaked")
	}
}

func TestExitCodeAndCap(t *testing.T) {
	_, p := installed(t, "demo")
	r := execrun.New()
	res, err := r.Run(context.Background(), ports.ProcessRequest{Path: p, Args: []string{"fail"}, Dir: t.TempDir()})
	if err != nil || res.ExitCode != 3 || strings.TrimSpace(string(res.Stderr)) != "boom" {
		t.Fatalf("%+v %v", res, err)
	}
	res, err = r.Run(context.Background(), ports.ProcessRequest{Path: p, Args: []string{"big"}, Dir: t.TempDir(), MaxOutput: 10})
	if err != nil || len(res.Stdout) != 10 || !res.Truncated {
		t.Fatalf("%d %v %v", len(res.Stdout), res.Truncated, err)
	}
}

func TestStopAtCapKillsTheProgram(t *testing.T) {
	_, p := installed(t, "demo")
	start := time.Now()
	res, err := execrun.New().Run(context.Background(), ports.ProcessRequest{
		Path: p, Args: []string{"forever"}, Dir: t.TempDir(), MaxOutput: 64 << 10, StopAtCap: true,
	})
	if err != nil || !res.Stopped || !res.Truncated || res.ExitCode != -1 || len(res.Stdout) != 64<<10 {
		t.Fatalf("%v stopped=%v truncated=%v exit=%d len=%d", err, res.Stopped, res.Truncated, res.ExitCode, len(res.Stdout))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("stopped after %v", d)
	}
	// Under the cap, StopAtCap changes nothing.
	res, err = execrun.New().Run(context.Background(), ports.ProcessRequest{
		Path: p, Args: []string{"big"}, Dir: t.TempDir(), MaxOutput: 2 << 20, StopAtCap: true,
	})
	if err != nil || res.Stopped || res.Truncated || res.ExitCode != 0 || len(res.Stdout) != 1<<20 {
		t.Fatalf("%v %+v", err, res.Stopped)
	}
}

func TestCancelKills(t *testing.T) {
	_, p := installed(t, "demo")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := execrun.New().Run(ctx, ports.ProcessRequest{Path: p, Args: []string{"sleep"}, Dir: t.TempDir()})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("not killed")
	}
	if _, err := execrun.New().Run(ctx, ports.ProcessRequest{Path: p}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
}

func TestRelativePathAndStartFailure(t *testing.T) {
	r := execrun.New()
	if _, err := r.Run(context.Background(), ports.ProcessRequest{Path: "demo"}); !errors.Is(err, ports.ErrProcessStart) {
		t.Fatalf("err %v", err)
	}
	missing := filepath.Join(t.TempDir(), "nothing")
	if _, err := r.Run(context.Background(), ports.ProcessRequest{Path: missing}); !errors.Is(err, ports.ErrProcessStart) {
		t.Fatalf("err %v", err)
	}
}

func TestLocator(t *testing.T) {
	dir, p := installed(t, "demo")
	dirs := []string{dir}
	l := execrun.NewLocator(func() []string { return dirs })
	if got, err := l.Locate("demo"); err != nil || got != p {
		t.Fatalf("%s %v", got, err)
	}
	dirs = nil // resolved once: remembered
	if got, err := l.Locate("demo"); err != nil || got != p {
		t.Fatalf("%s %v", got, err)
	}
	for _, bad := range []string{"", "..", "../demo", `a\b`, "nope"} {
		if _, err := l.Locate(bad); !errors.Is(err, ports.ErrBinaryMissing) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if runtime.GOOS != "windows" {
		plain := filepath.Join(dir, "plain")
		if err := os.WriteFile(plain, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		dirs = []string{dir}
		if _, err := l.Locate("plain"); !errors.Is(err, ports.ErrBinaryMissing) {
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
