// Package execrun runs the external programs of the CLI tools (E13-1,
// ADR 0053): ports.ProcessRunner and ports.BinaryLocator over os/exec.
//
// A program is started directly, never through a shell, with exactly the
// environment of the request. It runs in its own process group (a job
// object on Windows), so cancelling a call kills it and everything it
// started. Its outputs are kept up to a cap and the rest is dropped.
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
func (Runner) Run(ctx context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	if !filepath.IsAbs(req.Path) {
		return ports.ProcessResult{}, fmt.Errorf("execrun: %q is not an absolute path: %w", req.Path, ports.ErrProcessStart)
	}
	if err := ctx.Err(); err != nil {
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w", err)
	}
	limit := req.MaxOutput
	if limit <= 0 {
		limit = ports.DefaultMaxOutput
	}
	env := req.Env
	if env == nil {
		env = []string{} // nil would hand the program Kleia's own environment
	}
	cmd := procsup.Command(req.Path, req.Args, env, "")
	cmd.Dir = req.Dir
	stdout, stderr := &capped{max: limit}, &capped{max: limit}
	if req.StopAtCap {
		stdout.full = make(chan struct{})
	}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.Stdin = bytes.NewReader(req.Stdin)
	cmd.WaitDelay = waitDelay
	if err := cmd.Start(); err != nil {
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w: %w", ports.ErrProcessStart, err)
	}
	release, err := procsup.Attach(cmd)
	if err != nil {
		procsup.Kill(cmd)
		_ = cmd.Wait()
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w: %w", ports.ErrProcessStart, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var waitErr error
	select {
	case waitErr = <-done:
	case <-stdout.full: // nil unless StopAtCap: never ready
		procsup.Kill(cmd)
		release()
		<-done //nolint:errcheck // killed at the cap: its status says nothing
		return ports.ProcessResult{
			ExitCode: -1, Stdout: stdout.buf.Bytes(), Stderr: stderr.buf.Bytes(),
			Truncated: true, Stopped: true,
		}, nil
	case <-ctx.Done():
		procsup.Kill(cmd)
		release()
		<-done //nolint:errcheck // killed: its status says nothing
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w", ctx.Err())
	}
	procsup.Kill(cmd) // what the program left running goes with it
	release()
	res := ports.ProcessResult{
		Stdout: stdout.buf.Bytes(), Stderr: stderr.buf.Bytes(),
		Truncated: stdout.cut || stderr.cut,
	}
	var exit *exec.ExitError
	switch {
	case waitErr == nil:
	case errors.As(waitErr, &exit):
		res.ExitCode = exit.ExitCode()
		if res.ExitCode < 0 {
			res.ExitCode = 1 // killed by a signal
		}
	case errors.Is(waitErr, exec.ErrWaitDelay):
		// The program exited; a child it left held the outputs open.
	default:
		return ports.ProcessResult{}, fmt.Errorf("execrun: %w", waitErr)
	}
	return res, nil
}

// capped keeps the first max bytes written to it and drops the rest. With
// full set, it closes full the first time it drops something.
type capped struct {
	max  int
	buf  bytes.Buffer
	cut  bool
	full chan struct{}
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
			c.setCut()
		} else {
			c.buf.Write(p)
		}
	} else if len(p) > 0 {
		c.setCut()
	}
	return len(p), nil
}

func (c *capped) setCut() {
	if !c.cut && c.full != nil {
		close(c.full)
	}
	c.cut = true
}

// Locator is ports.BinaryLocator. It looks in the folders of PATH, then in
// the folders where package managers install programs: a desktop
// application started from the Dock or the Start menu often gets a PATH
// without them.
type Locator struct {
	dirs  func() []string
	mu    sync.Mutex
	found map[string]string
}

// NewLocator looks in these folders, in this order; nil: SearchDirs.
func NewLocator(dirs func() []string) *Locator {
	if dirs == nil {
		dirs = SearchDirs
	}
	return &Locator{dirs: dirs, found: map[string]string{}}
}

// Locate implements ports.BinaryLocator. A program found is remembered for
// the life of the Locator; a missing one is looked for again next time, so
// installing it needs no restart.
func (l *Locator) Locate(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return "", fmt.Errorf("execrun: %q: %w", name, ports.ErrBinaryMissing)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if p, ok := l.found[name]; ok {
		return p, nil
	}
	for _, dir := range l.dirs() {
		if !filepath.IsAbs(dir) {
			continue // a relative PATH entry would follow the working directory
		}
		for _, file := range candidates(name) {
			p := filepath.Join(dir, file)
			if executable(p) {
				l.found[name] = p
				return p, nil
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

func executable(p string) bool {
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0
}

// SearchDirs are the folders of PATH, then the usual install folders of
// the system's package managers.
func SearchDirs() []string {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin")
	case "linux":
		dirs = append(dirs, "/usr/local/bin", "/usr/bin", "/home/linuxbrew/.linuxbrew/bin", "/snap/bin")
	case "windows":
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			dirs = append(dirs, filepath.Join(local, "Microsoft", "WinGet", "Links"))
		}
		if home != "" {
			dirs = append(dirs, filepath.Join(home, "scoop", "shims"))
		}
	}
	if home != "" && runtime.GOOS != "windows" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	return dirs
}
