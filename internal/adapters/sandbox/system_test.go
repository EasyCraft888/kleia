package sandbox

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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

func TestLinuxNetworkGoesThroughAHelper(t *testing.T) {
	request := ports.ProcessRequest{Path: "/bin/sh", Args: []string{"-c", "true"}, Dir: "/w"}
	policy := ports.SandboxPolicy{Writable: []string{"/w"}, Network: true}
	for programs, helper := range map[*locator]string{
		{"bwrap", "pasta", "slirp4netns"}: Pasta,
		{"bwrap", "pasta"}:                Pasta,
		{"bwrap", "slirp4netns"}:          Slirp4netns,
	} {
		wrapped, err := forSystem("linux", *programs).Wrap(request, policy)
		if err != nil {
			t.Fatal(err)
		}
		if wrapped.Path != shellPath || !slices.Equal(wrapped.Args[:6], []string{"-c", networkScript, "kleia-sandbox", helper, "/bin/" + helper, "/bin/bwrap"}) {
			t.Fatalf("%v: %s %v", *programs, wrapped.Path, wrapped.Args[:6])
		}
		arguments := wrapped.Args[6:]
		if !slices.Contains(arguments, "--unshare-all") || slices.Contains(arguments, "--share-net") ||
			!slices.Equal(arguments[len(arguments)-4:], []string{"--", "/bin/sh", "-c", "true"}) {
			t.Fatalf("%v: %v", *programs, arguments)
		}
	}
	if _, err := forSystem("linux", locator{"bwrap"}).Wrap(request, policy); !errors.Is(err, ports.ErrSandboxNoNetwork) {
		t.Fatalf("the network without a helper: %v", err)
	}
	wrapped, err := forSystem("linux", locator{"bwrap"}).Wrap(request, ports.SandboxPolicy{Writable: []string{"/w"}})
	if err != nil || wrapped.Path != "/bin/bwrap" {
		t.Fatalf("network off needs no helper: %s %v", wrapped.Path, err)
	}
}

// fakeBubblewrap reports its child's pid on --info-fd, waits on
// --block-fd, then runs the program, as bubblewrap does.
const fakeBubblewrap = `#!/bin/sh
printf '{\n    "child-pid": %s,\n    "net-namespace": 4026\n}\n' "$$" >&3
exec 3>&-
head -c 2 <&4 >/dev/null
exec 4<&-
while [ "$1" != "--" ]; do shift; done
shift
exec "$@"
`

// networkRun runs the network script with fake helpers; pastaExit is the
// fake pasta's exit status.
func networkRun(t *testing.T, helper string, pastaExit string) (string, int, string) {
	t.Helper()
	folder := t.TempDir()
	marker := filepath.Join(folder, "attached")
	helpers := map[string]string{
		"bwrap":     fakeBubblewrap,
		Pasta:       "#!/bin/sh\necho \"$@\" > '" + marker + "'\nexit " + pastaExit + "\n",
		Slirp4netns: "#!/bin/sh\necho \"$@\" > '" + marker + "'\nprintf 1 >&5\nexec 5>&-\nexec sleep 30\n",
	}
	for name, script := range helpers {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(script), 0o700); err != nil { //nolint:gosec // the fake helpers must be executable
			t.Fatal(err)
		}
	}
	command := exec.Command(shellPath, "-c", networkScript, "kleia-sandbox", helper, filepath.Join(folder, helper), //nolint:gosec // the test's own fakes
		filepath.Join(folder, "bwrap"), "--unshare-all", "--", "/bin/sh", "-c", `read -r line; echo "got $line"; exit 3`)
	command.Stdin = strings.NewReader("hello\n")
	var output bytes.Buffer
	command.Stdout = &output
	err := command.Run()
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) {
		t.Fatalf("the script did not exit with a status: %v", err)
	}
	attached, _ := os.ReadFile(marker) //nolint:gosec // the test's own file
	return output.String(), exitError.ExitCode(), string(attached)
}

func TestTheNetworkScriptAttachesTheHelperBeforeTheProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no POSIX shell")
	}
	for _, helper := range []string{Pasta, Slirp4netns} {
		output, status, attached := networkRun(t, helper, "0")
		if output != "got hello\n" || status != 3 {
			t.Fatalf("%s: the program did not run with its input and status: %q %d", helper, output, status)
		}
		if !strings.Contains(attached, "--disable-host-loopback") && !strings.Contains(attached, "--no-map-gw") {
			t.Fatalf("%s attached as %q", helper, attached)
		}
	}
	if output, status, _ := networkRun(t, Pasta, "1"); status != 125 || output != "" {
		t.Fatalf("the program ran without the network: %q %d", output, status)
	}
}
