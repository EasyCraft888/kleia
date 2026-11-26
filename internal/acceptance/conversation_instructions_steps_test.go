package acceptance_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Conversation instructions steps (E26-5): the history switch and the
// session wired as the composition root wires them, over the real SQLite
// database of a temporary folder and the real in-memory store. Each message
// is a real session turn whose model is scripted (llmtest); the system
// prompt of its first request is kept.
type convInstructionsWorld struct {
	dir      string
	db       *sqlite.Store
	hist     *history.History
	pads     ports.ScratchpadStore
	settings ports.Settings
	conv     ports.ConversationID
	system   string
}

func newConvInstructionsWorld() (*convInstructionsWorld, error) {
	dir, err := os.MkdirTemp("", "kleia-conversation-instructions-")
	if err != nil {
		return nil, err
	}
	w := &convInstructionsWorld{dir: dir}
	w.settings.Incognito = ports.IncognitoSettings{History: true}
	db, err := openStore(context.Background(), filepath.Join(dir, "kleia.db"))
	if err != nil {
		return w, err
	}
	mem := memstore.New()
	w.db = db
	w.hist, err = history.New(history.Deps{
		Persisted: db, Memory: mem,
		Mode:              incognito.New(func() ports.Settings { return w.settings }),
		Defaults:          func() ports.ConversationSettings { return ports.ConversationSettings{} },
		PersistedSettings: db, MemorySettings: mem,
	})
	if err != nil {
		return w, err
	}
	w.pads = w.hist.Scratchpads(db, mem)
	w.conv, err = w.hist.Open(context.Background())
	return w, err
}

func (w *convInstructionsWorld) close() {
	if w.db != nil {
		_ = w.db.Close()
	}
	_ = os.RemoveAll(w.dir)
}

func (w *convInstructionsWorld) instruct(text string) error {
	ctx := context.Background()
	set, _, err := w.hist.Settings().ConversationSettings(ctx, w.conv)
	if err != nil {
		return err
	}
	set.Instructions = text
	return w.hist.Settings().SetConversationSettings(ctx, w.conv, set)
}

func (w *convInstructionsWorld) send(text string) error {
	llm := llmtest.New(llmtest.Text("Done."))
	m, err := session.New(session.Deps{
		Store: w.hist, Models: fixedModels{llm: llm}, System: "You are Kleia.",
		Scratchpads: w.pads, Settings: w.hist.Settings(),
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
	w.system = reqs[0].System
	return nil
}

func initConversationInstructions(sc *godog.ScenarioContext) {
	var w *convInstructionsWorld
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			w.close()
			w = nil
		}
		return ctx, nil
	})
	with := func(fn func(*convInstructionsWorld) error) error {
		if w == nil {
			var err error
			if w, err = newConvInstructionsWorld(); err != nil {
				return err
			}
		}
		return fn(w)
	}
	instruct := func(text string) error {
		return with(func(w *convInstructionsWorld) error { return w.instruct(text) })
	}
	step(sc, `^the instructions of this conversation are "([^"]*)"$`, instruct)
	step(sc, `^the instructions of this conversation become "([^"]*)"$`, instruct)
	step(sc, `^the scratchpad of this conversation holds "([^"]+)" since "([^"]+)"$`, func(content, at string) error {
		return with(func(w *convInstructionsWorld) error {
			t, err := time.Parse(time.RFC3339, at)
			if err != nil {
				return err
			}
			_, err = w.pads.SetScratchpad(context.Background(), w.conv, content, t)
			return err
		})
	})
	step(sc, `^the user writes "([^"]*)" in this conversation$`, func(text string) error {
		return with(func(w *convInstructionsWorld) error { return w.send(text) })
	})
	step(sc, `^the user switches to a fresh conversation$`, func() error {
		return with(func(w *convInstructionsWorld) error {
			id, err := w.hist.Open(context.Background())
			w.conv = id
			return err
		})
	})
	step(sc, `^the user switches to a fresh incognito conversation$`, func() error {
		return with(func(w *convInstructionsWorld) error {
			if err := w.hist.Activate(context.Background()); err != nil {
				return err
			}
			w.conv = w.hist.Current()
			if !w.hist.IsIncognito(w.conv) {
				return fmt.Errorf("conversation %s is not incognito", w.conv)
			}
			return nil
		})
	})
	step(sc, `^the system prompt of that message is:$`, func(doc *godog.DocString) error {
		return with(func(w *convInstructionsWorld) error { return sameText("system prompt", w.system, doc.Content) })
	})
}
