package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Conversation permission steps (E26-3, ADR 0069): the core world of
// core_steps_test.go, its conversations' rules read by the core through
// the history switch over the in-memory store, as the composition root
// wires them, and saved by the user through the Wails service. The user's
// rules are the core world's.
type convPermsWorld struct {
	hist   *history.History
	svc    *wails.ConversationSettingsService
	ids    map[string]ports.ConversationID
	read   *unreadablePermissions
	grants *unsavableGrants
	saved  error
}

// unsavableGrants are the history's grants, or err once set (E27-4).
type unsavableGrants struct {
	ports.PermissionGrants
	err error
}

func (u *unsavableGrants) GrantRule(ctx context.Context, id ports.ConversationID, rule ports.PermissionRule) error {
	if u.err != nil {
		return u.err
	}
	return u.PermissionGrants.GrantRule(ctx, id, rule) //nolint:wrapcheck // the history's own error
}

func (u *unsavableGrants) GrantContaminated(ctx context.Context, id ports.ConversationID, g ports.Grant, scope ports.Scope) error {
	if u.err != nil {
		return u.err
	}
	return u.PermissionGrants.GrantContaminated(ctx, id, g, scope) //nolint:wrapcheck // the history's own error
}

// unreadablePermissions are the history's rules, or err once set.
type unreadablePermissions struct {
	ports.ConversationPermissions
	err error
}

func (u *unreadablePermissions) Rules(ctx context.Context, id ports.ConversationID) ([]ports.PermissionRule, bool, error) {
	if u.err != nil {
		return nil, false, u.err
	}
	return u.ConversationPermissions.Rules(ctx, id) //nolint:wrapcheck // the history's own error
}

// newConvPermsWorld wires the history to the core world, before it is
// built.
func newConvPermsWorld() (*convPermsWorld, error) {
	if world.core != nil {
		return nil, errors.New("the core is built before the conversations")
	}
	mem, disk := memstore.New(), memstore.New()
	h, err := history.New(history.Deps{
		Persisted: disk, Memory: mem,
		// Incognito, when a scenario turns it on, keeps its conversations
		// in memory (ADR 0036).
		Mode: incognito.New(func() ports.Settings { return ports.Settings{Incognito: ports.IncognitoSettings{History: true}} }),
		Defaults: func() ports.ConversationSettings {
			return ports.ConversationSettings{Permissions: slices.Clone(world.rules)}
		},
		PersistedSettings: disk, MemorySettings: mem,
		// The user's defaults, saved and applied at once (ADR 0079).
		SaveDefaultGrant: func(_ context.Context, g ports.Grant) error {
			return world.applyDefaults(policy.WithGrant(world.contaminatedGrants, g))
		},
	})
	if err != nil {
		return nil, err
	}
	w := &convPermsWorld{hist: h, ids: map[string]ports.ConversationID{}}
	w.read = &unreadablePermissions{ConversationPermissions: h.Permissions()}
	world.permissions = w.read
	w.grants = &unsavableGrants{PermissionGrants: h.Grants()}
	world.grants = w.grants
	world.isIncognito = h.IsIncognito
	w.svc = wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store:    h.Settings(),
		Ceiling:  func() *policy.Policy { return world.core.Policy() },
		Tools:    func() []string { return world.registry.Names() },
		Defaults: func() []ports.PermissionRule { return slices.Clone(world.rules) },
		Forget:   func(id ports.ConversationID) { world.core.ForgetConversation(id) },
	})
	return w, nil
}

func (w *convPermsWorld) id(name string) (ports.ConversationID, error) {
	id, ok := w.ids[name]
	if !ok {
		return "", fmt.Errorf("conversation %q not declared in the scenario", name)
	}
	return id, nil
}

// open starts a conversation: it gets a copy of the user's rules.
func (w *convPermsWorld) open(name string) (ports.ConversationID, error) {
	if _, exists := w.ids[name]; exists {
		return "", fmt.Errorf("conversation %q declared twice", name)
	}
	ctx := context.Background()
	id, err := w.hist.Open(ctx)
	if err != nil {
		return "", err
	}
	// A first message: the next Open starts another conversation instead of
	// reusing this empty one.
	c, err := w.hist.Load(ctx, id)
	if err != nil {
		return "", err
	}
	c.Messages = append(c.Messages, ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: name}}})
	if err := w.hist.Save(ctx, c); err != nil {
		return "", err
	}
	w.ids[name] = id
	return id, nil
}

// save saves the rules of a conversation as the user does, in Settings.
func (w *convPermsWorld) save(name string, t *godog.Table) error {
	id, err := w.id(name)
	if err != nil {
		return err
	}
	if err := world.build(); err != nil {
		return err
	}
	views := make([]wails.PermissionView, 0, len(t.Rows)-1)
	for _, r := range rulesTable(t) {
		views = append(views, wails.PermissionView{Pattern: r.Pattern, Level: string(r.Level)})
	}
	w.saved = w.svc.SetPermissions(context.Background(), string(id), views)
	return nil
}

func (w *convPermsWorld) call(ctx context.Context, name, tool string) error {
	id, err := w.id(name)
	if err != nil {
		return err
	}
	world.conv = id
	return world.execute(ctx, tool, "")
}

func (w *convPermsWorld) offered(name string) ([]string, error) {
	id, err := w.id(name)
	if err != nil {
		return nil, err
	}
	if err := world.build(); err != nil {
		return nil, err
	}
	var names []string
	for _, t := range world.registry.Tools(context.Background(), id) {
		names = append(names, t.Name)
	}
	return names, nil
}

func initConversationPermissions(sc *godog.ScenarioContext) {
	var w *convPermsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = nil
		return ctx, nil
	})
	with := func(fn func(*convPermsWorld) error) error {
		if w == nil {
			var err error
			if w, err = newConvPermsWorld(); err != nil {
				return err
			}
		}
		return fn(w)
	}
	initPermissionRequests(sc, with)
	initContaminatedPermission(sc, with)
	initConversationPermissionsGiven(sc, with)
	initConversationPermissionsWhen(sc, with)
	initConversationPermissionsThen(sc, with)
}

type convPermsStep = func(func(*convPermsWorld) error) error

func initConversationPermissionsGiven(sc *godog.ScenarioContext, with convPermsStep) {
	step(sc, `^a conversation "([^"]+)" with a copy of the user's rules$`, func(name string) error {
		return with(func(w *convPermsWorld) error { _, err := w.open(name); return err })
	})
	step(sc, `^a conversation "([^"]+)" whose rules the user saved as:$`, func(name string, t *godog.Table) error {
		return with(func(w *convPermsWorld) error {
			if _, err := w.open(name); err != nil {
				return err
			}
			if err := w.save(name, t); err != nil {
				return err
			}
			return w.saved
		})
	})
	step(sc, `^a conversation "([^"]+)" whose stored rules were changed behind the save check to:$`, func(name string, t *godog.Table) error {
		return with(func(w *convPermsWorld) error {
			id, err := w.open(name)
			if err != nil {
				return err
			}
			// Straight to the store, as an older version or a corrupted row
			// could have left it.
			return w.hist.Settings().SetConversationSettings(context.Background(), id, ports.ConversationSettings{Permissions: rulesTable(t)})
		})
	})
	step(sc, `^the built-in defaults make "([^"]+)" automatic$`, func(tool string) error {
		if world.core != nil {
			return errors.New("the core is already built")
		}
		world.defaults = append(world.defaults, ports.PermissionRule{Pattern: tool, Level: ports.LevelAuto})
		return nil
	})
	step(sc, `^the rules of the conversations cannot be read$`, func() error {
		return with(func(w *convPermsWorld) error { w.read.err = errors.New("database is locked"); return nil })
	})
	step(sc, `^the model of "([^"]+)" has called the tool "([^"]+)"$`, func(ctx context.Context, name, tool string) error {
		return with(func(w *convPermsWorld) error { return w.call(ctx, name, tool) })
	})
	step(sc, `^conversation "([^"]+)" is a fork of "([^"]+)"$`, func(ctx context.Context, name, source string) error {
		return with(func(w *convPermsWorld) error { return w.forkOf(ctx, name, source) })
	})
}

// forkOf answers the source's message and forks the source from that
// answer, as "Fork from here" does (F1-7): the copy is a new conversation.
func (w *convPermsWorld) forkOf(ctx context.Context, name, source string) error {
	if _, exists := w.ids[name]; exists {
		return fmt.Errorf("conversation %q declared twice", name)
	}
	sourceID, err := w.id(source)
	if err != nil {
		return err
	}
	original, err := w.hist.Load(ctx, sourceID)
	if err != nil {
		return err
	}
	original.Messages = append(original.Messages, ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Done."}}})
	if err := w.hist.Save(ctx, original); err != nil {
		return err
	}
	turns := wails.Transcript(original.Messages, nil)
	answer := turns[len(turns)-1]
	if !answer.Forkable {
		return fmt.Errorf("the answer of %q offers no fork", source)
	}
	copied, err := w.hist.Fork(ctx, sourceID, answer.Index, name)
	if err != nil {
		return fmt.Errorf("forking %q: %w", source, err)
	}
	w.ids[name] = copied.ID
	return nil
}

func initConversationPermissionsWhen(sc *godog.ScenarioContext, with convPermsStep) {
	step(sc, `^the model of "([^"]+)" calls the tool "([^"]+)"$`, func(ctx context.Context, name, tool string) error {
		return with(func(w *convPermsWorld) error { return w.call(ctx, name, tool) })
	})
	step(sc, `^the user saves the rules of "([^"]+)" as:$`, func(name string, t *godog.Table) error {
		return with(func(w *convPermsWorld) error { return w.save(name, t) })
	})
	step(sc, `^the user changes their rule "([^"]+)" to the level "([^"]+)"$`, func(pattern, word string) error {
		level, err := lookup(levels, "level", word)
		if err != nil {
			return err
		}
		if err := world.build(); err != nil {
			return err
		}
		i := slices.IndexFunc(world.rules, func(r ports.PermissionRule) bool { return r.Pattern == pattern })
		if i < 0 {
			return fmt.Errorf("no rule %q", pattern)
		}
		world.rules[i].Level = level
		// As Settings › Permissions applies a save (corePolicy, SetPolicy).
		p, err := world.policy()
		if err != nil {
			return err
		}
		world.core.SetPolicy(p)
		return nil
	})
}

func initConversationPermissionsThen(sc *godog.ScenarioContext, with convPermsStep) {
	step(sc, `^the model of "([^"]+)" (is|is not) offered the tool "([^"]+)"$`, func(name, is, tool string) error {
		return with(func(w *convPermsWorld) error {
			names, err := w.offered(name)
			if err != nil {
				return err
			}
			if want := is == "is"; slices.Contains(names, tool) != want {
				return fmt.Errorf("tools offered in %q: %v", name, names)
			}
			return nil
		})
	})
	step(sc, `^the save is refused with the code "([^"]+)" for the pattern "([^"]+)" and the tool "([^"]+)"$`, func(code, pattern, tool string) error {
		return with(func(w *convPermsWorld) error {
			coded, ok := errcode.As(w.saved)
			if !ok || string(coded.Code) != code || coded.Params["pattern"] != pattern || coded.Params["tool"] != tool {
				return fmt.Errorf("save: %w", w.saved)
			}
			return nil
		})
	})
	step(sc, `^the rules of "([^"]+)" are still a copy of the user's rules$`, func(name string) error {
		return with(func(w *convPermsWorld) error {
			id, err := w.id(name)
			if err != nil {
				return err
			}
			set, found, err := w.hist.Settings().ConversationSettings(context.Background(), id)
			if err != nil || !found || !reflect.DeepEqual(set.Permissions, world.rules) {
				return fmt.Errorf("rules %+v, found %v, %w", set.Permissions, found, err)
			}
			return nil
		})
	})
	step(sc, `^the call ends with "([^"]+)" with the code "([^"]+)"$`, func(word, code string) error {
		want, err := lookup(statuses, "status", word)
		if err != nil {
			return err
		}
		if world.result.Status != want || world.result.Error == nil || string(world.result.Error.Code) != code {
			return fmt.Errorf("result %+v", world.result)
		}
		return nil
	})
}
