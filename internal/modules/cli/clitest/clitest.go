// Package clitest installs fake programs for the tests of the CLI tools:
// one Go program (fakecli) built once, copied under each program's name
// into a folder of the test's, which the locator then searches.
package clitest

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

var (
	once  sync.Once
	built string
	err   error
)

// build compiles the fake once per test binary.
func build() (string, error) {
	once.Do(func() {
		dir, mkErr := os.MkdirTemp("", "kleia-fakecli-")
		if mkErr != nil {
			err = mkErr
			return
		}
		built = filepath.Join(dir, exeName("fakecli"))
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		const pkg = "github.com/easycraft/kleia/internal/modules/cli/clitest/fakecli"
		cmd := exec.CommandContext(ctx, "go", "build", "-o", built, pkg) //nolint:gosec // a temporary path of ours
		if out, buildErr := cmd.CombinedOutput(); buildErr != nil {
			err = fmt.Errorf("building the fake: %w\n%s", buildErr, out)
		}
	})
	return built, err
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// Install puts the fake in dir under each of these program names.
func Install(dir string, names ...string) error {
	exe, err := build()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(exe) //nolint:gosec // built by build
	if err != nil {
		return fmt.Errorf("clitest: %w", err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, exeName(n)), data, 0o700); err != nil { //nolint:gosec // an executable of the test's
			return fmt.Errorf("clitest: %w", err)
		}
	}
	return nil
}

// Call is one run of a fake, as it recorded it.
type Call struct {
	Name string   `json:"name"`
	Args []string `json:"args"`
	Dir  string   `json:"cwd"`
	Env  []string `json:"env"`
}

// Calls are the runs of the fakes installed in dir, in order.
func Calls(dir string) ([]Call, error) {
	f, err := os.Open(filepath.Join(dir, "calls.jsonl")) //nolint:gosec // a file of the test's
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("clitest: %w", err)
	}
	defer func() { _ = f.Close() }()
	var out []Call
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var c Call
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return nil, fmt.Errorf("clitest: %w", err)
		}
		out = append(out, c)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("clitest: %w", err)
	}
	return out, nil
}

// Mark creates a marker file the fakes read ("unauthenticated").
func Mark(dir, name string) error {
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
		return fmt.Errorf("clitest: %w", err)
	}
	return nil
}
