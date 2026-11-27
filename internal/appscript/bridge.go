package appscript

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Interpreter is what runs the scripts of a Bridge.
type Interpreter string

// Interpreters.
const (
	// JXA runs a script with /usr/bin/osascript -l JavaScript <script
	// file> <json>, the JSON one element of the command line, read by the
	// script's run(argv) (macOS).
	JXA Interpreter = "jxa"
	// PowerShell runs a script with powershell.exe -NoProfile
	// -NonInteractive -ExecutionPolicy Bypass -File <script file>, the
	// JSON on its standard input, read by the script as data (Windows).
	// The interpreter is the one of the Windows directory, its absolute
	// path asked of the system, never searched in PATH; no shell runs it,
	// and no console window is shown.
	PowerShell Interpreter = "powershell"
)

// DefaultTimeout bounds one run when ctx has no deadline: the app may have
// to start, or the user to answer the permission prompt.
const DefaultTimeout = 2 * time.Minute

// DefaultMaxOutput bounds what a script prints when the Bridge sets no
// bound.
const DefaultMaxOutput = 32 << 20

// maxStderr bounds what is kept of the interpreter's errors: their number
// only is read, never their text.
const maxStderr = 4 << 10

// osascriptPath is the interpreter of the scripts of macOS.
const osascriptPath = "/usr/bin/osascript"

// powershellRel is where Windows installs Windows PowerShell, under its
// own directory.
const powershellRel = `System32\WindowsPowerShell\v1.0\powershell.exe`

// Bridge runs the scripts of one app: in is marshalled to JSON, the
// script's only input, and its data decoded into out (nil to discard it).
// The script file is a private temporary copy of the embedded script,
// removed after the run. A code is an *Error; ErrNoAnswer when the app did
// not answer before ctx was done, ErrPayloadTooLarge for an argument over
// MaxPayload.
type Bridge struct {
	Scripts     Scripts
	Interpreter Interpreter
	// MaxOutput bounds what a script prints; DefaultMaxOutput when 0.
	MaxOutput int
	// Path is the interpreter; the system's when empty (tests only).
	Path string
}

// Run runs the script of that name with in, and decodes its data into out.
func (b Bridge) Run(ctx context.Context, script string, in any, out any) error {
	switch b.Interpreter {
	case JXA:
		return b.run(ctx, func(ctx context.Context) (*exec.Cmd, func(), error) { return b.osaCommand(ctx, script, in) }, osaError, out)
	case PowerShell:
		return b.run(ctx, func(ctx context.Context) (*exec.Cmd, func(), error) { return b.psCommand(ctx, script, in) }, psError, out)
	}
	return fmt.Errorf("appscript: no interpreter %q", b.Interpreter)
}

// osaCommand builds the run of a script with in: the interpreter, its
// language, the script's private copy and the JSON, one argument each.
// cleanup removes the copy.
func (b Bridge) osaCommand(ctx context.Context, script string, in any) (*exec.Cmd, func(), error) {
	src, payload, err := b.prepare(script, in)
	if err != nil {
		return nil, nil, err
	}
	file, cleanup, err := privateCopy(src, "kleia-appscript-*.js")
	if err != nil {
		return nil, nil, err
	}
	path := b.Path
	if path == "" {
		path = osascriptPath
	}
	// The interpreter is fixed, the script one of the embedded set, the
	// payload one argument, never interpreted by a shell.
	cmd := exec.CommandContext(ctx, path, "-l", "JavaScript", file, string(payload)) //nolint:gosec // see above
	cmd.WaitDelay = time.Second
	return cmd, cleanup, nil
}

// psCommand builds the run of a script with in: the interpreter, its
// options and the script's private copy as arguments, the JSON on its
// standard input. cleanup removes the copy.
func (b Bridge) psCommand(ctx context.Context, script string, in any) (*exec.Cmd, func(), error) {
	path := b.Path
	if path == "" {
		root, err := systemRoot()
		if err != nil {
			return nil, nil, &Error{Code: CodeAppUnavailable, Err: err}
		}
		if path, err = powershellPath(root); err != nil {
			return nil, nil, err
		}
	}
	src, payload, err := b.prepare(script, in)
	if err != nil {
		return nil, nil, err
	}
	// -File needs the .ps1 extension.
	file, cleanup, err := privateCopy(src, "kleia-appscript-*.ps1")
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

// run runs the command build makes, bounded by ctx or else DefaultTimeout,
// and decodes what it printed into out; a run that printed nothing, or
// failed, is classified by failure, from the interpreter's errors.
func (b Bridge) run(ctx context.Context, build func(context.Context) (*exec.Cmd, func(), error), failure func(stderr []byte, runErr error) error, out any) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("appscript: %w", err)
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	cmd, cleanup, err := build(ctx)
	if err != nil {
		return err
	}
	defer cleanup()
	limit := b.MaxOutput
	if limit <= 0 {
		limit = DefaultMaxOutput
	}
	stdout := &capped{max: limit}
	stderr := &capped{max: maxStderr, quiet: true}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return fmt.Errorf("%w: %w", ErrNoAnswer, ctx.Err())
	}
	if stdout.over {
		return errors.New("appscript: the script printed too much")
	}
	if runErr != nil || len(bytes.TrimSpace(stdout.buf.Bytes())) == 0 {
		return failure(stderr.buf.Bytes(), runErr)
	}
	return Decode(stdout.buf.Bytes(), out)
}

// prepare is the text of the script and in as JSON, no larger than
// MaxPayload.
func (b Bridge) prepare(script string, in any) ([]byte, []byte, error) {
	src, err := b.Scripts.Source(script)
	if err != nil {
		return nil, nil, err
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return nil, nil, fmt.Errorf("appscript: %w", err)
	}
	if len(payload) > MaxPayload {
		return nil, nil, ErrPayloadTooLarge
	}
	return src, payload, nil
}

// privateCopy writes src to a new temporary file of the pattern, mode
// 0600, and returns its path; cleanup removes it.
func privateCopy(src []byte, pattern string) (string, func(), error) {
	f, err := os.CreateTemp("", pattern) // mode 0600
	if err != nil {
		return "", nil, fmt.Errorf("appscript: %w", err)
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	_, err = f.Write(src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("appscript: %w", err)
	}
	return f.Name(), cleanup, nil
}

// osaNumberRe is the error number osascript ends its message with.
var osaNumberRe = regexp.MustCompile(`\((-?\d{1,6})\)\s*$`)

// osaError classifies a run that printed no answer, from the error number
// of the interpreter only: the script could not even catch it.
func osaError(stderr []byte, runErr error) error {
	n := 0
	if m := osaNumberRe.FindSubmatch(bytes.TrimSpace(stderr)); m != nil {
		n, _ = strconv.Atoi(string(m[1]))
	}
	switch n {
	case -1743:
		return &Error{Code: CodeAutomationDenied}
	case -600, -609, -10810, -10814:
		return &Error{Code: CodeAppUnavailable}
	}
	if errors.Is(runErr, exec.ErrNotFound) || errors.Is(runErr, os.ErrNotExist) {
		return &Error{Code: CodeAppUnavailable, Err: runErr}
	}
	return fmt.Errorf("appscript: the script failed (OSA %d)", n)
}

// windowsDirRe is a Windows directory as the system gives it: a drive and
// an absolute path, nothing a path could be tricked with.
var windowsDirRe = regexp.MustCompile(`^[A-Za-z]:\\[^"<>|?*\x00-\x1f/]*$`)

// powershellPath is powershell.exe under the Windows directory root; a root
// that is not an absolute local path, or climbs with "..", is refused.
func powershellPath(root string) (string, error) {
	root = strings.TrimRight(root, `\`)
	if !windowsDirRe.MatchString(root+`\`) || strings.Contains(root, `..`) {
		return "", &Error{Code: CodeAppUnavailable, Err: errors.New("unexpected Windows directory")}
	}
	return root + `\` + powershellRel, nil
}

// psError classifies a run that printed no answer: PowerShell missing, or
// its exit code only, never its text.
func psError(_ []byte, runErr error) error {
	if errors.Is(runErr, exec.ErrNotFound) || errors.Is(runErr, os.ErrNotExist) {
		return &Error{Code: CodeAppUnavailable, Err: runErr}
	}
	var exit *exec.ExitError
	if errors.As(runErr, &exit) {
		return fmt.Errorf("appscript: the script failed (PowerShell exit %d)", exit.ExitCode())
	}
	return errors.New("appscript: the script printed no answer")
}

// capped keeps at most max bytes; beyond, it fails the write, or, when
// quiet, keeps the last max bytes (where osascript puts the error number).
type capped struct {
	buf   bytes.Buffer
	max   int
	over  bool
	quiet bool
}

func (c *capped) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) <= c.max {
		c.buf.Write(p) // a bytes.Buffer write never fails
		return len(p), nil
	}
	c.over = true
	if !c.quiet {
		return 0, errors.New("appscript: output over its bound")
	}
	kept := append(c.buf.Bytes(), p...)
	kept = kept[len(kept)-c.max:]
	c.buf.Reset()
	c.buf.Write(kept)
	return len(p), nil
}
