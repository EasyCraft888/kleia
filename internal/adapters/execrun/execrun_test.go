package execrun_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/ports"
)

// fakeProgram is the name under which the test binary plays a program.
const fakeProgram = "demo"

// call is what the fake program received, as it prints it.
type call struct {
	Args []string `json:"args"`
	Env  []string `json:"env"`
}

// TestMain lets the test binary play the program the tests run: installed
// under the name of fakeProgram, it behaves by its first argument instead
// of running the tests.
func TestMain(m *testing.M) {
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == fakeProgram {
		playProgram(os.Args[1:])
	}
	os.Exit(m.Run())
}

// playProgram never returns: "sleep" outlives any test, "big" writes more
// than any cap, "fail" exits with 3, anything else prints the call.
func playProgram(arguments []string) {
	if len(arguments) > 0 {
		switch arguments[0] {
		case "sleep":
			time.Sleep(30 * time.Second)
		case "big":
			fmt.Print(strings.Repeat("x", 1<<20))
			os.Exit(0)
		case "fail":
			fmt.Fprintln(os.Stderr, "boom")
			os.Exit(3)
		}
	}
	printed, _ := json.Marshal(call{Args: arguments, Env: os.Environ()})
	fmt.Println(string(printed))
	os.Exit(0)
}

// installed puts the fake program in a folder of the test's and returns the
// folder and the path the locator finds the program at.
func installed(t *testing.T) (string, string) {
	t.Helper()
	directory := t.TempDir()
	file := fakeProgram
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	binary, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, file), binary, 0o700); err != nil { //nolint:gosec // an executable of the test's
		t.Fatal(err)
	}
	path, err := execrun.NewLocator(func() []string { return []string{"relative", directory} }).Locate(fakeProgram)
	if err != nil {
		t.Fatal(err)
	}
	return directory, path
}

func TestRunPassesExactlyTheArgsAndTheEnv(t *testing.T) {
	_, path := installed(t)
	result, err := execrun.New().Run(context.Background(), ports.ProcessRequest{
		Path: path, Args: []string{"echo", "a; b | $(c)"}, Dir: t.TempDir(), Env: []string{"ONLY=1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got call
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
	_, path := installed(t)
	result, err := execrun.New().Run(context.Background(), ports.ProcessRequest{Path: path, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(result.Stdout), "KLEIA_EXECRUN_SECRET") {
		t.Fatal("Kleia's environment leaked")
	}
}

func TestExitCodeAndCap(t *testing.T) {
	_, path := installed(t)
	runner := execrun.New()
	result, err := runner.Run(context.Background(), ports.ProcessRequest{Path: path, Args: []string{"fail"}, Dir: t.TempDir()})
	// The first line only: a test binary built for coverage adds a warning
	// of its own when it exits.
	if err != nil || result.ExitCode != 3 || !strings.HasPrefix(string(result.Stderr), "boom\n") {
		t.Fatalf("%+v %v", result, err)
	}
	result, err = runner.Run(context.Background(), ports.ProcessRequest{Path: path, Args: []string{"big"}, Dir: t.TempDir(), MaxOutput: 10})
	if err != nil || len(result.Stdout) != 10 || !result.Truncated {
		t.Fatalf("%d %v %v", len(result.Stdout), result.Truncated, err)
	}
}

func TestCancelKills(t *testing.T) {
	_, path := installed(t)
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
	directory, path := installed(t)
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
