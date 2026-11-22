//go:build !windows

package llamaserver_test

import (
	"context"
	"os"
	"syscall"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
)

func alive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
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
