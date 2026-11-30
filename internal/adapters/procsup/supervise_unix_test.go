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

// childVariable turns the test binary into the supervised child: it exits with
// CHILD_EXIT, with 2 when it is given no argument, and otherwise runs until
// it is killed.
const childVariable = "PROCSUP_TEST_CHILD"

func TestMain(tests *testing.M) {
	if os.Getenv(childVariable) == "1" {
		if code, err := strconv.Atoi(os.Getenv("CHILD_EXIT")); err == nil {
			os.Exit(code)
		}
		if len(os.Args) < 2 {
			os.Exit(2)
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(tests.Run())
}

// child is the test binary, run as the supervised child.
func child(t *testing.T) string {
	t.Helper()
	t.Setenv(childVariable, "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return executable
}

func TestSuperviseKillsTheChildWhenTheParentIsGone(t *testing.T) {
	executable := child(t)
	done := make(chan int, 1)
	// A parent that is not ours: the supervisor kills the child at once.
	go func() {
		done <- procsup.Supervise(executable, []string{"run"}, -1, 20*time.Millisecond)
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
	executable := child(t)
	if code := procsup.Supervise(executable, nil, os.Getppid(), time.Second); code != 2 {
		t.Errorf("status %d, want 2 (no argument)", code)
	}
	t.Setenv("CHILD_EXIT", "0")
	if code := procsup.Supervise(executable, nil, os.Getppid(), time.Second); code != 0 {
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
