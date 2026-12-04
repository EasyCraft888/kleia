package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/ports"
)

// Conversation settings steps (E26-2): the history switch wired as the
// composition root wires it, over the real SQLite database of a temporary
// folder and the real in-memory store. The user's rules stand for
// config.Current().Permissions.
type convSettingsWorld struct {
	dir      string
	db       *sqlite.Store
	mem      *memstore.Store
	hist     *history.History
	settings ports.Settings
	conv     ports.ConversationID
	// fork is what the fork scenarios add (F1-7).
	fork forkState
	// settingsErr, once set, fails every save of the conversations'
	// settings (F1-7).
	settingsErr error
}

func newConvSettingsWorld() (*convSettingsWorld, error) {
	dir, err := os.MkdirTemp("", "kleia-conversation-settings-")
	if err != nil {
		return nil, err
	}
	w := &convSettingsWorld{dir: dir, fork: forkState{ids: map[string]ports.ConversationID{}, attachments: map[string]string{}}}
	w.settings.Incognito = ports.IncognitoSettings{History: true}
	return w, w.start()
}

// start opens the database and builds the history switch, as at launch.
func (w *convSettingsWorld) start() error {
	db, err := openStore(context.Background(), filepath.Join(w.dir, "kleia.db"))
	if err != nil {
		return err
	}
	w.db, w.mem = db, memstore.New()
	w.hist, err = history.New(history.Deps{
		Persisted: db, Memory: w.mem,
		Mode: incognito.New(func() ports.Settings { return w.settings }),
		Defaults: func() ports.ConversationSettings {
			return ports.ConversationSettings{Permissions: slices.Clone(w.settings.Permissions)}
		},
		PersistedSettings: unsavableSettings{ConversationSettingsStore: db, err: &w.settingsErr},
		MemorySettings:    unsavableSettings{ConversationSettingsStore: w.mem, err: &w.settingsErr},
	})
	return err
}

func (w *convSettingsWorld) close() {
	if w.db != nil {
		_ = w.db.Close()
	}
	_ = os.RemoveAll(w.dir)
}

func rulesTable(t *godog.Table) []ports.PermissionRule {
	var rules []ports.PermissionRule
	for _, r := range t.Rows[1:] {
		rules = append(rules, ports.PermissionRule{Pattern: r.Cells[0].Value, Level: ports.PermissionLevel(r.Cells[1].Value)})
	}
	return rules
}

// read reads the current conversation's settings through the history
// switch, as the core will.
func (w *convSettingsWorld) read() (ports.ConversationSettings, bool, error) {
	return w.hist.Settings().ConversationSettings(context.Background(), w.conv)
}

func initConversationSettings(sc *godog.ScenarioContext) {
	var w *convSettingsWorld
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			w.close()
			w = nil
		}
		return ctx, nil
	})
	with := func(fn func(*convSettingsWorld) error) error {
		if w == nil {
			var err error
			if w, err = newConvSettingsWorld(); err != nil {
				return err
			}
		}
		return fn(w)
	}
	initConversationSettingsGiven(sc, with)
	initConversationSettingsThen(sc, with)
	initFork(sc, with)
}

type convSettingsStep = func(func(*convSettingsWorld) error) error

func initConversationSettingsGiven(sc *godog.ScenarioContext, with convSettingsStep) {
	setRules := func(t *godog.Table) error {
		return with(func(w *convSettingsWorld) error { w.settings.Permissions = rulesTable(t); return nil })
	}
	step(sc, `^the user's permission rules are:$`, setRules)
	step(sc, `^the user changes their permission rules to:$`, setRules)
	step(sc, `^the user starts a new conversation$`, func() error {
		return with(func(w *convSettingsWorld) error {
			id, err := w.hist.Open(context.Background())
			w.conv = id
			return err
		})
	})
	step(sc, `^the user starts an incognito conversation$`, func() error {
		return with(func(w *convSettingsWorld) error {
			if err := w.hist.Activate(context.Background()); err != nil {
				return err
			}
			w.conv = w.hist.Current()
			return nil
		})
	})
	step(sc, `^the user turns incognito off$`, func() error {
		return with(func(w *convSettingsWorld) error { return w.hist.Deactivate(context.Background()) })
	})
	step(sc, `^a conversation saved before conversation settings existed$`, func() error {
		return with(func(w *convSettingsWorld) error {
			// The row alone, as the migration finds it in an existing kleia.db.
			w.conv = "before-e26"
			return w.db.Save(context.Background(), ports.Conversation{ID: w.conv, Title: "Old one"})
		})
	})
	step(sc, `^the user sets the conversation's instructions to "([^"]*)"$`, func(text string) error {
		return with(func(w *convSettingsWorld) error {
			set, _, err := w.read()
			if err != nil {
				return err
			}
			set.Instructions = text
			return w.hist.Settings().SetConversationSettings(context.Background(), w.conv, set)
		})
	})
	step(sc, `^kleia\.db is closed and opened again$`, func() error {
		return with(func(w *convSettingsWorld) error {
			if err := w.db.Close(); err != nil {
				return err
			}
			return w.start()
		})
	})
}

func initConversationSettingsThen(sc *godog.ScenarioContext, with convSettingsStep) {
	step(sc, `^the conversation's own settings hold the rules:$`, func(t *godog.Table) error {
		return with(func(w *convSettingsWorld) error {
			set, found, err := w.read()
			if err != nil || !found || !reflect.DeepEqual(set.Permissions, rulesTable(t)) {
				return fmt.Errorf("settings = %+v, found %v, %w", set, found, err)
			}
			return nil
		})
	})
	step(sc, `^the conversation has no settings of its own and reads the rules:$`, func(t *godog.Table) error {
		return with(func(w *convSettingsWorld) error {
			set, found, err := w.read()
			if err != nil || found || !reflect.DeepEqual(set.Permissions, rulesTable(t)) {
				return fmt.Errorf("settings = %+v, found %v, %w", set, found, err)
			}
			return nil
		})
	})
	step(sc, `^the conversation's instructions are "([^"]*)"$`, func(want string) error {
		return with(func(w *convSettingsWorld) error {
			set, _, err := w.read()
			if err != nil || set.Instructions != want {
				return fmt.Errorf("instructions = %q, %w", set.Instructions, err)
			}
			return nil
		})
	})
	step(sc, `^kleia\.db holds no settings for the conversation$`, func() error {
		return with(func(w *convSettingsWorld) error {
			if _, found, err := w.db.ConversationSettings(context.Background(), w.conv); err != nil || found {
				return fmt.Errorf("found in kleia.db: %v, %w", found, err)
			}
			if _, err := w.db.Load(context.Background(), w.conv); !errors.Is(err, ports.ErrConversationNotFound) {
				return fmt.Errorf("the incognito conversation is in kleia.db: %w", err)
			}
			return nil
		})
	})
	step(sc, `^the incognito conversation's settings are gone$`, func() error {
		return with(func(w *convSettingsWorld) error {
			if _, found, _ := w.mem.ConversationSettings(context.Background(), w.conv); found {
				return errors.New("still in memory")
			}
			if _, _, err := w.read(); !errors.Is(err, ports.ErrConversationNotFound) {
				return fmt.Errorf("read after incognito: %w", err)
			}
			return nil
		})
	})
}
