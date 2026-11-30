//go:build !windows

package procsup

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
	supervisorVariable = "KLEIA_LLAMA_SUPERVISOR"
	parentVariable     = "KLEIA_LLAMA_PARENT"
)

// Command builds the command that runs the server. With a supervisor, it
// runs the supervisor, which runs the server; both are in their own process
// group, so killing the group kills both.
func Command(executable string, arguments, environment []string, supervisor string) *exec.Cmd {
	var command *exec.Cmd
	if supervisor == "" {
		command = exec.Command(executable, arguments...) //nolint:gosec,noctx // our verified runtime; its lifetime is the Server's
	} else {
		command = exec.Command(supervisor, append([]string{executable}, arguments...)...) //nolint:gosec,noctx // Kleia's own executable
		environment = append(environment, supervisorVariable+"=1", parentVariable+"="+strconv.Itoa(os.Getpid()))
	}
	command.Env = environment
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return command
}

// Attach has nothing to attach on Unix: the supervisor watches Kleia.
func Attach(*exec.Cmd) (func(), error) { return func() {}, nil }

// Terminate asks the server (or its supervisor) to exit.
func Terminate(command *exec.Cmd) {
	_ = command.Process.Signal(syscall.SIGTERM)
}

// Kill kills the whole process group: the supervisor and the server.
func Kill(command *exec.Cmd) {
	_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
}

// RunSupervisorIfAsked turns the current process into a supervisor when
// Kleia started it as one, and exits with the server's status. Call it
// first thing in main (and in TestMain of the tests that start a server).
func RunSupervisorIfAsked() {
	if os.Getenv(supervisorVariable) != "1" {
		return
	}
	parent, err := strconv.Atoi(os.Getenv(parentVariable))
	if err != nil || len(os.Args) < 2 {
		os.Exit(2)
	}
	os.Exit(supervise(os.Args[1], os.Args[2:], parent, 200*time.Millisecond))
}

// supervise runs the server and kills it as soon as the parent is gone (an
// orphan is adopted by another process, so its parent id changes), or when
// it is asked to stop. It returns the server's exit status.
func supervise(executable string, arguments []string, parent int, every time.Duration) int {
	command := exec.Command(executable, arguments...) //nolint:gosec,noctx // the verified runtime Kleia asked for
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	command.Env = withoutSupervisorVariables(os.Environ())
	if err := command.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "procsup supervisor:", err)
		return 1
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return exitCode(err)
		case <-stop:
			_ = command.Process.Signal(syscall.SIGTERM)
		case <-tick.C:
			if os.Getppid() != parent {
				_ = command.Process.Kill()
			}
		}
	}
}

func withoutSupervisorVariables(environment []string) []string {
	out := environment[:0:0]
	for _, variable := range environment {
		if len(variable) >= len(supervisorVariable) && variable[:len(supervisorVariable)] == supervisorVariable ||
			len(variable) >= len(parentVariable) && variable[:len(parentVariable)] == parentVariable {
			continue
		}
		out = append(out, variable)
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
