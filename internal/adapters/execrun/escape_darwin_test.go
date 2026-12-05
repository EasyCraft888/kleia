//go:build darwin

package execrun_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/ports"
)

// perl ships with macOS, which has no setsid program.
const perl = "/usr/bin/perl"

// escapee forks a child that leaves the process group and the session
// (setsid), so a group kill misses it; the child writes its pid, closes its
// outputs and, if it is still alive after a while, writes the marker file.
// The parent waits for the pid file, sleeps PARENT_SLEEP seconds and exits.
const escapee = `use POSIX;
my $dir = $ENV{A};
my $pid = fork;
if ($pid) {
	select(undef, undef, undef, 0.02) until -e "$dir/pid";
	select(undef, undef, undef, $ENV{PARENT_SLEEP});
	exit 0;
}
POSIX::setsid();
open my $out, ">", "$dir/pid.tmp"; print $out $$; close $out; rename "$dir/pid.tmp", "$dir/pid";
close STDOUT; close STDERR; close STDIN;
select(undef, undef, undef, 1.5);
open my $marker, ">", "$dir/survived"; close $marker;
`

func escapeRequest(t *testing.T, parentSleep string) (ports.ProcessRequest, string) {
	t.Helper()
	if _, err := os.Stat(perl); err != nil {
		t.Skip("no perl")
	}
	directory := t.TempDir()
	return ports.ProcessRequest{
		Path: perl, Args: []string{"-e", escapee}, Dir: directory,
		Env: []string{"A=" + directory, "PARENT_SLEEP=" + parentSleep},
	}, directory
}

// assertNoSurvivor checks that the escaped grandchild is gone and never
// writes its marker.
func assertNoSurvivor(t *testing.T, directory string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(directory, "pid"))
	if err != nil {
		t.Fatalf("the escapee never started: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(content)))
	if err != nil {
		t.Fatal(err)
	}
	// Killed, the orphan stays a zombie until launchd reaps it.
	for deadline := time.Now().Add(time.Second); ; time.Sleep(20 * time.Millisecond) {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			break
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("the escapee %d outlived the call: %v", pid, err)
		}
	}
	time.Sleep(2 * time.Second)
	if _, err := os.Stat(filepath.Join(directory, "survived")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the escapee wrote after the call: %v", err)
	}
}

func TestNoForkOutlivesANormalEnd(t *testing.T) {
	t.Parallel()
	request, directory := escapeRequest(t, "0")
	result, err := execrun.New().Run(context.Background(), request)
	if err != nil || result.ExitCode != 0 {
		t.Fatalf("%+v %v", result, err)
	}
	assertNoSurvivor(t, directory)
}

func TestNoForkOutlivesACancellation(t *testing.T) {
	t.Parallel()
	request, directory := escapeRequest(t, "30")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			if _, err := os.Stat(filepath.Join(directory, "pid")); err == nil {
				cancel()
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if _, err := execrun.New().Run(ctx, request); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	assertNoSurvivor(t, directory)
}

func TestNoForkOutlivesATimeout(t *testing.T) {
	t.Parallel()
	request, directory := escapeRequest(t, "30")
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	if _, err := execrun.New().Run(ctx, request); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	assertNoSurvivor(t, directory)
}
