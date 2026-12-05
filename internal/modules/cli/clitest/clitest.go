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
	once     sync.Once
	built    string
	buildErr error
)

// build compiles the fake once per test binary.
func build() (string, error) {
	once.Do(func() {
		folder, err := os.MkdirTemp("", "kleia-fakecli-")
		if err != nil {
			buildErr = err
			return
		}
		built = filepath.Join(folder, executableName("fakecli"))
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		const fake = "github.com/easycraft/kleia/internal/modules/cli/clitest/fakecli"
		compile := exec.CommandContext(ctx, "go", "build", "-o", built, fake) //nolint:gosec // a temporary path of ours
		if output, err := compile.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("building the fake: %w\n%s", err, output)
		}
	})
	return built, buildErr
}

func executableName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// Install puts the fake in folder under each of these program names.
func Install(folder string, names ...string) error {
	executable, err := build()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(executable) //nolint:gosec // built by build
	if err != nil {
		return fmt.Errorf("clitest: %w", err)
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(folder, executableName(name)), data, 0o700); err != nil { //nolint:gosec // an executable of the test's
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

// Calls are the runs of the fakes installed in folder, in order.
func Calls(folder string) ([]Call, error) {
	file, err := os.Open(filepath.Join(folder, "calls.jsonl")) //nolint:gosec // a file of the test's
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("clitest: %w", err)
	}
	defer func() { _ = file.Close() }()
	var calls []Call
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		var call Call
		if err := json.Unmarshal(scanner.Bytes(), &call); err != nil {
			return nil, fmt.Errorf("clitest: %w", err)
		}
		calls = append(calls, call)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("clitest: %w", err)
	}
	return calls, nil
}
