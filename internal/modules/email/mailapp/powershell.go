package mailapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// powershellRel is where Windows installs Windows PowerShell, under its
// own directory.
const powershellRel = `System32\WindowsPowerShell\v1.0\powershell.exe`

// PowerShell is the Bridge of Windows: it runs a script of classic Outlook
// with powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass
// -File <script file>, the JSON on its standard input, read by the script
// as data. The interpreter is the one of the Windows directory, its
// absolute path asked of the system, never searched in PATH; no shell runs
// it, and no console window is shown. The script file is a private
// temporary copy of the embedded script, removed after the run. Its zero
// value is ready to use.
type PowerShell struct {
	// path is the interpreter; the system's when empty (tests only).
	path string
}

var _ Bridge = PowerShell{}

// Run implements Bridge.
func (p PowerShell) Run(ctx context.Context, s Script, in any, out any) error {
	return run(ctx, func(ctx context.Context) (*exec.Cmd, func(), error) { return p.command(ctx, s, in) }, psError, out)
}

// command builds the run of s with in: the interpreter, its options and the
// script's private copy as arguments, the JSON on its standard input.
// cleanup removes the copy.
func (p PowerShell) command(ctx context.Context, s Script, in any) (*exec.Cmd, func(), error) {
	path := p.path
	if path == "" {
		root, err := systemRoot()
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrAppUnavailable, err)
		}
		if path, err = powershellPath(root); err != nil {
			return nil, nil, err
		}
	}
	src, payload, err := prepare(s, in)
	if err != nil {
		return nil, nil, err
	}
	// -File needs the .ps1 extension.
	file, cleanup, err := privateCopy(src, "kleia-mailapp-*.ps1")
	if err != nil {
		return nil, nil, err
	}
	// The interpreter is fixed, the script one of the embedded set, the
	// payload on stdin, never interpreted by a shell.
	cmd := exec.CommandContext(ctx, path, //nolint:gosec // see above
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", file)
	cmd.Stdin = bytes.NewReader(payload)
	cmd.WaitDelay = time.Second
	hideWindow(cmd)
	return cmd, cleanup, nil
}

// windowsDirRe is a Windows directory as the system gives it: a drive and
// an absolute path, nothing a path could be tricked with.
var windowsDirRe = regexp.MustCompile(`^[A-Za-z]:\\[^"<>|?*\x00-\x1f/]*$`)

// powershellPath is powershell.exe under the Windows directory root; a root
// that is not an absolute local path, or climbs with "..", is refused.
func powershellPath(root string) (string, error) {
	root = strings.TrimRight(root, `\`)
	if !windowsDirRe.MatchString(root+`\`) || strings.Contains(root, `..`) {
		return "", fmt.Errorf("%w: unexpected Windows directory", ErrAppUnavailable)
	}
	return root + `\` + powershellRel, nil
}

// psError classifies a run that printed no answer: PowerShell missing, or
// its exit code only, never its text.
func psError(_ []byte, runErr error) error {
	if errors.Is(runErr, exec.ErrNotFound) || errors.Is(runErr, os.ErrNotExist) {
		return fmt.Errorf("%w: %w", ErrAppUnavailable, runErr)
	}
	var exit *exec.ExitError
	if errors.As(runErr, &exit) {
		return fmt.Errorf("mailapp: the script failed (PowerShell exit %d)", exit.ExitCode())
	}
	return errors.New("mailapp: the script printed no answer")
}
