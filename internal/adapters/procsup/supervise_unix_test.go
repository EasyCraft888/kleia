//go:build !windows

package procsup_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/procsup"
)

// envChild turns the test binary into the supervised child: it exits with
// CHILD_EXIT, with 2 when it is given no argument, and otherwise runs until
// it is killed.
const envChild = "PROCSUP_TEST_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(envChild) == "1" {
		if code, err := strconv.Atoi(os.Getenv("CHILD_EXIT")); err == nil {
			os.Exit(code)
		}
		if len(os.Args) < 2 {
			os.Exit(2)
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// child is the test binary, run as the supervised child.
func child(t *testing.T) string {
	t.Helper()
	t.Setenv(envChild, "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestSuperviseKillsTheChildWhenTheParentIsGone(t *testing.T) {
	exe := child(t)
	done := make(chan int, 1)
	// A parent that is not ours: the supervisor kills the child at once.
	go func() {
		done <- procsup.Supervise(exe, []string{"run"}, -1, 20*time.Millisecond)
	}()
	select {
	case code := <-done:
		if code == 0 {
			t.Errorf("a killed child exited with 0")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the supervisor did not kill the child")
	}
}

func TestSuperviseReturnsTheChildStatus(t *testing.T) {
	exe := child(t)
	if code := procsup.Supervise(exe, nil, os.Getppid(), time.Second); code != 2 {
		t.Errorf("status %d, want 2 (no argument)", code)
	}
	t.Setenv("CHILD_EXIT", "0")
	if code := procsup.Supervise(exe, nil, os.Getppid(), time.Second); code != 0 {
		t.Errorf("status %d, want 0", code)
	}
	if code := procsup.Supervise(filepath.Join(t.TempDir(), "none"), nil, os.Getppid(), time.Second); code != 1 {
		t.Errorf("missing child: status %d", code)
	}
}

func TestSupervisorEnvironmentIsNotPassedOn(t *testing.T) {
	got := procsup.WithoutSupervisorEnv([]string{"PATH=/bin", "KLEIA_LLAMA_SUPERVISOR=1", "KLEIA_LLAMA_PARENT=42", "HOME=/h"})
	if !slices.Equal(got, []string{"PATH=/bin", "HOME=/h"}) {
		t.Errorf("env %v", got)
	}
}
