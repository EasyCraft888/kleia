//go:build !windows

package llamaserver_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
)

func TestSuperviseKillsTheServerWhenTheParentIsGone(t *testing.T) {
	exe, err := llamaservertest.Build()
	if err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("FAKE_PID_FILE", pidFile)
	done := make(chan int, 1)
	// A parent that is not ours: the supervisor kills the server at once.
	go func() {
		done <- llamaserver.Supervise(exe, []string{"--host", "127.0.0.1", "--offline", "--embeddings"}, -1, 20*time.Millisecond)
	}()
	select {
	case code := <-done:
		if code == 0 {
			t.Errorf("a killed server exited with 0")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the supervisor did not kill the server")
	}
}

func TestSuperviseReturnsTheServerStatus(t *testing.T) {
	exe, err := llamaservertest.Build()
	if err != nil {
		t.Fatal(err)
	}
	if code := llamaserver.Supervise(exe, nil, os.Getppid(), time.Second); code != 2 {
		t.Errorf("status %d, want 2 (missing flags)", code)
	}
	t.Setenv("FAKE_EXIT", "0")
	if code := llamaserver.Supervise(exe, nil, os.Getppid(), time.Second); code != 0 {
		t.Errorf("status %d, want 0", code)
	}
	if code := llamaserver.Supervise(filepath.Join(t.TempDir(), "none"), nil, os.Getppid(), time.Second); code != 1 {
		t.Errorf("missing server: status %d", code)
	}
}

func TestSupervisorEnvironmentIsNotPassedOn(t *testing.T) {
	got := llamaserver.WithoutSupervisorEnv([]string{"PATH=/bin", "KLEIA_LLAMA_SUPERVISOR=1", "KLEIA_LLAMA_PARENT=42", "HOME=/h"})
	if !slices.Equal(got, []string{"PATH=/bin", "HOME=/h"}) {
		t.Errorf("env %v", got)
	}
}
