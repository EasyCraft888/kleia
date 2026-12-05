// Package execrun runs external programs: those of the CLI tools (ADR 0099)
// and the ffmpeg of the transcription. ports.ProcessRunner and
// ports.BinaryLocator over os/exec.
//
// A program is started directly, never through a shell, with exactly the
// environment of the request. It runs in its own session and process group
// (a job object on Windows; on macOS procsup also follows every fork), so
// the end of a call, cancelled or not, kills it and everything it started.
// Its outputs are kept up to a cap and the rest is dropped.
package execrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/adapters/procsup"
	"github.com/easycraft/kleia/internal/ports"
)

// waitDelay bounds the wait for the outputs once the program has exited: a
// child it left behind may hold them open.
const waitDelay = 2 * time.Second

// Runner is ports.ProcessRunner.
type Runner struct{}

// New returns the runner.
func New() *Runner { return &Runner{} }

// Run implements ports.ProcessRunner.
func (Runner) Run(ctx context.Context, request ports.ProcessRequest) (ports.ProcessResult, error) {
	if !filepath.IsAbs(request.Path) {
		return ports.ProcessResult{}, fmt.Errorf("execrun: %q is not an absolute path: %w", request.Path, ports.ErrProcessStart)
	}
	if err := ctx.Err(); err != nil {
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w", err)
	}
	limit := request.MaxOutput
	if limit <= 0 {
		limit = ports.DefaultMaxOutput
	}
	environment := request.Env
	if environment == nil {
		environment = []string{} // nil would hand the program Kleia's own environment
	}
	command := procsup.Command(request.Path, request.Args, environment, "")
	command.Dir = request.Dir
	stdout, stderr := &capped{max: limit}, &capped{max: limit}
	command.Stdout, command.Stderr = stdout, stderr
	command.Stdin = bytes.NewReader(request.Stdin)
	command.WaitDelay = waitDelay
	if err := command.Start(); err != nil {
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w: %w", ports.ErrProcessStart, err)
	}
	release, err := procsup.Attach(command)
	if err != nil {
		procsup.Kill(command)
		_ = command.Wait()
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w: %w", ports.ErrProcessStart, err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	var waitErr error
	select {
	case waitErr = <-done:
	case <-ctx.Done():
		procsup.Kill(command)
		release()
		<-done //nolint:errcheck // killed: its status says nothing
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w", ctx.Err())
	}
	procsup.Kill(command) // what the program left running goes with it
	release()
	result := ports.ProcessResult{
		Stdout: stdout.buffer.Bytes(), Stderr: stderr.buffer.Bytes(),
		Truncated: stdout.cut || stderr.cut,
	}
	var exit *exec.ExitError
	switch {
	case waitErr == nil:
	case errors.As(waitErr, &exit):
		result.ExitCode = exit.ExitCode()
		if result.ExitCode < 0 {
			result.ExitCode = 1 // killed by a signal
		}
	case errors.Is(waitErr, exec.ErrWaitDelay):
		// The program exited; a child it left held the outputs open.
	default:
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w", waitErr)
	}
	return result, nil
}

// capped keeps the first max bytes written to it and drops the rest.
type capped struct {
	max    int
	buffer bytes.Buffer
	cut    bool
}

func (capped *capped) Write(data []byte) (int, error) {
	if room := capped.max - capped.buffer.Len(); room > 0 {
		if len(data) > room {
			capped.buffer.Write(data[:room])
			capped.cut = true
		} else {
			capped.buffer.Write(data)
		}
	} else if len(data) > 0 {
		capped.cut = true
	}
	return len(data), nil
}

// Locator is ports.BinaryLocator. It looks in the folders of PATH, then in
// the folders where package managers install programs: a desktop
// application started from the Dock or the Start menu often gets a PATH
// without them.
type Locator struct {
	directories func() []string
	mu          sync.Mutex
	found       map[string]string
}

// NewLocator looks in these folders, in this order; nil: SearchDirs.
func NewLocator(directories func() []string) *Locator {
	if directories == nil {
		directories = SearchDirs
	}
	return &Locator{directories: directories, found: map[string]string{}}
}

// Locate implements ports.BinaryLocator. A program found is remembered for
// the life of the Locator; a missing one is looked for again next time, so
// installing it needs no restart.
func (locator *Locator) Locate(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return "", fmt.Errorf("execrun: %q: %w", name, ports.ErrBinaryMissing)
	}
	locator.mu.Lock()
	defer locator.mu.Unlock()
	if path, ok := locator.found[name]; ok {
		return path, nil
	}
	for _, directory := range locator.directories() {
		if !filepath.IsAbs(directory) {
			continue // a relative PATH entry would follow the working directory
		}
		for _, file := range candidates(name) {
			path := filepath.Join(directory, file)
			if executable(path) {
				locator.found[name] = path
				return path, nil
			}
		}
	}
	return "", fmt.Errorf("execrun: %s: %w", name, ports.ErrBinaryMissing)
}

// candidates are the file names of a program: itself, and on Windows its
// ".exe" only. A ".cmd" or ".bat" runs through cmd.exe, which would
// interpret the arguments: never.
func candidates(name string) []string {
	if runtime.GOOS != "windows" {
		return []string{name}
	}
	return []string{name + ".exe"}
}

func executable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0
}

// SearchDirs are the folders of PATH, then the usual install folders of
// the system's package managers.
func SearchDirs() []string {
	directories := filepath.SplitList(os.Getenv("PATH"))
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		directories = append(directories, "/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin")
	case "linux":
		directories = append(directories, "/usr/local/bin", "/usr/bin", "/home/linuxbrew/.linuxbrew/bin", "/snap/bin")
	case "windows":
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			directories = append(directories, filepath.Join(local, "Microsoft", "WinGet", "Links"))
		}
		if home != "" {
			directories = append(directories, filepath.Join(home, "scoop", "shims"))
		}
	}
	if home != "" && runtime.GOOS != "windows" {
		directories = append(directories, filepath.Join(home, ".local", "bin"))
	}
	return directories
}
