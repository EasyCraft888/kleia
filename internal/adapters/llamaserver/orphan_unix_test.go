//go:build !windows

package llamaserver_test

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
)

func alive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// A crash of Kleia (SIGKILL: nothing runs in Kleia) leaves no server
// behind: the supervisor notices its parent is gone and kills it.
func TestNoOrphanAfterACrashOfKleia(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	parent, err := llamaservertest.StartParent(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid := readPid(t, filepath.Dir(pidFile))
	if !alive(pid) {
		t.Fatal("the server is not running")
	}
	_ = parent.Process.Kill()
	_ = parent.Wait()
	eventually(t, "killed with Kleia", func() bool { return !alive(pid) })
}

// Close stops the server through its supervisor.
func TestCloseThroughTheSupervisor(t *testing.T) {
	opts, dir := fakeServer(t)
	self, _ := os.Executable()
	opts.Supervisor = self
	s := llamaserver.New(opts)
	_, release, err := s.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
	pid := readPid(t, dir)
	_ = s.Close()
	eventually(t, "stopped", func() bool { return !alive(pid) })
}
