package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Conversations source steps (E25-4, ADR 0066): the conversations go
// through history.History over a real SQLite store and the in-memory one of
// the incognito conversations, as the application stores them; the real
// SQLite index, the fake embedder, and the knowledge module's indexer with
// the conversations feed and the ConversationStore decorator of
// conversations_source_seam_test.go, at the clock of the scenario. A search
// is the model calling knowledge.search through the real security core, in
// the conversation the user is in.

// conversationsRescan is the periodic pass of the scenarios: the quiet
// delay of a conversation.
const conversationsRescan = time.Hour

type conversationsSourceWorld struct {
	dir      string
	store    *sqlite.Store
	hist     *history.History
	convs    ports.ConversationStore // the store as Kleia writes to it
	index    *sqlite.Knowledge
	embedder *embeddertest.Embedder
	ix       *knowledge.Indexer
	tools    *registry.Registry

	mu       sync.Mutex
	settings ports.KnowledgeSettings
	now      time.Time
	ids      map[string]ports.ConversationID // conversation title → id

	// The last search the user had Kleia run.
	conv   *ports.Conversation
	result ports.ToolResultPart
}

var csw *conversationsSourceWorld

func (w *conversationsSourceWorld) scopes() ports.KnowledgeSettings {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.settings
}

func (w *conversationsSourceWorld) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

func (w *conversationsSourceWorld) id(title string) (ports.ConversationID, error) {
	id, ok := w.ids[title]
	if !ok {
		return "", fmt.Errorf("no conversation %q was written", title)
	}
	return id, nil
}

// indexed returns the conversations the index holds.
func (w *conversationsSourceWorld) indexed(ctx context.Context) ([]string, error) {
	sources, err := w.index.Sources(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range sources {
		if s.Kind == ports.KnowledgeConversation {
			out = append(out, s.Ref)
		}
	}
	return out, nil
}

// tool builds knowledge.search, wrapped by the security core with the
// module's defaults, on the active scope.
func (w *conversationsSourceWorld) tool() error {
	if w.tools != nil {
		return nil
	}
	p, err := policy.WithDefaults(nil, knowledge.Defaults()...)
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	core, err := command.NewCore(command.Deps{
		Policy: p, Approver: &commandtest.Approver{Log: &commandtest.Log{}},
		Journal: &commandtest.Journal{Log: &commandtest.Log{}}, Timeout: agentToolTimeout,
	})
	if err != nil {
		return fmt.Errorf("core: %w", err)
	}
	cmd, err := core.Wrap(knowledge.NewSearch(searchExceptingCurrent(knowledge.SearchDeps{
		Index:    w.index,
		Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
		Scope:    func(context.Context) (ports.KnowledgeScope, error) { return scope.Active(w.scopes()), nil },
	})))
	if err != nil {
		return fmt.Errorf("wrap: %w", err)
	}
	tools := registry.New()
	if err := builtin.New(tools, builtin.Module{Manifest: knowledge.Manifest(), Commands: []*command.Command{cmd}}).
		Apply(ports.Settings{}); err != nil {
		return fmt.Errorf("modules: %w", err)
	}
	w.tools = tools
	return nil
}

// search has the model call knowledge.search for query in conv, then
// answer; it keeps what the model received.
func (w *conversationsSourceWorld) search(ctx context.Context, conv *ports.Conversation, query string) error {
	if err := w.tool(); err != nil {
		return err
	}
	args, err := json.Marshal(map[string]any{"query": query, "limit": 20})
	if err != nil {
		return err
	}
	llm := llmtest.New(
		llmtest.Calls("", llmtest.Call("k-1", knowledge.SearchName, string(args))),
		llmtest.Text("Here is what I found."),
	).WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: 200_000})
	a, err := agent.New(llm, w.tools, agent.Config{})
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	if err := a.Send(ctx, conv, "What did we say about "+query+"?"); err != nil {
		return fmt.Errorf("the message failed: %w", err)
	}
	req, ok := llm.LastRequest()
	if !ok {
		return errors.New("the model received nothing")
	}
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			if r, ok := p.(ports.ToolResultPart); ok && r.CallID == "k-1" {
				w.conv, w.result = conv, r
				return nil
			}
		}
	}
	return errors.New("the model received no knowledge result")
}

// results are the passages of the last search; none when it found nothing.
func (w *conversationsSourceWorld) results() ([]knowledge.Result, error) {
	if w.conv == nil {
		return nil, errors.New("the user had Kleia search nothing")
	}
	if w.result.IsError {
		return nil, fmt.Errorf("knowledge.search failed: %s", w.result.Content)
	}
	if len(w.result.Data) == 0 {
		return nil, nil
	}
	var data knowledge.Results
	if err := json.Unmarshal(w.result.Data, &data); err != nil {
		return nil, fmt.Errorf("knowledge.search data %s: %w", w.result.Data, err)
	}
	return data.Results, nil
}

// passageOf tells whether a result of the last search is a passage of the
// conversation id (any conversation, when id is empty) holding text.
func (w *conversationsSourceWorld) passageOf(id ports.ConversationID, text string) (bool, error) {
	results, err := w.results()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(results, func(r knowledge.Result) bool {
		return r.Kind == ports.KnowledgeConversation && (id == "" || r.Source == string(id)) && strings.Contains(r.Text, text)
	}), nil
}

// pastExchange is a past exchange of a conversation: what the user wrote, what
// a tool returned in between (none when empty), what the assistant answered.
type pastExchange struct {
	at                    time.Time
	user, tool, assistant string
}

// messages are the messages of the exchange, as the agent saves them.
func (e pastExchange) messages() []ports.Message {
	out := []ports.Message{{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: e.user}}, At: e.at}}
	if e.tool != "" {
		out = append(out,
			ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.ToolCallPart{
				ID: "t-1", Name: "web.read", Args: json.RawMessage(`{"url":"https://hotels.example.com"}`),
			}}, At: e.at.Add(10 * time.Second)},
			ports.Message{Role: ports.RoleTool, Parts: []ports.Part{ports.ToolResultPart{
				CallID: "t-1", Content: e.tool, Untrusted: true,
			}}, At: e.at.Add(20 * time.Second)},
		)
	}
	return append(out, ports.Message{
		Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: e.assistant}}, At: e.at.Add(time.Minute),
	})
}

// conversationsDay reads a day and a time of the scenario, in UTC.
func conversationsDay(day, at string) (time.Time, error) {
	t, err := time.Parse("2006-01-02 15:04", day+" "+at)
	if err != nil {
		return t, fmt.Errorf("date %s at %s: %w", day, at, err)
	}
	return t, nil
}

func initConversationsSource(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		csw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if csw == nil {
			return ctx, nil
		}
		if csw.index != nil {
			_ = csw.index.Close()
		}
		if csw.store != nil {
			_ = csw.store.Close()
		}
		_ = os.RemoveAll(csw.dir)
		return ctx, nil
	})
	world := func() (*conversationsSourceWorld, error) {
		if csw != nil {
			return csw, nil
		}
		dir, err := os.MkdirTemp("", "kleia-conversations-source-")
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		csw = &conversationsSourceWorld{
			dir:      dir,
			embedder: embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 64}),
			ids:      map[string]ports.ConversationID{},
		}
		return csw, nil
	}
	running := func() (*conversationsSourceWorld, error) {
		w, err := world()
		if err != nil {
			return nil, err
		}
		if w.ix == nil {
			return nil, errors.New("Kleia is not indexing: the Background starts it")
		}
		return w, nil
	}
	pass := func(ctx context.Context) error {
		w, err := running()
		if err != nil {
			return err
		}
		if err := w.ix.Run(ctx); err != nil {
			return fmt.Errorf("the pass failed: %w", err)
		}
		return nil
	}

	step(sc, `^the scope "([^"]+)" includes the conversations$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		id := strings.ToLower(name)
		if name == scope.DefaultName {
			id = scope.DefaultID
		}
		w.settings = ports.KnowledgeSettings{
			Scopes:       []ports.KnowledgeScope{{ID: id, Name: name, Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeConversation}}}},
			DefaultScope: id,
		}
		return scope.Validate(w.settings)
	})
	step(sc, `^Kleia indexes the conversations, with a periodic pass every hour$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.store, err = openStore(ctx, filepath.Join(w.dir, "kleia.db")); err != nil {
			return fmt.Errorf("opening the database: %w", err)
		}
		// The incognito conversations of the scenarios keep the History
		// switch in effect: they live in memory only (ADR 0036).
		settings := ports.Settings{Incognito: ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}}
		if w.hist, err = history.New(history.Deps{
			Persisted: w.store,
			Memory:    memstore.New(),
			Mode:      incognito.New(func() ports.Settings { return settings }),
			Now:       w.clock,
		}); err != nil {
			return fmt.Errorf("history: %w", err)
		}
		if w.index, err = sqlite.OpenKnowledge(ctx, filepath.Join(w.dir, "knowledge.db"), nil); err != nil {
			return err
		}
		w.ix = knowledge.New(withConversationsSource(knowledge.Deps{
			Index:    w.index,
			Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
			Sources:  func() []scope.FileSource { return scope.FileSources(w.scopes()) },
			Rescan:   conversationsRescan,
		}, w.hist, w.scopes, w.clock))
		w.convs = conversationsThroughKleia(w.hist, w.ix, w.index)
		return nil
	})
	step(sc, `^it is (\d{4}-\d{2}-\d{2}) at (\d{2}:\d{2}) for the conversations$`, func(day, at string) error {
		w, err := world()
		if err != nil {
			return err
		}
		now, err := conversationsDay(day, at)
		if err != nil {
			return err
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.now = now
		return nil
	})

	saved := func(ctx context.Context, title string, e pastExchange, tainted bool) error {
		w, err := running()
		if err != nil {
			return err
		}
		id := ports.ConversationID(strings.ReplaceAll(strings.ToLower(title), " ", "-"))
		msgs := e.messages()
		if err := w.convs.Save(ctx, ports.Conversation{
			ID: id, Title: title, Messages: msgs, Contaminated: tainted,
			CreatedAt: e.at, UpdatedAt: msgs[len(msgs)-1].At,
		}); err != nil {
			return fmt.Errorf("saving the conversation: %w", err)
		}
		w.ids[title] = id
		return nil
	}
	step(sc, `^the conversation "([^"]+)" where, on (\d{4}-\d{2}-\d{2}) at (\d{2}:\d{2}), the user wrote "([^"]+)" and the assistant answered "([^"]+)"(, tainted by a web page it read)?$`,
		func(ctx context.Context, title, day, at, user, assistant, tainted string) error {
			t, err := conversationsDay(day, at)
			if err != nil {
				return err
			}
			return saved(ctx, title, pastExchange{at: t, user: user, assistant: assistant}, tainted != "")
		})
	step(sc, `^the conversation "([^"]+)" where, on (\d{4}-\d{2}-\d{2}) at (\d{2}:\d{2}), the user wrote "([^"]+)", a tool returned "([^"]+)" and the assistant answered "([^"]+)"$`,
		func(ctx context.Context, title, day, at, user, tool, assistant string) error {
			t, err := conversationsDay(day, at)
			if err != nil {
				return err
			}
			return saved(ctx, title, pastExchange{at: t, user: user, tool: tool, assistant: assistant}, true)
		})
	step(sc, `^an incognito conversation where, on (\d{4}-\d{2}-\d{2}) at (\d{2}:\d{2}), the user wrote "([^"]+)" and the assistant answered "([^"]+)"$`,
		func(ctx context.Context, day, at, user, assistant string) error {
			w, err := running()
			if err != nil {
				return err
			}
			t, err := conversationsDay(day, at)
			if err != nil {
				return err
			}
			// Incognito stays on: the conversation is open, in memory.
			if err := w.hist.Activate(ctx); err != nil {
				return fmt.Errorf("turning incognito on: %w", err)
			}
			id := w.hist.Current()
			if !w.hist.IsIncognito(id) {
				return fmt.Errorf("the conversation %s is not incognito", id)
			}
			c, err := w.convs.Load(ctx, id)
			if err != nil {
				return fmt.Errorf("loading the incognito conversation: %w", err)
			}
			c.Messages = pastExchange{at: t, user: user, assistant: assistant}.messages()
			c.Title, c.CreatedAt, c.UpdatedAt = user, t, c.Messages[len(c.Messages)-1].At
			if err := w.convs.Save(ctx, c); err != nil {
				return fmt.Errorf("saving the incognito conversation: %w", err)
			}
			return nil
		})

	step(sc, `^the periodic pass (?:runs|ran) over the conversations$`, pass)
	step(sc, `^the periodic pass indexed the conversation "([^"]+)"$`, func(ctx context.Context, title string) error {
		if err := pass(ctx); err != nil {
			return err
		}
		id, err := csw.id(title)
		if err != nil {
			return err
		}
		held, err := csw.indexed(ctx)
		if err != nil {
			return err
		}
		if !slices.Contains(held, string(id)) {
			return fmt.Errorf("the conversation %q (%s) is not indexed after a pass: the index holds %v", title, id, held)
		}
		return nil
	})
	step(sc, `^the user deletes the past conversation "([^"]+)"$`, func(ctx context.Context, title string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		if _, err := w.convs.Delete(ctx, id); err != nil {
			return fmt.Errorf("deleting the conversation: %w", err)
		}
		return nil
	})
	step(sc, `^the user, back in the conversation "([^"]+)", has Kleia search the knowledge for "([^"]+)"$`,
		func(ctx context.Context, title, query string) error {
			w, err := running()
			if err != nil {
				return err
			}
			id, err := w.id(title)
			if err != nil {
				return err
			}
			c, err := w.convs.Load(ctx, id)
			if err != nil {
				return fmt.Errorf("opening the conversation: %w", err)
			}
			return w.search(ctx, &c, query)
		})
	step(sc, `^the user, in a new conversation, has Kleia search the knowledge for "([^"]+)"$`,
		func(ctx context.Context, query string) error {
			w, err := running()
			if err != nil {
				return err
			}
			return w.search(ctx, &ports.Conversation{ID: "new-conversation"}, query)
		})

	step(sc, `^a knowledge search from another conversation for "([^"]+)" finds first the conversation "([^"]+)", dated (\d{4}-\d{2}-\d{2}), its passage reading "([^"]+)"$`,
		func(ctx context.Context, query, title, day, text string) error {
			w, err := running()
			if err != nil {
				return err
			}
			id, err := w.id(title)
			if err != nil {
				return err
			}
			if err := w.search(ctx, &ports.Conversation{ID: "another-conversation"}, query); err != nil {
				return err
			}
			results, err := w.results()
			if err != nil {
				return err
			}
			if len(results) == 0 || results[0].Kind != ports.KnowledgeConversation || results[0].Source != string(id) ||
				!strings.Contains(results[0].Text, text) {
				return fmt.Errorf("a search for %q finds %+v (%s), not the conversation %s (%s) first reading %q",
					query, results, w.result.Content, title, id, text)
			}
			// The model reads where the passage comes from, and when.
			if !strings.Contains(w.result.Content, string(id)) || !strings.Contains(w.result.Content, day) {
				return fmt.Errorf("the model reads %q: no conversation %s dated %s", w.result.Content, id, day)
			}
			return nil
		})
	step(sc, `^no passage of the conversation "([^"]+)" reads "([^"]+)"$`, func(ctx context.Context, title, text string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		if err := w.search(ctx, &ports.Conversation{ID: "another-conversation"}, text); err != nil {
			return err
		}
		found, err := w.passageOf(id, text)
		if err != nil {
			return err
		}
		if found {
			return fmt.Errorf("the conversation %q reads %q in the index", title, text)
		}
		return nil
	})
	step(sc, `^no passage of any conversation reads "([^"]+)"$`, func(ctx context.Context, text string) error {
		w, err := running()
		if err != nil {
			return err
		}
		if err := w.search(ctx, &ports.Conversation{ID: "another-conversation"}, text); err != nil {
			return err
		}
		found, err := w.passageOf("", text)
		if err != nil {
			return err
		}
		if found {
			return fmt.Errorf("a conversation reads %q in the index", text)
		}
		return nil
	})
	step(sc, `^the index holds the conversation "([^"]+)"( and no other conversation)?$`, func(ctx context.Context, title, only string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		held, err := w.indexed(ctx)
		if err != nil {
			return err
		}
		if !slices.Contains(held, string(id)) || (only != "" && len(held) != 1) {
			return fmt.Errorf("the index holds the conversations %v, not the conversation %q (%s)%s", held, title, id, only)
		}
		return nil
	})
	step(sc, `^the index holds nothing of the conversation "([^"]+)"(, without waiting for a pass)?$`, func(ctx context.Context, title, _ string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		held, err := w.indexed(ctx)
		if err != nil {
			return err
		}
		if slices.Contains(held, string(id)) {
			return fmt.Errorf("the conversation %q (%s) is indexed", title, id)
		}
		return nil
	})
	step(sc, `^the search finds the conversation "([^"]+)"$`, func(title string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		found, err := w.passageOf(id, "")
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("the search finds no passage of the conversation %q (%s): %s", title, id, w.result.Content)
		}
		return nil
	})
	step(sc, `^the search finds no passage of the conversation "([^"]+)"$`, func(title string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(title)
		if err != nil {
			return err
		}
		found, err := w.passageOf(id, "")
		if err != nil {
			return err
		}
		if found {
			return fmt.Errorf("the search, run in the conversation %q, returns its own passage: %s", title, w.result.Content)
		}
		return nil
	})
	step(sc, `^the new conversation is tainted by the knowledge search$`, func() error {
		w, err := running()
		if err != nil {
			return err
		}
		if w.conv == nil || !w.conv.Contaminated || !w.result.Untrusted {
			return fmt.Errorf("the result is untrusted %v, the conversation tainted %v", w.result.Untrusted, w.conv != nil && w.conv.Contaminated)
		}
		return nil
	})
}
