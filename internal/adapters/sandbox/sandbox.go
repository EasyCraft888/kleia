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

func (d *darwin) Name() string { return SandboxExec }

func (d *darwin) Available() bool {
	_, err := os.Stat(d.path)
	return err == nil
}

func (d *darwin) Wrap(req ports.ProcessRequest, p ports.SandboxPolicy) (ports.ProcessRequest, error) {
	if _, err := os.Stat(d.path); err != nil {
		return ports.ProcessRequest{}, fmt.Errorf("sandbox: %w", ports.ErrSandboxUnavailable)
	}
	out := req
	out.Path = d.path
	out.Args = append([]string{"-p", Profile(p), req.Path}, req.Args...)
	return out, nil
}

// Profile is the sandbox-exec profile of a policy (SBPL).
func Profile(p ports.SandboxPolicy) string {
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n")
	if !p.Network {
		b.WriteString("(deny network*)\n(allow network* (remote unix-socket))\n")
	}
	b.WriteString("(deny file-write*)\n")
	writable := append([]string{"/dev"}, p.Writable...)
	if p.Temp != "" {
		writable = append(writable, p.Temp)
	}
	for _, dir := range writable {
		fmt.Fprintf(&b, "(allow file-write* (subpath %s))\n", sbplString(dir))
	}
	for _, dir := range p.Hidden {
		fmt.Fprintf(&b, "(deny file-read* file-write* (subpath %s))\n", sbplString(dir))
	}
	// The keychains: neither their files nor the security daemon.
	b.WriteString("(deny mach-lookup (global-name \"com.apple.SecurityServer\") (global-name \"com.apple.securityd\"))\n")
	if home, err := os.UserHomeDir(); err == nil {
		fmt.Fprintf(&b, "(deny file-read* file-write* (subpath %s))\n", sbplString(filepath.Join(home, "Library", "Keychains")))
	}
	return b.String()
}

// sbplString quotes a path for SBPL.
func sbplString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// linux runs the program under bubblewrap.
type linux struct{ locator ports.BinaryLocator }

func (l *linux) Name() string { return Bubblewrap }

func (l *linux) Available() bool {
	_, err := l.locator.Locate("bwrap")
	return err == nil
}

func (l *linux) Wrap(req ports.ProcessRequest, p ports.SandboxPolicy) (ports.ProcessRequest, error) {
	bwrap, err := l.locator.Locate("bwrap")
	if err != nil {
		return ports.ProcessRequest{}, fmt.Errorf("sandbox: %w: %w", ports.ErrSandboxUnavailable, err)
	}
	out := req
	out.Path = bwrap
	out.Args = append(BwrapArgs(p, req.Dir), append([]string{"--", req.Path}, req.Args...)...)
	return out, nil
}

// BwrapArgs are bubblewrap's options for a policy.
func BwrapArgs(p ports.SandboxPolicy, dir string) []string {
	args := []string{"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp",
		"--unshare-all", "--die-with-parent", "--new-session"}
	if p.Network {
		args = append(args, "--share-net")
	}
	if p.Temp != "" {
		args = append(args, "--bind", p.Temp, p.Temp)
	}
	for _, d := range p.Writable {
		args = append(args, "--bind", d, d)
	}
	for _, d := range p.Hidden {
		if info, err := os.Stat(d); err == nil && info.IsDir() {
			args = append(args, "--tmpfs", d)
		}
	}
	if run := os.Getenv("XDG_RUNTIME_DIR"); run != "" {
		args = append(args, "--tmpfs", run) // the session bus and the keyring's socket
	}
	if dir != "" {
		args = append(args, "--chdir", dir)
	}
	return args
}
