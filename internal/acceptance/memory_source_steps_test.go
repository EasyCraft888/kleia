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
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Memory source steps (E25-5, ADR 0066): Kleia's memories in the real
// SQLite database, the real SQLite index, the fake embedder, and the
// knowledge module's indexer running in the background as cmd/assistant
// starts it, with the memory feed, the MemoryStore decorator and the
// incognito-aware memory tools of memory_source_seam_test.go. The model
// saves through memory.save, wrapped by the real security core and called
// by the agent on a scripted model (llmtest); the tool block is what the
// agent event carries to the interface. The user deletes a memory through
// the Wails MemoryService and edits the scopes through the Wails
// KnowledgeService, on a real configuration file. The search is the
// knowledge.search tool on the active scope.

type memorySourceWorld struct {
	dir       string
	now       time.Time
	config    *yamlconfig.Store
	db        *sqlite.Store
	memories  ports.MemoryStore // the store as Kleia writes to it
	list      *wails.MemoryService
	section   *wails.KnowledgeService
	index     *sqlite.Knowledge
	embedder  *embeddertest.Embedder
	ix        *knowledge.Indexer
	stop      context.CancelFunc
	incognito *incognitotest.Incognito
	agent     *agent.Agent
	llm       *llmtest.LLM
	events    []wails.AgentEvent
	calls     int
	ids       map[string]string // memory text → id, once saved
}

var msw *memorySourceWorld

func (w *memorySourceWorld) settings() ports.KnowledgeSettings {
	return w.config.Current().Knowledge
}

// id is the id of the memory saved with this text, kept once known: a
// deleted memory keeps it.
func (w *memorySourceWorld) id(ctx context.Context, text string) (string, error) {
	if id, ok := w.ids[text]; ok {
		return id, nil
	}
	all, err := w.db.ListMemories(ctx, ports.AnyProject)
	if err != nil {
		return "", err
	}
	for _, m := range all {
		if m.Text == text {
			w.ids[text] = string(m.ID)
			return string(m.ID), nil
		}
	}
	return "", fmt.Errorf("no memory reads %q", text)
}

// search calls knowledge.search on the active scope, as the model does.
func (w *memorySourceWorld) search(ctx context.Context, query string) ([]knowledge.Result, error) {
	h := knowledge.NewSearch(knowledge.SearchDeps{
		Index:    w.index,
		Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
		Scope:    func(context.Context) (ports.KnowledgeScope, error) { return scope.Active(w.settings()), nil },
	})
	args, err := json.Marshal(map[string]any{"query": query, "limit": 20})
	if err != nil {
		return nil, err
	}
	out, err := h.Run(ctx, args)
	if err != nil {
		return nil, fmt.Errorf("knowledge.search: %w", err)
	}
	if len(out.Data) == 0 {
		return nil, fmt.Errorf("knowledge.search found nothing: %s", out.Text)
	}
	var data knowledge.Results
	if err := json.Unmarshal(out.Data, &data); err != nil {
		return nil, fmt.Errorf("knowledge.search data: %w", err)
	}
	return data.Results, nil
}

// indexedMemories are the refs of the memories the index holds.
func (w *memorySourceWorld) indexedMemories(ctx context.Context) ([]string, error) {
	sources, err := w.index.Sources(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range sources {
		if s.Kind == ports.KnowledgeMemory {
			out = append(out, s.Ref)
		}
	}
	return out, nil
}

// saveThroughModel scripts the model to save text, then has the user send
// a message: memory.save runs through the security core.
func (w *memorySourceWorld) saveThroughModel(ctx context.Context, text string) error {
	w.calls++
	w.llm.Push(
		llmtest.Calls("", llmtest.Call(fmt.Sprintf("save-%d", w.calls), memorySaveTool, `{"text":`+quote(text)+`}`)),
		llmtest.Text("Noted."),
	)
	conv := &ports.Conversation{ID: ports.ConversationID(fmt.Sprintf("conversation-%d", w.calls))}
	if err := w.agent.Send(ctx, conv, "Remember: "+text); err != nil {
		return fmt.Errorf("the conversation failed: %w", err)
	}
	return nil
}

// saveCall is the tool block of the last memory.save, as the interface
// receives it.
func (w *memorySourceWorld) saveCall() (*wails.ToolCallEvent, error) {
	for i := len(w.events) - 1; i >= 0; i-- {
		e := w.events[i]
		if e.Kind == "tool_call_finished" && e.ToolCall != nil && e.ToolCall.Name == memorySaveTool {
			return e.ToolCall, nil
		}
	}
	return nil, errors.New("no memory.save reached the tool block")
}

func initMemorySource(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		msw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if msw == nil {
			return ctx, nil
		}
		if msw.stop != nil {
			msw.stop()
			// A pass on a cancelled context waits for the running one, then
			// stops at once: the index is no longer used when it closes.
			done, cancel := context.WithCancel(ctx)
			cancel()
			_ = msw.ix.Run(done)
		}
		if msw.index != nil {
			_ = msw.index.Close()
		}
		if msw.db != nil {
			_ = msw.db.Close()
		}
		_ = os.RemoveAll(msw.dir)
		return ctx, nil
	})
	running := func() (*memorySourceWorld, error) {
		if msw == nil || msw.ix == nil {
			return nil, errors.New("Kleia is not indexing its memory: the Background starts it")
		}
		return msw, nil
	}

	step(sc, `^Kleia's memories are saved at "([^"]+)"$`, func(at string) error {
		now, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("clock %q: %w", at, err)
		}
		dir, err := os.MkdirTemp("", "kleia-memory-source-")
		if err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		root, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		msw = &memorySourceWorld{
			dir:       root,
			now:       now,
			config:    yamlconfig.New(filepath.Join(root, "config.yaml")),
			embedder:  embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 64}),
			incognito: incognitotest.New(),
			ids:       map[string]string{},
		}
		return nil
	})
	step(sc, `^Kleia indexes its memory in the background, with a periodic pass every hour$`, func(ctx context.Context) error {
		w := msw
		if w == nil {
			return errors.New("no clock: the Background sets it first")
		}
		if _, err := w.config.Load(ctx); err != nil {
			return err
		}
		// One scope, the default one, empty: a scenario adds the memory.
		s := w.config.Current()
		s.Knowledge.Scopes = []ports.KnowledgeScope{{ID: scope.DefaultID, Name: scope.DefaultName}}
		s.Knowledge.DefaultScope = scope.DefaultID
		if err := w.config.Save(s); err != nil {
			return err
		}
		var err error
		if w.db, err = openStore(ctx, filepath.Join(w.dir, "kleia.db")); err != nil {
			return fmt.Errorf("database: %w", err)
		}
		app := appdirs.In(filepath.Join(w.dir, appdirs.Name))
		if w.index, err = sqlite.OpenKnowledge(ctx, app.Knowledge, nil); err != nil {
			return err
		}
		w.ix = knowledge.New(withMemorySource(knowledge.Deps{
			Index:     w.index,
			Embedder:  func() (ports.Embedder, error) { return w.embedder, nil },
			Sources:   func() []scope.FileSource { return scope.FileSources(w.settings()) },
			Protected: app.Protected(),
			Rescan:    notesRescan,
		}, w.db, w.settings))
		w.memories = memoriesThroughKleia(w.db, w.ix, w.index)
		w.list = wails.NewMemoryService(w.memories)
		// Every action of the section starts a pass, as knowledgeSaved does.
		w.section = wails.NewKnowledgeService(wails.KnowledgeDeps{
			Store:    w.config,
			Applied:  func(ports.Settings) { w.ix.Trigger() },
			Indexed:  w.index.Sources,
			Progress: w.ix.Progress,
		})

		// memory.save and memory.search, wrapped once by the core with the
		// default rules of the composition root, offered to the agent.
		rules, err := memoryPolicy(w.config.Current().Permissions)
		if err != nil {
			return err
		}
		core, err := command.NewCore(command.Deps{
			Incognito: w.incognito, Policy: rules, Approver: &commandtest.Approver{Log: &commandtest.Log{}},
			Journal: &commandtest.Journal{Log: &commandtest.Log{}}, Timeout: agentToolTimeout,
		})
		if err != nil {
			return fmt.Errorf("core: %w", err)
		}
		tools := registry.New()
		for _, h := range memoryTools(w.memories, func() time.Time { return w.now }, w.incognito) {
			c, err := core.Wrap(h)
			if err != nil {
				return err
			}
			if err := tools.Register(c); err != nil {
				return err
			}
		}
		w.llm = llmtest.New().WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: 200_000})
		hub := agent.NewHub(func(conv ports.ConversationID, e agent.Event) {
			w.events = append(w.events, wails.NewAgentEvent(conv, e))
		})
		if w.agent, err = agent.New(w.llm, tools, agent.Config{}, agent.WithHub(hub)); err != nil {
			return fmt.Errorf("agent: %w", err)
		}

		run, stop := context.WithCancel(context.WithoutCancel(ctx))
		w.stop = stop
		w.ix.Start(run)
		return nil
	})

	step(sc, `^the scope "([^"]+)" includes the memory$`, func(name string) error {
		w, err := running()
		if err != nil {
			return err
		}
		s := w.config.Current()
		i := slices.IndexFunc(s.Knowledge.Scopes, func(k ports.KnowledgeScope) bool { return k.Name == name })
		if i < 0 {
			return fmt.Errorf("no scope %q", name)
		}
		s.Knowledge.Scopes[i].Sources = append(s.Knowledge.Scopes[i].Sources, ports.KnowledgeScopeSource{Kind: ports.KnowledgeMemory})
		if err := scope.Validate(s.Knowledge); err != nil {
			return err
		}
		return w.config.Save(s)
	})
	step(sc, `^the memory "([^"]+)" is indexed$`, func(ctx context.Context, text string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.memories.SaveMemory(ctx, ports.Memory{Text: text, CreatedAt: w.now})
		if err != nil {
			return fmt.Errorf("saving the memory: %w", err)
		}
		w.ids[text] = string(id)
		if err := w.ix.Run(ctx); err != nil {
			return fmt.Errorf("the pass failed: %w", err)
		}
		held, err := w.indexedMemories(ctx)
		if err != nil {
			return err
		}
		if !slices.Contains(held, string(id)) {
			return fmt.Errorf("the memory %q (%s) is not indexed after a pass: the index holds the memories %q", text, id, held)
		}
		return nil
	})
	step(sc, `^the memory "([^"]+)" was saved while no scope included the memory$`, func(ctx context.Context, text string) error {
		w, err := running()
		if err != nil {
			return err
		}
		if scope.Includes(w.settings(), ports.KnowledgeMemory) {
			return errors.New("a scope includes the memory")
		}
		if _, err := w.memories.SaveMemory(ctx, ports.Memory{Text: text, CreatedAt: w.now}); err != nil {
			return fmt.Errorf("saving the memory: %w", err)
		}
		return nil
	})
	step(sc, `^the user is in an incognito conversation$`, func(ctx context.Context) error {
		w, err := running()
		if err != nil {
			return err
		}
		return w.incognito.Activate(ctx)
	})

	// Actions.
	step(sc, `^the model saves the memory "([^"]+)" during a conversation$`, func(ctx context.Context, text string) error {
		w, err := running()
		if err != nil {
			return err
		}
		return w.saveThroughModel(ctx, text)
	})
	step(sc, `^the user adds the memory to the scope "([^"]+)" in the settings$`, func(name string) error {
		w, err := running()
		if err != nil {
			return err
		}
		i := slices.IndexFunc(w.settings().Scopes, func(s ports.KnowledgeScope) bool { return s.Name == name })
		if i < 0 {
			return fmt.Errorf("no scope %q", name)
		}
		if err := w.section.AddScopeKind(w.settings().Scopes[i].ID, ports.KnowledgeMemory); err != nil {
			return fmt.Errorf("the section refused to add the memory: %w", err)
		}
		return nil
	})
	step(sc, `^the user deletes the memory "([^"]+)" in the memory settings$`, func(ctx context.Context, text string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(ctx, text)
		if err != nil {
			return err
		}
		return w.list.Delete(ctx, id)
	})

	// Outcomes.
	step(sc, `^a knowledge search for "([^"]+)" finds first the memory "([^"]+)"$`, func(ctx context.Context, query, text string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(ctx, text)
		if err != nil {
			return err
		}
		// A save through Kleia, or a change of the scopes, asked for a
		// pass: it runs in the background, the periodic one being an hour
		// away.
		return settle(func() error {
			results, err := w.search(ctx, query)
			if err != nil {
				return err
			}
			if len(results) == 0 || results[0].Kind != ports.KnowledgeMemory || results[0].Source != id ||
				!strings.Contains(results[0].Text, text) {
				return fmt.Errorf("a search for %q finds %+v, not first the memory %s reading %q", query, results, id, text)
			}
			return nil
		})
	})
	step(sc, `^the section lists the memory in the scope "([^"]+)", with no reference and no rule$`, func(ctx context.Context, name string) error {
		w, err := running()
		if err != nil {
			return err
		}
		view, err := w.section.Get(ctx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(view.Scopes, func(s wails.KnowledgeScopeView) bool { return s.Name == name })
		if i < 0 {
			return fmt.Errorf("the section shows no scope %q: %+v", name, view.Scopes)
		}
		listed := slices.ContainsFunc(view.Scopes[i].Sources, func(src wails.KnowledgeSourceView) bool {
			return src.Kind == ports.KnowledgeMemory && src.Path == "" && len(src.Excluded) == 0
		})
		if !listed {
			return fmt.Errorf("the scope %q lists %+v, not the memory", name, view.Scopes[i].Sources)
		}
		saved, _ := scope.Find(w.settings(), view.Scopes[i].ID)
		for _, src := range saved.Sources {
			if src.Kind == ports.KnowledgeMemory && (src.Ref != "" || len(src.Include) > 0 || len(src.Exclude) > 0) {
				return fmt.Errorf("the memory is saved with a reference or a rule: %+v", src)
			}
		}
		return nil
	})
	step(sc, `^the index holds nothing of the memory "([^"]+)", without waiting for a pass$`, func(ctx context.Context, text string) error {
		w, err := running()
		if err != nil {
			return err
		}
		id, err := w.id(ctx, text)
		if err != nil {
			return err
		}
		held, err := w.indexedMemories(ctx)
		if err != nil {
			return err
		}
		if slices.Contains(held, id) {
			return fmt.Errorf("the memory %q (%s) was deleted, the index still holds it", text, id)
		}
		return nil
	})
	step(sc, `^the tool block of the save shows the error code "([^"]+)"$`, func(code string) error {
		w, err := running()
		if err != nil {
			return err
		}
		call, err := w.saveCall()
		if err != nil {
			return err
		}
		if call.Error == nil || string(call.Error.Code) != code {
			return fmt.Errorf("memory.save reached the tool block as %+v (error %+v), want the error code %q", call, call.Error, code)
		}
		return nil
	})
	step(sc, `^the memory list in the settings is empty$`, func(ctx context.Context) error {
		w, err := running()
		if err != nil {
			return err
		}
		rows, err := w.list.List(ctx)
		if err != nil {
			return err
		}
		if len(rows) != 0 {
			return fmt.Errorf("the memory list shows %+v", rows)
		}
		return nil
	})
	step(sc, `^after a pass, the index holds no memory$`, func(ctx context.Context) error {
		w, err := running()
		if err != nil {
			return err
		}
		if err := w.ix.Run(ctx); err != nil {
			return fmt.Errorf("the pass failed: %w", err)
		}
		held, err := w.indexedMemories(ctx)
		if err != nil {
			return err
		}
		if len(held) != 0 {
			return fmt.Errorf("the index holds the memories %q", held)
		}
		return nil
	})
}
