// Package sandbox starts a local model server in a process that cannot open
// a connection of its own (ADR 0041). The profile and the checks are pure
// and built on every OS; only Start is platform-specific: macOS (Seatbelt)
// is the one sandbox, elsewhere Start refuses and spawns nothing.
package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// socketName is the unix socket the process listens on, in the scratch
// directory.
const socketName = "listen.sock"

// Sandbox implements ports.Sandbox.
type Sandbox struct {
	protected []string
}

var _ ports.Sandbox = (*Sandbox)(nil)

// New returns a Sandbox that refuses a model lying in one of the protected
// zones. An empty list fails closed: Start is refused.
func New(protected []string) *Sandbox {
	return &Sandbox{protected: protected}
}

// quote renders a path as a Seatbelt string literal.
func quote(p string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(p) + `"`
}

// Profile returns the Seatbelt profile for spec: everything is denied, then
// the executable and the weights are readable as literal paths, the OS
// loader paths are readable, and the scratch directory is the only place to
// write. The only network rule binds a unix socket inside the scratch directory;
// there is no GPU or Mach-service rule.
func Profile(spec ports.SandboxSpec) string {
	var b strings.Builder
	b.WriteString("(version 1)\n")
	b.WriteString("(deny default)\n")
	b.WriteString("(allow process-exec (literal " + quote(spec.Executable) + "))\n")
	b.WriteString("(allow process-fork)\n")
	b.WriteString("(allow signal (target self))\n")
	b.WriteString("(allow sysctl-read)\n")
	b.WriteString("(allow file-read-metadata)\n")
	b.WriteString("(allow file-map-executable)\n")
	// The root itself, as a literal: dyld cannot start without it.
	b.WriteString("(allow file-read* (literal \"/\"))\n")
	b.WriteString("(allow file-read*\n")
	b.WriteString("  (literal " + quote(spec.Executable) + ")\n")
	b.WriteString("  (literal " + quote(spec.ModelPath) + ")\n")
	b.WriteString("  (subpath \"/usr/lib\")\n")
	b.WriteString("  (subpath \"/System\")\n")
	b.WriteString("  (literal \"/dev/null\")\n")
	b.WriteString("  (literal \"/dev/urandom\"))\n")
	b.WriteString("(allow file-write* (subpath " + quote(spec.ScratchDir) + "))\n")
	// The one network rule: the server must bind its unix socket in the
	// scratch directory. No TCP/IP, no outbound, no inbound.
	b.WriteString("(allow network-bind (local unix-socket (subpath " + quote(spec.ScratchDir) + ")))\n")
	return b.String()
}

// Args returns the arguments of the program: the caller's, then the ones
// Kleia sets. The last value of a flag wins, so the caller cannot change
// where the process listens or what it loads.
func Args(spec ports.SandboxSpec) []string {
	var args []string
	for i := 0; i < len(spec.Args); i++ {
		switch spec.Args[i] {
		case "--host", "--model", "-ngl":
			i++ // the flag and its value
		case "--offline":
		default:
			args = append(args, spec.Args[i])
		}
	}
	return append(args,
		"--model", spec.ModelPath,
		"--host", filepath.Join(spec.ScratchDir, socketName),
		"--offline",
		"-ngl", "0",
	)
}

// Check refuses a spec before anything is spawned.
func Check(spec ports.SandboxSpec, protected []string) error {
	if len(protected) == 0 {
		return unavailable()
	}
	if info, err := os.Stat(spec.Executable); err != nil || !info.Mode().IsRegular() {
		return coded(errcode.SandboxExecutableMissing)
	}
	if info, err := os.Stat(spec.ModelPath); err != nil || !info.Mode().IsRegular() {
		return coded(errcode.SandboxModelMissing)
	}
	if _, err := fsguard.CheckProtected(spec.ModelPath, protected); err != nil {
		return errcode.Wrap(errcode.SandboxModelProtected, fmt.Errorf("sandbox: %w", err))
	}
	return nil
}

// coded is a refusal that is an error code, not a wrapped cause.
func coded(code errcode.Code, params ...string) error {
	return errcode.New(code, params...) //nolint:wrapcheck // the code is the error
}

// unavailable is the refusal of an OS without a sandbox.
func unavailable() error {
	return coded(errcode.SandboxUnavailable, "os", runtime.GOOS)
}
