package llamaservertest

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
)

const envParentMode = "LLAMASERVERTEST_PARENT"

// RunParentIfAsked plays Kleia for StartParent: the test binary, started
// again, starts the fake server through the supervisor (itself), prints
// "ready", then waits to be killed. Call it in TestMain, after
// llamaserver.RunSupervisorIfAsked.
func RunParentIfAsked() {
	pidFile := os.Getenv(envParentMode)
	if pidFile == "" {
		return
	}
	exe, err := Build()
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	s := llamaserver.New(llamaserver.Options{
		Executable: func() (string, error) { return exe, nil },
		Supervisor: self,
		Env:        []string{"FAKE_PID_FILE=" + pidFile},
	})
	if _, _, err := s.Acquire(context.Background()); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println("ready")
	time.Sleep(time.Hour)
	os.Exit(0)
}

// StartParent starts the test binary as a Kleia that runs the fake server
// and returns once the server answers; the server writes its pid into
// pidFile. Kill the returned process to play a crash of Kleia.
func StartParent(pidFile string) (*exec.Cmd, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("test binary: %w", err)
	}
	cmd := exec.Command(self, "-test.run=^$") //nolint:noctx,gosec // the test binary itself; the caller kills it
	cmd.Env = append(os.Environ(), envParentMode+"="+pidFile)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("parent: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("parent: %w", err)
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	if line != "ready\n" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("parent: %q", strings.TrimSpace(line))
	}
	return cmd, nil
}
