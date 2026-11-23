package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// Steps of the History switch (E15-3, ADR 0036): conversations go through
// history.History, which routes them to a real SQLite store or to an
// in-memory one according to the incognito state at their creation, driven
// through session.Manager with a scripted model.

type incHistoryWorld struct {
	dir      string
	store    *sqlite.Store
	mem      *memstore.Store
	settings ports.Settings
	hist     *history.History
	llm      *llmtest.LLM
	manager  *session.Manager
	told     []ports.ConversationID // what the frontend was told, in order
	previous ports.ConversationID   // the current conversation before the last toggle
}

var hw *incHistoryWorld

func (w *incHistoryWorld) path() string { return filepath.Join(w.dir, "kleia.db") }

// boot opens the stores and builds the incognito state, off, and the history
// over them: what the app does at each start.
func (w *incHistoryWorld) boot(ctx context.Context) error {
	db, err := openStore(ctx, w.path())
	if err != nil {
		return fmt.Errorf("opening the database: %w", err)
	}
	w.store, w.mem, w.manager = db, memstore.New(), nil
	mode := incognito.New(func() ports.Settings { return w.settings })
	h, err := history.New(history.Deps{
		Persisted: w.store,
		Memory:    w.mem,
		Mode:      mode,
		OnCurrent: func(id ports.ConversationID) { w.told = append(w.told, id) },
	})
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	w.hist = h
	return nil
}

func (w *incHistoryWorld) restart(ctx context.Context) error {
	if err := w.store.Close(); err != nil {
		return fmt.Errorf("closing the database: %w", err)
	}
	return w.boot(ctx)
}

func (w *incHistoryWorld) send(ctx context.Context, text string) error {
	if w.manager == nil {
		m, err := session.New(session.Deps{Store: w.hist, Models: fixedModels{llm: w.llm}})
		if err != nil {
			return err
		}
		w.manager = m
	}
	done, err := w.manager.Start(ctx, w.hist.Current(), text)
	if err != nil {
		return fmt.Errorf("sending %q: %w", text, err)
	}
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
		return errors.New("the request did not end")
	}
}

// toggle records the current conversation, then turns incognito on or off.
func (w *incHistoryWorld) toggle(ctx context.Context, on bool) error {
	w.previous = w.hist.Current()
	if on {
		return w.hist.Activate(ctx)
	}
	return w.hist.Deactivate(ctx)
}

func (w *incHistoryWorld) traceOf(text string) (bool, error) {
	found := false
	err := filepath.WalkDir(w.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err == nil && bytes.Contains(data, []byte(text)) {
			found = true
		}
		return err
	})
	return found, err
}

func (w *incHistoryWorld) titles(ctx context.Context) ([]string, error) {
	list, err := w.hist.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, c := range list {
		out = append(out, c.Title)
	}
	return out, nil
}

func initIncognitoHistory(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		dir, err := os.MkdirTemp("", "kleia-history-")
		if err != nil {
			return ctx, fmt.Errorf("temporary folder: %w", err)
		}
		turns := make([]llmtest.Turn, 8)
		for i := range turns {
			turns[i] = llmtest.Text("Noted.")
		}
		hw = &incHistoryWorld{
			dir:      dir,
			llm:      llmtest.New(turns...),
			settings: ports.Settings{Incognito: ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}},
		}
		return ctx, hw.boot(ctx)
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if hw != nil {
			if hw.store != nil {
				_ = hw.store.Close()
			}
			_ = os.RemoveAll(hw.dir)
		}
		return ctx, nil
	})

	step(sc, `^the user works with incognito off$`, func() {})
	step(sc, `^the user works with incognito on and the History switch in effect$`, func(ctx context.Context) error {
		return hw.toggle(ctx, true)
	})
	step(sc, `^the user works with incognito on and the History switch not in effect$`, func(ctx context.Context) error {
		hw.settings.Incognito.History = false
		return hw.toggle(ctx, true)
	})
	step(sc, `^the user works with incognito on and the History switch not in effect, then enabled in the settings$`, func(ctx context.Context) error {
		hw.settings.Incognito.History = false
		if err := hw.toggle(ctx, true); err != nil {
			return err
		}
		hw.settings.Incognito.History = true
		return nil
	})
	step(sc, `^the user turned the History switch off in the settings$`, func() { hw.settings.Incognito.History = false })

	step(sc, `^the user opened a new conversation$`, func(ctx context.Context) error {
		_, err := hw.hist.Open(ctx)
		return err
	})
	sentOrSends := func(ctx context.Context, text string) error { return hw.send(ctx, text) }
	step(sc, `^the user sent "([^"]*)" and read the answer$`, sentOrSends)
	step(sc, `^the user sends "([^"]*)" and reads the answer$`, sentOrSends)
	step(sc, `^the user activates incognito$`, func(ctx context.Context) error { return hw.toggle(ctx, true) })
	step(sc, `^the user deactivates incognito$`, func(ctx context.Context) error { return hw.toggle(ctx, false) })
	step(sc, `^the user quits and reopens the app$`, func(ctx context.Context) error { return hw.restart(ctx) })

	step(sc, `^the conversation list is empty$`, func(ctx context.Context) error {
		list, err := hw.hist.List(ctx)
		if err != nil || len(list) != 0 {
			return fmt.Errorf("conversation list %+v (err %w), expected empty", list, err)
		}
		return nil
	})
	step(sc, `^searching the history for "([^"]*)" finds nothing$`, func(ctx context.Context, q string) error {
		found, err := hw.hist.Search(ctx, q)
		if err != nil || len(found) != 0 {
			return fmt.Errorf("search %q found %+v (err %w), expected nothing", q, found, err)
		}
		return nil
	})
	step(sc, `^searching the history for "([^"]*)" finds the conversation "([^"]*)"$`, func(ctx context.Context, q, title string) error {
		found, err := hw.hist.Search(ctx, q)
		if err != nil {
			return err
		}
		if len(found) != 1 || found[0].Title != title {
			return fmt.Errorf("search %q found %+v, expected only %q", q, found, title)
		}
		return nil
	})
	step(sc, `^the history lists the conversation "([^"]*)"$`, func(ctx context.Context, title string) error {
		titles, err := hw.titles(ctx)
		if err != nil {
			return err
		}
		if !slices.Contains(titles, title) {
			return fmt.Errorf("history lists %q, expected %q", titles, title)
		}
		return nil
	})
	step(sc, `^the database file holds no trace of "([^"]*)"$`, func(text string) error {
		found, err := hw.traceOf(text)
		if err != nil {
			return err
		}
		if found {
			return fmt.Errorf("%q was written to disk", text)
		}
		return nil
	})

	step(sc, `^the current conversation holds the message "([^"]*)" and the answer "([^"]*)"$`, func(ctx context.Context, ask, answer string) error {
		c, err := hw.hist.Load(ctx, hw.hist.Current())
		if err != nil {
			return fmt.Errorf("loading the current conversation: %w", err)
		}
		var texts []string
		for _, m := range c.Messages {
			for _, p := range m.Parts {
				if t, ok := p.(ports.TextPart); ok {
					texts = append(texts, t.Text)
				}
			}
		}
		if !slices.Contains(texts, ask) || !slices.Contains(texts, answer) {
			return fmt.Errorf("messages %q, expected %q and %q", texts, ask, answer)
		}
		return nil
	})
	step(sc, `^the current conversation is titled "([^"]*)"$`, func(ctx context.Context, title string) error {
		c, err := hw.hist.Load(ctx, hw.hist.Current())
		if err != nil || c.Title != title {
			return fmt.Errorf("title %q (err %w), expected %q", c.Title, err, title)
		}
		return nil
	})
	step(sc, `^the current conversation holds (\d+) messages$`, func(ctx context.Context, n int) error {
		c, err := hw.hist.Load(ctx, hw.hist.Current())
		if err != nil || len(c.Messages) != n {
			return fmt.Errorf("%d messages (err %w), expected %d", len(c.Messages), err, n)
		}
		return nil
	})

	step(sc, `^the current conversation is a new one$`, func() error {
		if cur := hw.hist.Current(); cur == "" || cur == hw.previous {
			return fmt.Errorf("current conversation %q, previous %q: expected a new one", cur, hw.previous)
		}
		return nil
	})
	step(sc, `^the frontend was told that the new conversation is current$`, func() error {
		cur := hw.hist.Current()
		if len(hw.told) == 0 || hw.told[len(hw.told)-1] != cur {
			return fmt.Errorf("the frontend was told %q, current is %q", hw.told, cur)
		}
		return nil
	})
	step(sc, `^the previous conversation is still in the history with its messages$`, func(ctx context.Context) error {
		c, err := hw.hist.Load(ctx, hw.previous)
		if err != nil || len(c.Messages) != 2 {
			return fmt.Errorf("previous conversation %q: %d messages (err %w), expected 2", hw.previous, len(c.Messages), err)
		}
		list, err := hw.store.List(ctx)
		if err != nil || !slices.ContainsFunc(list, func(s ports.ConversationSummary) bool { return s.ID == hw.previous }) {
			return fmt.Errorf("the database lists %+v (err %w), expected %q", list, err, hw.previous)
		}
		return nil
	})
	step(sc, `^the previous conversation is discarded$`, func(ctx context.Context) error {
		for name, store := range map[string]ports.ConversationStore{"history": hw.hist, "database": hw.store, "memory": hw.mem} {
			if _, err := store.Load(ctx, hw.previous); !errors.Is(err, ports.ErrConversationNotFound) {
				return fmt.Errorf("the %s still gives %q: %w", name, hw.previous, err)
			}
		}
		return nil
	})
	step(sc, `^what the user sends in the current conversation stays out of the database$`, func(ctx context.Context) error {
		if err := hw.send(ctx, "Secret plan"); err != nil {
			return err
		}
		if _, err := hw.store.Load(ctx, hw.hist.Current()); !errors.Is(err, ports.ErrConversationNotFound) {
			return fmt.Errorf("the database holds the current conversation: %w", err)
		}
		found, err := hw.traceOf("Secret plan")
		if err != nil || found {
			return fmt.Errorf("\"Secret plan\" was written to disk (err %w)", err)
		}
		return nil
	})
	step(sc, `^what the user sends in the current conversation is saved in the database$`, func(ctx context.Context) error {
		if err := hw.send(ctx, "Call the plumber"); err != nil {
			return err
		}
		c, err := hw.store.Load(ctx, hw.hist.Current())
		if err != nil || len(c.Messages) != 2 || !strings.Contains(c.Title, "Call the plumber") {
			return fmt.Errorf("database conversation %+v (err %w), expected the exchange", c, err)
		}
		return nil
	})
}
