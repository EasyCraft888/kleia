//go:build darwin

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

const (
	sandboxExec  = "/usr/bin/sandbox-exec"
	pollInterval = 100 * time.Millisecond
)

// Start runs the program under Seatbelt, in its own process group, and
// returns once it answers GET /health on its unix socket.
func (s *Sandbox) Start(ctx context.Context, spec ports.SandboxSpec) (ports.SandboxRun, error) {
	if err := Check(spec, s.protected); err != nil {
		return ports.SandboxRun{}, err
	}
	// Seatbelt matches real paths.
	var err error
	for _, p := range []*string{&spec.Executable, &spec.ModelPath} {
		if *p, err = filepath.EvalSymlinks(*p); err != nil {
			return ports.SandboxRun{}, fmt.Errorf("sandbox: %w", err)
		}
	}
	if err := os.MkdirAll(spec.ScratchDir, 0o700); err != nil {
		return ports.SandboxRun{}, fmt.Errorf("sandbox: scratch: %w", err)
	}
	if spec.ScratchDir, err = filepath.EvalSymlinks(spec.ScratchDir); err != nil {
		return ports.SandboxRun{}, fmt.Errorf("sandbox: %w", err)
	}

	args := append([]string{"-p", Profile(spec), spec.Executable}, Args(spec)...)
	// The command is not tied to ctx: ctx bounds the wait for readiness, the
	// process outlives Start.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), sandboxExec, args...) //nolint:gosec // fixed binary; the profile and the paths are Kleia's
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = os.Environ()
	if err := cmd.Start(); err != nil {
		return ports.SandboxRun{}, fmt.Errorf("sandbox: start: %w", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	stop := func(context.Context) error {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-exited
		return nil
	}
	socket := filepath.Join(spec.ScratchDir, socketName)
	if err := waitHealthy(ctx, socket, exited); err != nil {
		_ = stop(ctx)
		return ports.SandboxRun{}, err
	}
	_ = os.Chmod(socket, 0o600)
	return ports.SandboxRun{Endpoint: socket, Stop: stop}, nil
}

// waitHealthy polls GET /health over the unix socket until it answers 200.
func waitHealthy(ctx context.Context, socket string, exited <-chan struct{}) error {
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}, DisableKeepAlives: true},
	}
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://sandbox/health", http.NoBody)
		if err != nil {
			return fmt.Errorf("sandbox: %w", err)
		}
		if resp, err := client.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("sandbox: not ready: %w", ctx.Err())
		case <-exited:
			return errors.New("sandbox: the program exited before it was ready")
		case <-time.After(pollInterval):
		}
	}
}
