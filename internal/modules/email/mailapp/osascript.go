package mailapp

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
	"time"
)

// osascriptPath is the interpreter of the scripts of macOS.
const osascriptPath = "/usr/bin/osascript"

// DefaultTimeout bounds one run when ctx has no deadline: Mail may have to
// start, or the user to answer the permission prompt.
const DefaultTimeout = 2 * time.Minute

// maxOutput bounds what a script prints: a message with its source.
const maxOutput = 8 * maxSource

// maxStderr bounds what is kept of the interpreter's errors: their number
// only is read, never their text.
const maxStderr = 4 << 10

// OSAScript is the Bridge of macOS: it runs a JXA script with
// /usr/bin/osascript -l JavaScript <script file> <json>, the JSON as one
// element of the command line, read by the script's run(argv). The script
// file is a private temporary copy of the embedded script, removed after
// the run. Its zero value is ready to use.
type OSAScript struct {
	// path is the interpreter; osascriptPath when empty (tests only).
	path string
}

var _ Bridge = OSAScript{}

// Run implements Bridge.
func (o OSAScript) Run(ctx context.Context, s Script, in any, out any) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("mailapp: %w", err)
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	cmd, cleanup, err := o.command(ctx, s, in)
	if err != nil {
		return err
	}
	defer cleanup()
	stdout := &capped{max: maxOutput}
	stderr := &capped{max: maxStderr, quiet: true}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return fmt.Errorf("%w: %w", ErrNoAnswer, ctx.Err())
	}
	if stdout.over {
		return errors.New("mailapp: the script printed too much")
	}
	if runErr != nil || len(bytes.TrimSpace(stdout.buf.Bytes())) == 0 {
		return osaError(stderr.buf.Bytes(), runErr)
	}
	return Decode(stdout.buf.Bytes(), out)
}

// command builds the run of s with in: the interpreter, its language, the
// script's private copy and the JSON, one argument each. cleanup removes
// the copy.
func (o OSAScript) command(ctx context.Context, s Script, in any) (*exec.Cmd, func(), error) {
	src, err := Source(s)
	if err != nil {
		return nil, nil, err
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return nil, nil, fmt.Errorf("mailapp: %w", err)
	}
	if len(payload) > MaxPayload {
		return nil, nil, ErrPayloadTooLarge
	}
	f, err := os.CreateTemp("", "kleia-mailapp-*.js") // mode 0600
	if err != nil {
		return nil, nil, fmt.Errorf("mailapp: %w", err)
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	_, err = f.Write(src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("mailapp: %w", err)
	}
	path := o.path
	if path == "" {
		path = osascriptPath
	}
	// The interpreter is fixed, the script one of the embedded set, the
	// payload one argument, never interpreted by a shell.
	cmd := exec.CommandContext(ctx, path, "-l", "JavaScript", f.Name(), string(payload)) //nolint:gosec // see above
	cmd.WaitDelay = time.Second
	return cmd, cleanup, nil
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
		return ErrAutomationDenied
	case -600, -609, -10810, -10814:
		return ErrAppUnavailable
	}
	if errors.Is(runErr, exec.ErrNotFound) || errors.Is(runErr, os.ErrNotExist) {
		return fmt.Errorf("%w: %w", ErrAppUnavailable, runErr)
	}
	return fmt.Errorf("mailapp: the script failed (OSA %d)", n)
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
		return 0, errors.New("mailapp: output over its bound")
	}
	kept := append(c.buf.Bytes(), p...)
	kept = kept[len(kept)-c.max:]
	c.buf.Reset()
	c.buf.Write(kept)
	return len(p), nil
}
