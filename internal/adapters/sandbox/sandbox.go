// Package sandbox confines the scripts of the bash tool (E13-3, ADR 0054):
// ports.Sandbox with sandbox-exec on macOS and bubblewrap on Linux. Windows
// has none.
//
// Both confine the same way: the whole file system readable but the
// protected zones of Kleia (and, on macOS, the keychains), writable only in
// the allowed folders and a private temporary folder, the network cut
// unless the policy allows it.
package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// Names of the sandboxes, as the approval window and the journal show them.
const (
	SandboxExec = "sandbox-exec"
	Bubblewrap  = "bubblewrap"
)

// sandboxExecPath is macOS's own: never looked up in PATH.
const sandboxExecPath = "/usr/bin/sandbox-exec"

// New returns the sandbox of this system; on Windows, or when its program is
// missing, one that is not Available.
func New(locator ports.BinaryLocator) ports.Sandbox {
	switch runtime.GOOS {
	case "darwin":
		return &darwin{path: sandboxExecPath}
	case "linux":
		return &linux{locator: locator}
	default:
		return none{}
	}
}

type none struct{}

func (none) Name() string    { return "" }
func (none) Available() bool { return false }
func (none) Wrap(ports.ProcessRequest, ports.SandboxPolicy) (ports.ProcessRequest, error) {
	return ports.ProcessRequest{}, ports.ErrSandboxUnavailable
}

// darwin runs the program under sandbox-exec with a profile written for
// the call.
type darwin struct{ path string }

func (darwin *darwin) Name() string { return SandboxExec }

func (darwin *darwin) Available() bool {
	_, err := os.Stat(darwin.path)
	return err == nil
}

func (darwin *darwin) Wrap(request ports.ProcessRequest, policy ports.SandboxPolicy) (ports.ProcessRequest, error) {
	if _, err := os.Stat(darwin.path); err != nil {
		return ports.ProcessRequest{}, fmt.Errorf("sandbox: %w", ports.ErrSandboxUnavailable)
	}
	out := request
	out.Path = darwin.path
	out.Args = append([]string{"-p", Profile(policy), request.Path}, request.Args...)
	return out, nil
}

// Profile is the sandbox-exec profile of a policy (SBPL).
func Profile(policy ports.SandboxPolicy) string {
	var builder strings.Builder
	builder.WriteString("(version 1)\n(allow default)\n")
	if !policy.Network {
		builder.WriteString("(deny network*)\n(allow network* (remote unix-socket))\n")
	}
	builder.WriteString("(deny file-write*)\n")
	writable := append([]string{"/dev"}, policy.Writable...)
	if policy.Temp != "" {
		writable = append(writable, policy.Temp)
	}
	for _, directory := range writable {
		fmt.Fprintf(&builder, "(allow file-write* (subpath %s))\n", sbplString(directory))
	}
	for _, directory := range policy.Hidden {
		fmt.Fprintf(&builder, "(deny file-read* file-write* (subpath %s))\n", sbplString(directory))
	}
	// The keychains: neither their files nor the security daemon.
	builder.WriteString("(deny mach-lookup (global-name \"com.apple.SecurityServer\") (global-name \"com.apple.securityd\"))\n")
	if home, err := os.UserHomeDir(); err == nil {
		fmt.Fprintf(&builder, "(deny file-read* file-write* (subpath %s))\n", sbplString(filepath.Join(home, "Library", "Keychains")))
	}
	return builder.String()
}

// sbplString quotes a path for SBPL.
func sbplString(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
}

// linux runs the program under bubblewrap.
type linux struct{ locator ports.BinaryLocator }

func (linux *linux) Name() string { return Bubblewrap }

func (linux *linux) Available() bool {
	_, err := linux.locator.Locate("bwrap")
	return err == nil
}

func (linux *linux) Wrap(request ports.ProcessRequest, policy ports.SandboxPolicy) (ports.ProcessRequest, error) {
	bwrap, err := linux.locator.Locate("bwrap")
	if err != nil {
		return ports.ProcessRequest{}, fmt.Errorf("sandbox: %w: %w", ports.ErrSandboxUnavailable, err)
	}
	out := request
	out.Path = bwrap
	out.Args = append(BwrapArgs(policy, request.Dir), append([]string{"--", request.Path}, request.Args...)...)
	return out, nil
}

// BwrapArgs are bubblewrap's options for a policy.
func BwrapArgs(policy ports.SandboxPolicy, directory string) []string {
	arguments := []string{"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp",
		"--unshare-all", "--die-with-parent", "--new-session"}
	if policy.Network {
		arguments = append(arguments, "--share-net")
	}
	if policy.Temp != "" {
		arguments = append(arguments, "--bind", policy.Temp, policy.Temp)
	}
	for _, directory := range policy.Writable {
		arguments = append(arguments, "--bind", directory, directory)
	}
	for _, directory := range policy.Hidden {
		if info, err := os.Stat(directory); err == nil && info.IsDir() {
			arguments = append(arguments, "--tmpfs", directory)
		}
	}
	if run := os.Getenv("XDG_RUNTIME_DIR"); run != "" {
		arguments = append(arguments, "--tmpfs", run) // the session bus and the keyring's socket
	}
	if directory != "" {
		arguments = append(arguments, "--chdir", directory)
	}
	return arguments
}
