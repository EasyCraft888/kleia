//go:build !windows

package llamaserver

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

// Environment of the supervisor mode of Kleia's executable.
const (
	envSupervisor = "KLEIA_LLAMA_SUPERVISOR"
	envParent     = "KLEIA_LLAMA_PARENT"
)

// command builds the command that runs the server. With a supervisor, it
// runs the supervisor, which runs the server; both are in their own process
// group, so killing the group kills both.
func command(exe string, args, env []string, supervisor string) *exec.Cmd {
	var cmd *exec.Cmd
	if supervisor == "" {
		cmd = exec.Command(exe, args...) //nolint:gosec,noctx // our verified runtime; its lifetime is the Server's
	} else {
		cmd = exec.Command(supervisor, append([]string{exe}, args...)...) //nolint:gosec,noctx // Kleia's own executable
		env = append(env, envSupervisor+"=1", envParent+"="+strconv.Itoa(os.Getpid()))
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// attach has nothing to attach on Unix: the supervisor watches Kleia.
func attach(*exec.Cmd) (func(), error) { return func() {}, nil }

// terminate asks the server (or its supervisor) to exit.
func terminate(cmd *exec.Cmd) {
	_ = cmd.Process.Signal(syscall.SIGTERM)
}

// kill kills the whole process group: the supervisor and the server.
func kill(cmd *exec.Cmd) {
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

// RunSupervisorIfAsked turns the current process into a supervisor when
// Kleia started it as one, and exits with the server's status. Call it
// first thing in main (and in TestMain of the tests that start a server).
func RunSupervisorIfAsked() {
	if os.Getenv(envSupervisor) != "1" {
		return
	}
	parent, err := strconv.Atoi(os.Getenv(envParent))
	if err != nil || len(os.Args) < 2 {
		os.Exit(2)
	}
	os.Exit(supervise(os.Args[1], os.Args[2:], parent, 200*time.Millisecond))
}

// supervise runs the server and kills it as soon as the parent is gone (an
// orphan is adopted by another process, so its parent id changes), or when
// it is asked to stop. It returns the server's exit status.
func supervise(exe string, args []string, parent int, every time.Duration) int {
	cmd := exec.Command(exe, args...) //nolint:gosec,noctx // the verified runtime Kleia asked for
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = withoutSupervisorEnv(os.Environ())
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "llamaserver supervisor:", err)
		return 1
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return exitCode(err)
		case <-stop:
			_ = cmd.Process.Signal(syscall.SIGTERM)
		case <-tick.C:
			if os.Getppid() != parent {
				_ = cmd.Process.Kill()
			}
		}
	}
}

func withoutSupervisorEnv(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if len(kv) >= len(envSupervisor) && kv[:len(envSupervisor)] == envSupervisor ||
			len(kv) >= len(envParent) && kv[:len(envParent)] == envParent {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if code := exit.ExitCode(); code >= 0 {
			return code
		}
		return 1 // killed by a signal
	}
	if err != nil {
		return 1
	}
	return 0
}
