package sandbox

import (
	"errors"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// locator finds the programs it lists, at /bin.
type locator []string

func (programs locator) Locate(name string) (string, error) {
	if slices.Contains(programs, name) {
		return "/bin/" + name, nil
	}
	return "", ports.ErrBinaryMissing
}

func TestNoSandboxOnWindows(t *testing.T) {
	system := forSystem("windows", locator{"bwrap"})
	if system.Available() || system.Name() != "" {
		t.Fatal("Windows has a sandbox")
	}
	if _, err := system.Wrap(ports.ProcessRequest{Path: "/bin/sh"}, ports.SandboxPolicy{}); !errors.Is(err, ports.ErrSandboxUnavailable) {
		t.Fatalf("wrapped without a sandbox: %v", err)
	}
}

func TestLinuxNeedsBubblewrap(t *testing.T) {
	missing := forSystem("linux", locator{})
	if missing.Available() || missing.Name() != Bubblewrap {
		t.Fatal("a sandbox without bubblewrap")
	}
	if _, err := missing.Wrap(ports.ProcessRequest{Path: "/bin/sh"}, ports.SandboxPolicy{}); !errors.Is(err, ports.ErrSandboxUnavailable) {
		t.Fatalf("wrapped without bubblewrap: %v", err)
	}
	present := forSystem("linux", locator{"bwrap"})
	wrapped, err := present.Wrap(ports.ProcessRequest{Path: "/bin/sh", Args: []string{"-c", "true"}, Dir: "/w"},
		ports.SandboxPolicy{Writable: []string{"/w"}})
	if err != nil || !present.Available() {
		t.Fatalf("bubblewrap is there: %v", err)
	}
	if wrapped.Path != "/bin/bwrap" || !slices.Equal(wrapped.Args[len(wrapped.Args)-4:], []string{"--", "/bin/sh", "-c", "true"}) {
		t.Fatalf("%s %v", wrapped.Path, wrapped.Args)
	}
}

func TestMacOSUsesItsOwnSandboxExec(t *testing.T) {
	missing := &darwin{path: "/nowhere/sandbox-exec"}
	if _, err := missing.Wrap(ports.ProcessRequest{Path: "/bin/sh"}, ports.SandboxPolicy{}); !errors.Is(err, ports.ErrSandboxUnavailable) {
		t.Fatalf("wrapped without sandbox-exec: %v", err)
	}
	system := forSystem("darwin", locator{"sandbox-exec"})
	if system.Name() != SandboxExec {
		t.Fatal(system.Name())
	}
	wrapped, err := (&darwin{path: "/bin/sh"}).Wrap(ports.ProcessRequest{Path: "/bin/echo", Args: []string{"hi"}}, ports.SandboxPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	if wrapped.Path != "/bin/sh" || wrapped.Args[0] != "-p" || !slices.Equal(wrapped.Args[2:], []string{"/bin/echo", "hi"}) {
		t.Fatalf("%s %v", wrapped.Path, wrapped.Args)
	}
	if darwinSystem, ok := system.(*darwin); !ok || darwinSystem.path != "/usr/bin/sandbox-exec" {
		t.Fatal("sandbox-exec is looked up elsewhere than /usr/bin")
	}
}
