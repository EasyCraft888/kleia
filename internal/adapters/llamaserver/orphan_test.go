package llamaserver_test

import (
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
)

// A crash of Kleia (a kill: nothing runs in Kleia) leaves no server behind.
// On Unix, the supervisor notices its parent is gone and kills the server;
// on Windows, the system kills the job object the server is in when
// Kleia's last handle to it closes.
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
