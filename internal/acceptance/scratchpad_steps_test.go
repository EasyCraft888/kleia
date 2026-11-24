package acceptance_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/scratchpad"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Scratchpad steps (E36): the scratchpad module wired as the composition
// root wires it. The conversations and their scratchpads live in the real
// SQLite database of a temporary folder, behind the real history switch
// (incognito ones in the real in-memory store); the real security core
// wraps the tools with their default levels; each message is a real
// session turn whose model is scripted (llmtest).
type scratchpadWorld struct {
	dir      string
	db       *sqlite.Store
	mem      *memstore.Store
	hist     *history.History
	pads     ports.ScratchpadStore
	settings ports.Settings
	conv     ports.ConversationID
	now      time.Time
	approver *commandtest.Approver
	finished []agent.ToolCallFinished
	system   string // system prompt of the last request
	secret   ports.ConversationID
}

func newScratchpadWorld() (*scratchpadWorld, error) {
	dir, err := os.MkdirTemp("", "kleia-scratchpad-")
	if err != nil {
		return nil, err
	}
	w := &scratchpadWorld{dir: dir, now: time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)}
	w.settings.Incognito = ports.IncognitoSettings{History: true}
	if err := w.start(); err != nil {
		return nil, err
	}
	conv, err := w.hist.Open(context.Background())
	w.conv = conv
	return w, err
}

func (w *scratchpadWorld) path() string { return filepath.Join(w.dir, "kleia.db") }

// start opens the database and builds the history switch, as at launch.
func (w *scratchpadWorld) start() error {
	db, err := openStore(context.Background(), w.path())
	if err != nil {
		return err
	}
	w.db, w.mem = db, memstore.New()
	w.hist, err = history.New(history.Deps{
		Persisted: db, Memory: w.mem,
		Mode: incognito.New(func() ports.Settings { return w.settings }),
	})
	if err != nil {
		return err
	}
	w.pads = w.hist.Scratchpads(db, w.mem)
	return nil
}

func (w *scratchpadWorld) close() {
	if w.db != nil {
		_ = w.db.Close()
	}
	_ = os.RemoveAll(w.dir)
}

// send runs one message of the user in the current conversation; the model
// makes the calls, if any, then answers.
func (w *scratchpadWorld) send(text string, calls ...ports.ToolCall) error {
	turns := []llmtest.Turn{llmtest.Text("Done.")}
	if len(calls) > 0 {
		turns = append([]llmtest.Turn{llmtest.Calls("", calls...)}, turns...)
	}
	llm := llmtest.New(turns...)
	rules, err := policy.WithDefaults(nil, scratchpad.Defaults()...)
	if err != nil {
		return err
	}
	w.approver = &commandtest.Approver{Log: &commandtest.Log{}}
	core, err := command.NewCore(command.Deps{Policy: rules, Approver: w.approver, Journal: &commandtest.Journal{Log: &commandtest.Log{}}})
	if err != nil {
		return err
	}
	tools := registry.New()
	for _, h := range scratchpad.Handlers(scratchpad.Deps{Store: w.pads, Now: func() time.Time { return w.now }}) {
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		if err := tools.Register(cmd); err != nil {
			return err
		}
	}
	w.finished = nil
	m, err := session.New(session.Deps{
		Store: w.hist, Models: fixedModels{llm: llm}, Tools: tools, System: "You are Kleia.", Scratchpads: w.pads,
		Sink: func(_ ports.ConversationID, e agent.Event) {
			if f, ok := e.(agent.ToolCallFinished); ok {
				w.finished = append(w.finished, f)
			}
		},
		Changed: func(ports.ConversationID) {},
	})
	if err != nil {
		return err
	}
	done, err := m.Start(context.Background(), w.conv, text)
	if err != nil {
		return err
	}
	if err := <-done; err != nil {
		return err
	}
	reqs := llm.Requests()
	if len(reqs) == 0 {
		return fmt.Errorf("no request sent")
	}
	// The prompt of the message, before any call of this turn.
	w.system = reqs[0].System
	return nil
}

func (w *scratchpadWorld) write(content, mode string) error {
	args := map[string]string{"content": content}
	if mode != "" {
		args["mode"] = mode
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	return w.send("Continue.", llmtest.Call("w1", scratchpad.WriteName, string(raw)))
}

func (w *scratchpadWorld) last() (agent.ToolCallFinished, error) {
	if len(w.finished) != 1 {
		return agent.ToolCallFinished{}, fmt.Errorf("%d tool calls finished, want 1", len(w.finished))
	}
	return w.finished[0], nil
}

// rows counts the scratchpads in the database file, read directly.
func (w *scratchpadWorld) rows() (int, error) {
	db, err := sql.Open("sqlite", w.path())
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	var n int
	err = db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM scratchpads`).Scan(&n)
	return n, err
}

func initScratchpad(sc *godog.ScenarioContext) {
	var w *scratchpadWorld
	world := func() (*scratchpadWorld, error) {
		if w == nil {
			var err error
			if w, err = newScratchpadWorld(); err != nil {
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
	with := func(fn func(*scratchpadWorld) error) error {
		w, err := world()
		if err != nil {
			return err
		}
		return fn(w)
	}
	initScratchpadGiven(sc, with)
	initScratchpadWhen(sc, with)
	initScratchpadThen(sc, with)
}

type scratchpadStep = func(func(*scratchpadWorld) error) error

func initScratchpadGiven(sc *godog.ScenarioContext, with scratchpadStep) {
	step(sc, `^the conversation is tainted by external content$`, func() error {
		return with(func(w *scratchpadWorld) error {
			c, err := w.hist.Load(context.Background(), w.conv)
			if err != nil {
				return err
			}
			c.Contaminated = true
			return w.hist.Save(context.Background(), c)
		})
	})
	step(sc, `^incognito mode is on$`, func() error {
		return with(func(w *scratchpadWorld) error {
			if err := w.hist.Activate(context.Background()); err != nil {
				return err
			}
			w.conv = w.hist.Current()
			w.secret = w.conv
			return nil
		})
	})
	step(sc, `^the scratchpad clock reads "([^"]+)"$`, func(at string) error {
		return with(func(w *scratchpadWorld) error {
			t, err := time.Parse(time.RFC3339, at)
			w.now = t
			return err
		})
	})
}

func initScratchpadWhen(sc *godog.ScenarioContext, with scratchpadStep) {
	step(sc, `^the model writes the scratchpad "([^"]*)"$`, func(content string) error {
		return with(func(w *scratchpadWorld) error { return w.write(content, "") })
	})
	step(sc, `^the model appends "([^"]+)" to the scratchpad$`, func(content string) error {
		return with(func(w *scratchpadWorld) error { return w.write(content, "append") })
	})
	step(sc, `^the model writes a scratchpad of (\d+) bytes$`, func(n int) error {
		return with(func(w *scratchpadWorld) error { return w.write(strings.Repeat("x", n), "") })
	})
	step(sc, `^the model reads the scratchpad$`, func() error {
		return with(func(w *scratchpadWorld) error {
			return w.send("Where were we?", llmtest.Call("r1", scratchpad.ReadName, `{}`))
		})
	})
	step(sc, `^the user says "([^"]+)"$`, func(text string) error {
		return with(func(w *scratchpadWorld) error { return w.send(text) })
	})
	step(sc, `^the user opens another conversation$`, func() error {
		return with(func(w *scratchpadWorld) error {
			id, err := w.hist.Open(context.Background())
			w.conv = id
			return err
		})
	})
	step(sc, `^Kleia is restarted$`, func() error {
		return with(func(w *scratchpadWorld) error {
			if err := w.db.Close(); err != nil {
				return err
			}
			return w.start()
		})
	})
	step(sc, `^the user deletes this conversation$`, func() error {
		return with(func(w *scratchpadWorld) error {
			_, err := w.hist.Delete(context.Background(), w.conv)
			return err
		})
	})
	step(sc, `^incognito mode is turned off$`, func() error {
		return with(func(w *scratchpadWorld) error { return w.hist.Deactivate(context.Background()) })
	})
}

func initScratchpadThen(sc *godog.ScenarioContext, with scratchpadStep) {
	step(sc, `^the model receives "([^"]+)" from the scratchpad$`, func(want string) error {
		return with(func(w *scratchpadWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if f.Status != command.StatusSuccess || !strings.Contains(f.Result, want) {
				return fmt.Errorf("read: %s %q", f.Status, f.Result)
			}
			return nil
		})
	})
	step(sc, `^the model is told the scratchpad is empty$`, func() error {
		return with(func(w *scratchpadWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if f.Result != "The scratchpad is empty." {
				return fmt.Errorf("read: %q", f.Result)
			}
			return nil
		})
	})
	step(sc, `^no confirmation was asked for the scratchpad$`, func() error {
		return with(func(w *scratchpadWorld) error {
			if n := len(w.approver.Requests()); n != 0 {
				return fmt.Errorf("%d confirmations asked", n)
			}
			for _, f := range w.finished {
				if f.Decision != ports.DecisionAuto {
					return fmt.Errorf("%s decided %s", f.Name, f.Decision)
				}
			}
			return nil
		})
	})
	step(sc, `^the scratchpad read comes back as external content$`, func() error {
		return with(func(w *scratchpadWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if f.Name != scratchpad.ReadName || !f.Untrusted {
				return fmt.Errorf("%s untrusted=%t", f.Name, f.Untrusted)
			}
			return nil
		})
	})
	step(sc, `^the scratchpad call ends with "([^"]+)"$`, func(status string) error {
		return with(func(w *scratchpadWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if string(f.Status) != status {
				return fmt.Errorf("status %s: %s", f.Status, f.Result)
			}
			return nil
		})
	})
	step(sc, `^the scratchpad of the conversation is:$`, func(doc *godog.DocString) error {
		return with(func(w *scratchpadWorld) error {
			p, err := w.pads.Scratchpad(context.Background(), w.conv)
			if err != nil {
				return err
			}
			return sameText("scratchpad", p.Content, doc.Content)
		})
	})
	step(sc, `^a conversation search for "([^"]+)" finds nothing$`, func(q string) error {
		return with(func(w *scratchpadWorld) error {
			hits, err := w.hist.Search(context.Background(), q)
			if err != nil || len(hits) != 0 {
				return fmt.Errorf("search: %+v, %w", hits, err)
			}
			return nil
		})
	})
	step(sc, `^no scratchpad is left in the database$`, func() error {
		return with(func(w *scratchpadWorld) error {
			n, err := w.rows()
			if err == nil && n != 0 {
				err = fmt.Errorf("%d scratchpads in the database", n)
			}
			return err
		})
	})
	step(sc, `^the incognito conversation has no scratchpad any more$`, func() error {
		return with(func(w *scratchpadWorld) error {
			for _, s := range []ports.ScratchpadStore{w.pads, w.mem} {
				if p, err := s.Scratchpad(context.Background(), w.secret); err != nil || p.Content != "" {
					return fmt.Errorf("scratchpad %+v, %w", p, err)
				}
			}
			return nil
		})
	})
	step(sc, `^the system prompt sent to the model recalls a scratchpad of (\d+) bytes updated at "([^"]+)"$`, func(size int, at string) error {
		return with(func(w *scratchpadWorld) error {
			t, err := time.Parse(time.RFC3339, at)
			if err != nil {
				return err
			}
			if want := session.ScratchpadRecall(size, t); !strings.Contains(w.system, want) {
				return fmt.Errorf("system prompt %q lacks %q", w.system, want)
			}
			return nil
		})
	})
	step(sc, `^the system prompt sent to the model does not contain "([^"]+)"$`, func(text string) error {
		return with(func(w *scratchpadWorld) error {
			if strings.Contains(w.system, text) {
				return fmt.Errorf("system prompt %q contains %q", w.system, text)
			}
			return nil
		})
	})
	step(sc, `^the system prompt sent to the model does not mention the scratchpad$`, func() error {
		return with(func(w *scratchpadWorld) error {
			if strings.Contains(strings.ToLower(w.system), "scratchpad") {
				return fmt.Errorf("system prompt %q mentions the scratchpad", w.system)
			}
			return nil
		})
	})
}
