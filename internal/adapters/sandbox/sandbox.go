// Package sandbox confines a program Kleia runs for the model (ADR 0054,
// restated by ADR 0099): ports.Sandbox with sandbox-exec on macOS and
// bubblewrap on Linux. Windows has none.
//
// Both deny by default. The program may read the file system but Kleia's
// protected zones and the credential stores (CredentialPaths), write only
// in the allowed folders, its private temporary folder and a few devices
// (never the user's terminals), never the persistence paths
// (PersistencePaths, and on macOS GitPattern) even inside an allowed
// folder, and reach the network, DNS included, only when the policy allows
// it (on Linux through pasta or slirp4netns). Nothing else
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

// devices are the only devices a program may write: the null and random
// devices, its own terminal and its own file descriptors. The user's other
// terminals (/dev/ttys*, /dev/pty*) are denied even to reading: their
// keystrokes would be readable.
const devices = `(allow file-write* file-ioctl (literal "/dev/null") (literal "/dev/zero") ` +
	`(literal "/dev/random") (literal "/dev/urandom") (literal "/dev/tty") ` +
	`(literal "/dev/dtracehelper") (subpath "/dev/fd"))
`

// terminals are the user's terminals, other than the program's own.
const terminals = `(deny file-read* file-write* (regex #"^/dev/(ttys|pty)"))
`

// Profile is the sandbox-exec profile of a policy (SBPL). It denies
// everything, then allows only what a shell and ordinary command-line
// programs need, each allowance on its own line. In SBPL the last rule
// that matches wins: the denials come last.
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
	builder.WriteString(devices)
	writable := realPaths(append(append([]string{}, policy.Writable...), policy.Temp))
	for _, directory := range writable {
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
	writeDenials(&builder, policy, writable)
	return builder.String()
}

// writeDenials writes what the allowances above must not open: the
// persistence paths unwritable, the protected zones and the credential
// stores unreadable, the user's terminals out of reach, and none of them
// movable by renaming a folder that contains it.
func writeDenials(builder *strings.Builder, policy ports.SandboxPolicy, writable []string) {
	home := homeOf(policy)
	fmt.Fprintf(builder, "(deny file-write* (regex #\"%s\"))\n", GitPattern)
	persistent := realPaths(underHome(home, PersistencePaths))
	for _, path := range persistent {
		fmt.Fprintf(builder, "(deny file-write* (subpath %s))\n", sbplString(path))
	}
	hidden := realPaths(append(append([]string{}, policy.Hidden...), underHome(home, CredentialPaths)...))
	for _, path := range hidden {
		fmt.Fprintf(builder, "(deny file-read* file-write* (subpath %s))\n", sbplString(path))
	}
	builder.WriteString(terminals)
	for _, folder := range enclosingFolders(append(persistent, hidden...), writable) {
		fmt.Fprintf(builder, "(deny file-write* (literal %s))\n", sbplString(folder))
	}
}

// enclosingFolders are the paths and every folder between each of them
// and a writable folder that contains it, that folder included: renaming
// any of them would move the path out of its denial (macOS matches paths,
// not files). Each appears once, in order.
func enclosingFolders(paths, writable []string) []string {
	var folders []string
	seen := map[string]bool{}
	for _, path := range paths {
		for _, root := range writable {
			if !within(path, root) {
				continue
			}
			for folder := path; ; folder = filepath.Dir(folder) {
				if !seen[folder] {
					seen[folder] = true
					folders = append(folders, folder)
				}
				if folder == root || folder == filepath.Dir(folder) {
					break
				}
			}
		}
	}
	return folders
}

// within tells whether path is root or lies under it.
func within(path, root string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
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
