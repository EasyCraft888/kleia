package whispercpp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/adapters/procsup"
)

// stopGrace is how long a process asked to stop has before it is killed.
const stopGrace = 3 * time.Second

// errExit is a process that ended with a failure status.
var errExit = errors.New("whispercpp: the process failed")

// lineWriter hands every line written to it to a function, and keeps the
// last bytes, to explain a failure.
type lineWriter struct {
	mu   sync.Mutex
	line []byte
	tail []byte
	on   func(string)
}

const tailSize = 2048

func (w *lineWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tail = append(w.tail, b...)
	if len(w.tail) > tailSize {
		w.tail = w.tail[len(w.tail)-tailSize:]
	}
	for _, c := range b {
		if c != '\n' && c != '\r' {
			w.line = append(w.line, c)
			continue
		}
		if len(w.line) > 0 && w.on != nil {
			w.on(string(w.line))
		}
		w.line = w.line[:0]
	}
	return len(b), nil
}

func (w *lineWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(bytes.TrimSpace(w.tail))
}

// baseEnv is what a process inherits: nothing of Kleia's environment but
// what it needs to run.
func baseEnv() []string {
	var env []string
	for _, k := range []string{"PATH", "HOME", "USERPROFILE", "SystemRoot", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// run starts exe, waits for it, and kills it (with its supervisor) when ctx
// ends. Every line it writes on stderr goes to onLine. A start failure is
// returned as is; a failure status is errExit with the end of its output; a
// cancelled ctx returns the context's error once the process is gone.
func (t *Transcriber) run(ctx context.Context, exe string, args []string, onLine func(string)) error {
	out := &lineWriter{}
	errw := &lineWriter{on: onLine}
	cmd := procsup.Command(exe, args, append(baseEnv(), t.opts.Env...), t.opts.Supervisor)
	cmd.Stdout, cmd.Stderr = out, errw
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("whispercpp: starting %s: %w", exe, err)
	}
	cleanup, err := procsup.Attach(cmd)
	if err != nil {
		procsup.Kill(cmd)
		_ = cmd.Wait()
		return fmt.Errorf("whispercpp: %w", err)
	}
	defer cleanup()
	var waitErr error
	done := make(chan struct{})
	go func() {
		waitErr = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
		if waitErr != nil {
			return fmt.Errorf("%w: %v: %s", errExit, waitErr, errw.String()) //nolint:errorlint // the exit status is text for the log; errExit is the cause
		}
		return nil
	case <-ctx.Done():
		procsup.Terminate(cmd)
		select {
		case <-done:
		case <-time.After(stopGrace):
			procsup.Kill(cmd)
			<-done
		}
		return fmt.Errorf("whispercpp: %w", ctx.Err())
	}
}
