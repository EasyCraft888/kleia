package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Search scope of a conversation steps (E26-8): the history switch of the
// conversation settings steps (kleia.db and the in-memory store), the real
// SQLite knowledge index filled with fake vectors, knowledge.search wired as
// the composition root wires it (knowledge.ConversationScope over the
// history's settings) and wrapped by the real security core, which reads
// the conversation's rules from the same settings. The user chooses a scope
// through the real ConversationSettingsService.
type convScopeWorld struct {
	*convSettingsWorld
	knowledge ports.KnowledgeSettings
	index     *sqlite.Knowledge
	search    *command.Command
	service   *wails.ConversationSettingsService
	convs     map[string]ports.ConversationID
	result    command.Result
	chooseErr error
}

const convScopeDims = 64

func newConvScopeWorld(ctx context.Context) (*convScopeWorld, error) {
	base, err := newConvSettingsWorld()
	if err != nil {
		return nil, err
	}
	w := &convScopeWorld{convSettingsWorld: base, convs: map[string]ports.ConversationID{}}
	if w.index, err = sqlite.OpenKnowledge(ctx, filepath.Join(base.dir, "knowledge.db"), nil); err != nil {
		return nil, err
	}
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: convScopeDims})
	if _, err := w.index.SetModel(ctx, emb.Model()); err != nil {
		return nil, err
	}
	p, err := policy.WithDefaults(nil, knowledge.Defaults()...)
	if err != nil {
		return nil, err
	}
	core, err := command.NewCore(command.Deps{
		Policy: p, Approver: &commandtest.Approver{Log: &commandtest.Log{}}, Journal: &commandtest.Journal{Log: &commandtest.Log{}},
		Timeout: agentToolTimeout, Permissions: base.hist.Permissions(),
	})
	if err != nil {
		return nil, err
	}
	current := func() ports.KnowledgeSettings { return w.knowledge }
	w.search, err = core.Wrap(knowledge.NewSearch(knowledge.SearchDeps{
		Index: w.index, Embedder: func() (ports.Embedder, error) { return emb, nil },
		Scope: knowledge.ConversationScope(current, base.hist.Settings(), nil),
	}))
	if err != nil {
		return nil, err
	}
	w.service = wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: base.hist.Settings(), Ceiling: core.Policy, Tools: func() []string { return []string{knowledge.SearchName} },
		Defaults: func() []ports.PermissionRule { return nil }, Forget: core.ForgetConversation, Knowledge: current,
	})
	return w, nil
}

func (w *convScopeWorld) close() {
	if w.index != nil {
		_ = w.index.Close()
	}
	w.convSettingsWorld.close()
}

func (w *convScopeWorld) conversation(name string) (ports.ConversationID, error) {
	id, ok := w.convs[name]
	if !ok {
		return "", fmt.Errorf("no conversation %q", name)
	}
	return id, nil
}

// speak adds a message to the conversation, so that the next one the user
// starts is a new one (an empty conversation is reused).
func (w *convScopeWorld) speak(ctx context.Context, id ports.ConversationID) error {
	c, err := w.hist.Load(ctx, id)
	if err != nil {
		return err
	}
	c.Messages = append(c.Messages, ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Hello"}}})
	return w.hist.Save(ctx, c) //nolint:wrapcheck // test step
}

func (w *convScopeWorld) run(ctx context.Context, name, args string) error {
	id, err := w.conversation(name)
	if err != nil {
		return err
	}
	w.result, err = w.search.Execute(ctx, command.Invocation{Conversation: id}, json.RawMessage(args))
	return err
}

func initConversationScope(sc *godog.ScenarioContext) {
	var w *convScopeWorld
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			w.close()
			w = nil
		}
		return ctx, nil
	})
	with := func(ctx context.Context, fn func(*convScopeWorld) error) error {
		if w == nil {
			var err error
			if w, err = newConvScopeWorld(ctx); err != nil {
				return err
			}
		}
		return fn(w)
	}
	initConversationScopeGiven(sc, with)
	initConversationScopeThen(sc, with)
}

type convScopeStep = func(context.Context, func(*convScopeWorld) error) error

func initConversationScopeGiven(sc *godog.ScenarioContext, with convScopeStep) {
	step(sc, `^the search scopes, the first being the default one:$`, func(ctx context.Context, t *godog.Table) error {
		return with(ctx, func(w *convScopeWorld) error {
			for i, r := range t.Rows[1:] {
				w.knowledge.Scopes = append(w.knowledge.Scopes, ports.KnowledgeScope{
					ID: r.Cells[0].Value, Name: r.Cells[1].Value,
					Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeFile, Ref: r.Cells[2].Value}},
				})
				if i == 0 {
					w.knowledge.DefaultScope = r.Cells[0].Value
				}
			}
			return nil
		})
	})
	step(sc, `^the indexed passages of the search scopes:$`, func(ctx context.Context, t *godog.Table) error {
		return with(ctx, func(w *convScopeWorld) error {
			for _, r := range t.Rows[1:] {
				text := r.Cells[1].Value
				src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: r.Cells[0].Value}}
				if err := w.index.Upsert(ctx, src, []ports.KnowledgeChunk{{Text: text, Vector: embeddertest.Vector(text, convScopeDims)}}); err != nil {
					return err
				}
			}
			return nil
		})
	})
	step(sc, `^the user starts the conversation "([^"]+)"$`, func(ctx context.Context, name string) error {
		return with(ctx, func(w *convScopeWorld) error {
			id, err := w.hist.Open(ctx)
			if err != nil {
				return err
			}
			w.convs[name] = id
			return w.speak(ctx, id)
		})
	})
	step(sc, `^the user starts the incognito conversation "([^"]+)"$`, func(ctx context.Context, name string) error {
		return with(ctx, func(w *convScopeWorld) error {
			if err := w.hist.Activate(ctx); err != nil {
				return err
			}
			w.convs[name] = w.hist.Current()
			return w.speak(ctx, w.hist.Current())
		})
	})
	step(sc, `^the user chooses the search scope "([^"]+)" for the conversation "([^"]+)"$`, func(ctx context.Context, scopeID, name string) error {
		return with(ctx, func(w *convScopeWorld) error {
			id, err := w.conversation(name)
			if err != nil {
				return err
			}
			w.chooseErr = w.service.SetScope(ctx, string(id), scopeID)
			return nil
		})
	})
	step(sc, `^the user deletes the search scope "([^"]+)"$`, func(ctx context.Context, scopeID string) error {
		return with(ctx, func(w *convScopeWorld) error {
			w.knowledge.Scopes = slices.DeleteFunc(w.knowledge.Scopes, func(s ports.KnowledgeScope) bool { return s.ID == scopeID })
			return nil
		})
	})
	step(sc, `^knowledge\.search runs in the conversation "([^"]+)" for "([^"]+)"$`, func(ctx context.Context, name, query string) error {
		return with(ctx, func(w *convScopeWorld) error {
			args, err := json.Marshal(map[string]string{"query": query})
			if err != nil {
				return err
			}
			return w.run(ctx, name, string(args))
		})
	})
	step(sc, `^the model calls knowledge\.search in the conversation "([^"]+)" with the arguments:$`, func(ctx context.Context, name string, args *godog.DocString) error {
		return with(ctx, func(w *convScopeWorld) error { return w.run(ctx, name, args.Content) })
	})
}

func initConversationScopeThen(sc *godog.ScenarioContext, with convScopeStep) {
	step(sc, `^the search finds only passages of "([^"]+)"$`, func(ctx context.Context, want string) error {
		return with(ctx, func(w *convScopeWorld) error {
			if w.chooseErr != nil {
				return fmt.Errorf("the choice of scope failed: %w", w.chooseErr)
			}
			if w.result.Status != command.StatusSuccess {
				return fmt.Errorf("search %s: %s", w.result.Status, w.result.Note)
			}
			var data knowledge.Results
			if err := json.Unmarshal(w.result.Output.Data, &data); err != nil {
				return fmt.Errorf("results: %w", err)
			}
			if len(data.Results) == 0 {
				return errors.New("nothing found")
			}
			for _, r := range data.Results {
				if r.Source != want {
					return fmt.Errorf("found a passage of %s: %+v", r.Source, data.Results)
				}
			}
			return nil
		})
	})
	step(sc, `^the settings of the conversation "([^"]+)" name no search scope$`, func(ctx context.Context, name string) error {
		return with(ctx, func(w *convScopeWorld) error {
			v, err := w.view(ctx, name)
			if err != nil || v.Scope != "" || v.ScopeMissing {
				return fmt.Errorf("settings %+v, %w", v, err)
			}
			return nil
		})
	})
	step(sc, `^the settings of the conversation "([^"]+)" report the search scope "([^"]+)" as missing$`, func(ctx context.Context, name, scopeID string) error {
		return with(ctx, func(w *convScopeWorld) error {
			v, err := w.view(ctx, name)
			if err != nil || v.Scope != scopeID || !v.ScopeMissing {
				return fmt.Errorf("settings %+v, %w", v, err)
			}
			return nil
		})
	})
	step(sc, `^the choice of scope is refused with "([^"]+)"$`, func(ctx context.Context, code string) error {
		return with(ctx, func(w *convScopeWorld) error {
			if c, ok := errcode.As(w.chooseErr); !ok || string(c.Code) != code {
				return fmt.Errorf("choice: %w", w.chooseErr)
			}
			return nil
		})
	})
	step(sc, `^kleia\.db holds no settings for the conversation "([^"]+)"$`, func(ctx context.Context, name string) error {
		return with(ctx, func(w *convScopeWorld) error {
			id, err := w.conversation(name)
			if err != nil {
				return err
			}
			if _, found, err := w.db.ConversationSettings(ctx, id); err != nil || found {
				return fmt.Errorf("found in kleia.db: %v, %w", found, err)
			}
			if set, found, err := w.mem.ConversationSettings(ctx, id); err != nil || !found || set.Scope == "" {
				return fmt.Errorf("in memory: %+v, %v, %w", set, found, err)
			}
			return nil
		})
	})
	step(sc, `^the call is refused for invalid arguments$`, func(ctx context.Context) error {
		return with(ctx, func(w *convScopeWorld) error {
			if w.result.Status != command.StatusInvalidArgs {
				return fmt.Errorf("status %s: %s", w.result.Status, w.result.Note)
			}
			return nil
		})
	})
	step(sc, `^the knowledge\.search tool offers no scope argument$`, func(ctx context.Context) error {
		return with(ctx, func(*convScopeWorld) error {
			var schema struct {
				Properties           map[string]json.RawMessage `json:"properties"`
				AdditionalProperties *bool                      `json:"additionalProperties"`
			}
			if err := json.Unmarshal(knowledge.NewSearch(knowledge.SearchDeps{}).Spec().InputSchema, &schema); err != nil {
				return err
			}
			for p := range schema.Properties {
				if strings.Contains(strings.ToLower(p), "scope") {
					return fmt.Errorf("the schema has the argument %q", p)
				}
			}
			if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
				return errors.New("the schema accepts other arguments")
			}
			return nil
		})
	})
}

func (w *convScopeWorld) view(ctx context.Context, name string) (wails.ConversationSettingsView, error) {
	id, err := w.conversation(name)
	if err != nil {
		return wails.ConversationSettingsView{}, err
	}
	return w.service.Get(ctx, string(id)) //nolint:wrapcheck // test step
}
