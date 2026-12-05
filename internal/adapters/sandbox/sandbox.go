// Package sandbox confines a program Kleia runs for the model (ADR 0054,
// restated by ADR 0099): ports.Sandbox with sandbox-exec on macOS and
// bubblewrap on Linux. Windows has none.
//
// Both deny by default. The program may read the file system but Kleia's
// protected zones (and, on macOS, the keychains), write only in the
// allowed folders, its private temporary folder and the devices, and reach
// the network, DNS included, only when the policy allows it. Nothing else
// the system offers a process (LaunchServices, Apple Events, the
// preferences daemon, the Docker socket, the session bus, launchd's submit
// and bootstrap) is reachable. On macOS launchd still answers queries
// through the process's bootstrap port, which no profile rule controls:
// `launchctl print` lists the user's services, an information leak with no
// effect.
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
	return forSystem(runtime.GOOS, locator)
}

func forSystem(system string, locator ports.BinaryLocator) ports.Sandbox {
	switch system {
	case "darwin":
		return &darwin{path: sandboxExecPath}
	case "linux":
		return &linux{locator: locator}
	default:
		return none{}
	}
}

// none is the sandbox of a system that has none.
type none struct{}

func (none) Name() string    { return "" }
func (none) Available() bool { return false }
func (none) Wrap(ports.ProcessRequest, ports.SandboxPolicy) (ports.ProcessRequest, error) {
	return ports.ProcessRequest{}, fmt.Errorf("sandbox: %w", ports.ErrSandboxUnavailable)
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
	if !darwin.Available() {
		return ports.ProcessRequest{}, fmt.Errorf("sandbox: %w", ports.ErrSandboxUnavailable)
	}
	wrapped := request
	wrapped.Path = darwin.path
	wrapped.Args = append([]string{"-p", Profile(policy), request.Path}, request.Args...)
	return wrapped, nil
}

// libraryServices are the mach services the system's own libraries look up
// for any program, allowed with the network on or off: the user and group
// database (getpwuid, getgrgid, `id`, `whoami`, `~`), read only. Host
// names are not resolved through them.
var libraryServices = []string{
	"com.apple.system.opendirectoryd.libinfo",
	"com.apple.system.opendirectoryd.membership",
}

// networkServices are the mach services a program needs to use the
// network, allowed only with it: the resolver (DNS) and certificate trust
// evaluation (TLS). Without the network they would be a way out: the
// resolver sends any name to a DNS server, trust evaluation fetches the
// URLs a certificate names.
var networkServices = []string{
	"com.apple.dnssd.service",
	"com.apple.trustd",
	"com.apple.trustd.agent",
	"com.apple.TrustEvaluationAgent",
}

// resolverSocket is mDNSResponder's legacy socket, the resolver's other
// door, allowed only with the network.
const resolverSocket = "/private/var/run/mDNSResponder"

// Profile is the sandbox-exec profile of a policy (SBPL). It denies
// everything, then allows only what a shell and ordinary command-line
// programs need, each allowance on its own line. In SBPL the last rule
// that matches wins: the denials of the protected zones come last.
func Profile(policy ports.SandboxPolicy) string {
	var builder strings.Builder
	builder.WriteString("(version 1)\n(deny default)\n")
	// Run programs, and manage the processes it started itself.
	builder.WriteString("(allow process-fork)\n(allow process-exec)\n")
	builder.WriteString("(allow signal (target same-sandbox))\n(allow process-info* (target same-sandbox))\n")
	// Read the file system; the protected zones are denied below.
	builder.WriteString("(allow file-read*)\n")
	// Read the system's settings (hardware, kernel version, limits).
	builder.WriteString("(allow sysctl-read)\n")
	// The devices: /dev/null, the terminal, /dev/fd.
	builder.WriteString("(allow file-write* file-ioctl (subpath \"/dev\"))\n")
	for _, directory := range realPaths(append(append([]string{}, policy.Writable...), policy.Temp)) {
		fmt.Fprintf(&builder, "(allow file-write* (subpath %s))\n", sbplString(directory))
	}
	writeMachLookups(&builder, libraryServices)
	// Unix sockets only in the private temporary folder: the Docker
	// socket, launchd's and every daemon's are elsewhere.
	for _, directory := range realPaths([]string{policy.Temp}) {
		fmt.Fprintf(&builder, "(allow network-outbound (remote unix-socket (subpath %s)))\n", sbplString(directory))
		fmt.Fprintf(&builder, "(allow network-bind network-inbound (local unix-socket (subpath %s)))\n", sbplString(directory))
	}
	if policy.Network {
		builder.WriteString("(allow network-outbound (remote ip))\n")
		fmt.Fprintf(&builder, "(allow network-outbound (remote unix-socket (path-literal %s)))\n", sbplString(resolverSocket))
		writeMachLookups(&builder, networkServices)
	}
	hidden := append([]string{}, policy.Hidden...)
	if home, err := os.UserHomeDir(); err == nil {
		hidden = append(hidden, filepath.Join(home, "Library", "Keychains"))
	}
	for _, path := range realPaths(hidden) {
		fmt.Fprintf(&builder, "(deny file-read* file-write* (subpath %s))\n", sbplString(path))
	}
	return builder.String()
}

func writeMachLookups(builder *strings.Builder, services []string) {
	builder.WriteString("(allow mach-lookup")
	for _, service := range services {
		fmt.Fprintf(builder, " (global-name %s)", sbplString(service))
	}
	builder.WriteString(")\n")
}

// realPaths are the paths, each also under its real name when a symlink
// leads to it (/var is /private/var, /tmp is /private/tmp): the sandbox
// matches the real one. Empty paths are dropped.
func realPaths(paths []string) []string {
	var named []string
	for _, path := range paths {
		if path == "" {
			continue
		}
		named = append(named, path)
		if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved != path {
			named = append(named, resolved)
		}
	}
	return named
}

// sbplString quotes a string for SBPL.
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
	bubblewrap, err := linux.locator.Locate("bwrap")
	if err != nil {
		return ports.ProcessRequest{}, fmt.Errorf("sandbox: %w: %w", ports.ErrSandboxUnavailable, err)
	}
	wrapped := request
	wrapped.Path = bubblewrap
	wrapped.Args = append(BwrapArgs(policy, request.Dir), append([]string{"--", request.Path}, request.Args...)...)
	return wrapped, nil
}

// BwrapArgs are bubblewrap's options for a policy. The order matters:
// a later mount covers an earlier one, so the empty file systems come
// first, then the writable folders, then the protected zones over them.
func BwrapArgs(policy ports.SandboxPolicy, directory string) []string {
	arguments := []string{
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--unshare-all", "--die-with-parent", "--new-session",
		"--tmpfs", "/tmp",
		// The daemons' sockets: Docker's, the session bus, the keyring's.
		"--tmpfs", "/run",
	}
	if info, err := os.Lstat("/var/run"); err == nil && info.IsDir() {
		arguments = append(arguments, "--tmpfs", "/var/run") // a symlink to /run is covered already
	}
	if runtimeDirectory := os.Getenv("XDG_RUNTIME_DIR"); runtimeDirectory != "" && !strings.HasPrefix(runtimeDirectory, "/run/") {
		arguments = append(arguments, "--tmpfs", runtimeDirectory)
	}
	if policy.Network {
		arguments = append(arguments, "--share-net")
		// The resolver's configuration often lives under /run
		// (systemd-resolved): give it back, read only.
		if resolved, err := filepath.EvalSymlinks("/etc/resolv.conf"); err == nil && resolved != "/etc/resolv.conf" {
			arguments = append(arguments, "--ro-bind-try", resolved, resolved)
		}
	}
	if policy.Temp != "" {
		arguments = append(arguments, "--bind", policy.Temp, policy.Temp)
	}
	for _, writable := range policy.Writable {
		arguments = append(arguments, "--bind", writable, writable)
	}
	for _, hidden := range policy.Hidden {
		info, err := os.Stat(hidden)
		switch {
		case err != nil:
		case info.IsDir():
			arguments = append(arguments, "--tmpfs", hidden)
		default:
			arguments = append(arguments, "--ro-bind", "/dev/null", hidden)
		}
	}
	if directory != "" {
		arguments = append(arguments, "--chdir", directory)
	}
	return arguments
}
