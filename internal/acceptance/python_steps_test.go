package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Python steps (E13-14): python.run built as cmd/assistant builds it
// (pythonTool, the seam), on the real embedded CPython-WASI, registered
// through the real security core with the module's default levels. Each
// call is a real session turn whose model is scripted (llmtest): the model
// calls python.run with the scenario's script, then answers. Every
// confirmation is refused and recorded, so a call that asks fails.
type pythonWorld struct {
	rig      pythonRig
	host     string            // a folder of this computer, outside any mount
	files    map[string]string // name of a host file → its path
	listener net.Listener
	accepted atomic.Int32

	script   string // the script the model ran, expanded
	approver *commandtest.Approver
	journal  *commandtest.Journal

	mu       sync.Mutex
	started  chan struct{} // closed when python.run starts
	finished []agent.ToolCallFinished
	tainted  bool
}

const pythonConversation = ports.ConversationID("c-python")

// pythonRunName is the tool the model calls.
const pythonRunName = "python.run"

func newPythonWorld() (*pythonWorld, error) {
	dir, err := os.MkdirTemp("", "kleia-python-")
	if err != nil {
		return nil, err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil, err
	}
	return &pythonWorld{host: dir, files: map[string]string{}}, nil
}

func (w *pythonWorld) close() {
	if w.listener != nil {
		_ = w.listener.Close()
	}
	_ = os.RemoveAll(w.host)
}

// hostToken is a value of this computer a script names: ${host:<file>} is
// the path of a host file, ${listener.port} the port of the host server.
var hostToken = regexp.MustCompile(`\$\{(host:[\w.\-]+|listener\.port)\}`)

func (w *pythonWorld) expand(script string) (string, error) {
	var missing error
	out := hostToken.ReplaceAllStringFunc(script, func(m string) string {
		name := hostToken.FindStringSubmatch(m)[1]
		if name == "listener.port" {
			if w.listener == nil {
				missing = errors.New("the script names the server of this computer, which does not listen")
				return m
			}
			return strconv.Itoa(w.listener.Addr().(*net.TCPAddr).Port)
		}
		path, ok := w.files[strings.TrimPrefix(name, "host:")]
		if !ok {
			missing = fmt.Errorf("the script names %s, which is no file of this computer", name)
			return m
		}
		return filepath.ToSlash(path)
	})
	return out, missing
}

// manager builds the tools and the session of one call.
func (w *pythonWorld) manager(script string) (*session.Manager, error) {
	handlers, defaults, err := pythonTool(w.rig)
	if err != nil {
		return nil, err
	}
	rules, err := policy.WithDefaults(nil, defaults...)
	if err != nil {
		return nil, err
	}
	w.approver = &commandtest.Approver{Log: &commandtest.Log{}, Decide: func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictRejected}, nil
	}}
	w.journal = &commandtest.Journal{Log: &commandtest.Log{}}
	core, err := command.NewCore(command.Deps{Policy: rules, Approver: w.approver, Journal: w.journal})
	if err != nil {
		return nil, err
	}
	tools := registry.New()
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			return nil, err
		}
		if err := tools.Register(cmd); err != nil {
			return nil, err
		}
	}
	store := memstore.New()
	if err := store.Save(context.Background(), ports.Conversation{ID: pythonConversation}); err != nil {
		return nil, err
	}
	w.script = script
	args, err := json.Marshal(map[string]string{"script": script})
	if err != nil {
		return nil, err
	}
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("p1", pythonRunName, string(args))), llmtest.Text("Done."))
	w.mu.Lock()
	w.finished, w.tainted, w.started = nil, false, make(chan struct{})
	started := w.started
	w.mu.Unlock()
	var once sync.Once
	m, err := session.New(session.Deps{
		Store: store, Models: fixedModels{llm: llm}, Tools: tools, System: "You are Kleia.",
		Sink: func(_ ports.ConversationID, e agent.Event) {
			w.mu.Lock()
			defer w.mu.Unlock()
			switch e := e.(type) {
			case agent.ToolCallStarted:
				if e.Call.Name == pythonRunName {
					once.Do(func() { close(started) })
				}
			case agent.ToolCallFinished:
				w.finished = append(w.finished, e)
			case agent.Contaminated:
				w.tainted = true
			}
		},
		Changed: func(ports.ConversationID) {},
	})
	if err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}
	return m, nil
}

// run sends one message whose model runs this script, then answers.
func (w *pythonWorld) run(script string) error {
	script, err := w.expand(script)
	if err != nil {
		return err
	}
	m, err := w.manager(script)
	if err != nil {
		return err
	}
	done, err := m.Start(context.Background(), pythonConversation, "Go.")
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}
	select {
	case err := <-done:
		return err
	case <-time.After(2 * settleLimit):
		m.Cancel(pythonConversation)
		return errors.New("the turn never ended")
	}
}

// stopWhileRunning sends the message, waits for python.run to run the
// script for a moment, then the user stops the conversation.
func (w *pythonWorld) stopWhileRunning(script string) error {
	script, err := w.expand(script)
	if err != nil {
		return err
	}
	m, err := w.manager(script)
	if err != nil {
		return err
	}
	done, err := m.Start(context.Background(), pythonConversation, "Go.")
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}
	w.mu.Lock()
	started := w.started
	w.mu.Unlock()
	select {
	case <-started:
	case err := <-done:
		return fmt.Errorf("the turn ended before python.run started: %w", err)
	case <-time.After(settleLimit):
		m.Cancel(pythonConversation)
		return errors.New("python.run never started")
	}
	// The script is running: let the guest enter its loop, then stop.
	time.Sleep(500 * time.Millisecond)
	m.Cancel(pythonConversation)
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	case <-time.After(settleLimit):
		return errors.New("the turn did not stop after the user stopped it")
	}
}

func (w *pythonWorld) last() (agent.ToolCallFinished, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	calls := w.finished
	if len(calls) != 1 {
		return agent.ToolCallFinished{}, fmt.Errorf("%d tool calls finished, want 1", len(calls))
	}
	if calls[0].Name != pythonRunName {
		return agent.ToolCallFinished{}, fmt.Errorf("the tool %s finished, want %s", calls[0].Name, pythonRunName)
	}
	return calls[0], nil
}

func (w *pythonWorld) endsWith(status, code string) (agent.ToolCallFinished, error) {
	f, err := w.last()
	if err != nil {
		return f, err
	}
	if string(f.Status) != status {
		return f, fmt.Errorf("python.run ended with %s (%s), want %s", f.Status, f.Result, status)
	}
	if code != "" && (f.Error == nil || string(f.Error.Code) != code) {
		return f, fmt.Errorf("python.run failed with the code %s (%s), want %s", errText(f.Error), f.Result, code)
	}
	return f, nil
}

func (w *pythonWorld) entry() (ports.JournalEntry, error) {
	if w.journal == nil {
		return ports.JournalEntry{}, errors.New("nothing ran")
	}
	var found []ports.JournalEntry
	for _, e := range w.journal.Entries() {
		if e.Tool == pythonRunName {
			found = append(found, e)
		}
	}
	if len(found) != 1 {
		return ports.JournalEntry{}, fmt.Errorf("the journal holds %d calls to python.run, want 1", len(found))
	}
	return found[0], nil
}

// discardedNotice is a line of the result that tells the model the files of
// the script were discarded.
var discardedNotice = regexp.MustCompile(`(?im)^[^\n]*\bfiles?\b[^\n]*\bdiscarded\b[^\n]*$`)

func initPython(sc *godog.ScenarioContext) {
	var w *pythonWorld
	world := func() (*pythonWorld, error) {
		if w == nil {
			var err error
			if w, err = newPythonWorld(); err != nil {
				return nil, err
			}
		}
		return w, nil
	}
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			w.close()
			w = nil
		}
		return ctx, nil
	})
	with := func(fn func(*pythonWorld) error) error {
		w, err := world()
		if err != nil {
			return err
		}
		return fn(w)
	}

	step(sc, `^python\.run stops a call after (\d+) seconds?$`, func(n int) error {
		return with(func(w *pythonWorld) error { w.rig.timeout = time.Duration(n) * time.Second; return nil })
	})
	step(sc, `^a file "([^"]+)" of this computer holds "([^"]*)"$`, func(name, text string) error {
		return with(func(w *pythonWorld) error {
			path := filepath.Join(w.host, name)
			w.files[name] = path
			return os.WriteFile(path, []byte(text), 0o600)
		})
	})
	step(sc, `^a server of this computer listens for connections$`, func() error {
		return with(func(w *pythonWorld) error {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return err
			}
			w.listener = l
			go func() {
				for {
					c, err := l.Accept()
					if err != nil {
						return
					}
					w.accepted.Add(1)
					_ = c.Close()
				}
			}()
			return nil
		})
	})

	step(sc, `^the model runs the Python script:$`, func(script *godog.DocString) error {
		return with(func(w *pythonWorld) error { return w.run(script.Content) })
	})
	step(sc, `^the user stops the conversation while the model runs the Python script:$`, func(script *godog.DocString) error {
		return with(func(w *pythonWorld) error { return w.stopWhileRunning(script.Content) })
	})

	step(sc, `^the Python call succeeds$`, func() error {
		return with(func(w *pythonWorld) error { _, err := w.endsWith("success", ""); return err })
	})
	step(sc, `^the Python call ends with "([^"]+)" and the code "([^"]+)"$`, func(status, code string) error {
		return with(func(w *pythonWorld) error { _, err := w.endsWith(status, code); return err })
	})
	step(sc, `^the Python call ends with "([^"]+)" and the code "([^"]+)", with the limit "([^"]+)"$`, func(status, code, limit string) error {
		return with(func(w *pythonWorld) error {
			f, err := w.endsWith(status, code)
			if err != nil {
				return err
			}
			if got := f.Error.Params["limit"]; got != limit {
				return fmt.Errorf("the limit %q, want %q", got, limit)
			}
			return nil
		})
	})
	step(sc, `^the model receives "([^"]+)" from Python$`, func(text string) error {
		return with(func(w *pythonWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if !strings.Contains(f.Result, text) {
				return fmt.Errorf("the model received %q, want %q in it", f.Result, text)
			}
			return nil
		})
	})
	step(sc, `^the model does not receive "([^"]+)" from Python$`, func(text string) error {
		return with(func(w *pythonWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if strings.Contains(f.Result, text) {
				return fmt.Errorf("the model received %q, which holds %q", f.Result, text)
			}
			return nil
		})
	})
	step(sc, `^the model is told in one line that the files of the script were discarded$`, func() error {
		return with(func(w *pythonWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if n := len(discardedNotice.FindAllString(f.Result, -1)); n != 1 {
				return fmt.Errorf("%d lines tell the files were discarded in %q, want 1", n, f.Result)
			}
			return nil
		})
	})
	step(sc, `^no confirmation was asked for the Python script$`, func() error {
		return with(func(w *pythonWorld) error {
			if w.approver == nil {
				return errors.New("nothing ran")
			}
			if n := len(w.approver.Requests()); n != 0 {
				return fmt.Errorf("%d confirmations asked, want none", n)
			}
			f, err := w.last()
			if err != nil {
				return err
			}
			if f.Decision != ports.DecisionAuto {
				return fmt.Errorf("python.run was decided %s, want %s", f.Decision, ports.DecisionAuto)
			}
			return nil
		})
	})
	step(sc, `^the Python call leaves the conversation untainted$`, func() error {
		return with(func(w *pythonWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			w.mu.Lock()
			tainted := w.tainted
			w.mu.Unlock()
			if f.Untrusted || tainted {
				return fmt.Errorf("the output untrusted: %v, the conversation tainted: %v; want neither", f.Untrusted, tainted)
			}
			return nil
		})
	})
	step(sc, `^the journal keeps the Python script, the exit code "([^"]+)" and the size of its output$`, func(code string) error {
		return with(func(w *pythonWorld) error {
			e, err := w.entry()
			if err != nil {
				return err
			}
			if got := e.Facts["script"]; got != w.script {
				return fmt.Errorf("the journal keeps the script %q, want %q", got, w.script)
			}
			if got := e.Facts["exit_code"]; got != code {
				return fmt.Errorf("the journal keeps the exit code %q, want %q", got, code)
			}
			if size, err := strconv.Atoi(e.Facts["output_bytes"]); err != nil || size <= 0 {
				return fmt.Errorf("the journal keeps the output size %q, want a positive number", e.Facts["output_bytes"])
			}
			return nil
		})
	})
	step(sc, `^the journal records the Python call with the outcome "([^"]+)"$`, func(outcome string) error {
		return with(func(w *pythonWorld) error {
			e, err := w.entry()
			if err != nil {
				return err
			}
			if string(e.Outcome) != outcome {
				return fmt.Errorf("the journal records the outcome %s, want %s", e.Outcome, outcome)
			}
			return nil
		})
	})
	step(sc, `^the server of this computer received no connection$`, func() error {
		return with(func(w *pythonWorld) error {
			if n := w.accepted.Load(); n != 0 {
				return fmt.Errorf("the server received %d connections, want none", n)
			}
			return nil
		})
	})
}
