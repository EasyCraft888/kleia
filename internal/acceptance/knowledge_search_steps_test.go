package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// knowledge.search steps (E16-7): the tool wrapped by the real security
// core with the composition root's defaults, registered by the built-in
// catalog, over the real SQLite index filled with fake vectors; the agent
// runs a scripted model.

type knowledgeSearchWorld struct {
	dir      string
	index    *sqlite.Knowledge
	embedder *embeddertest.Embedder
	rules    []ports.PermissionRule
	approver *commandtest.Approver
	journal  *commandtest.Journal
	tools    *registry.Registry
	llm      *llmtest.LLM
	conv     *ports.Conversation
	turns    []llmtest.Turn
	result   command.Result
	err      error
	built    bool
	// scope is the active scope (E23-4); nil is the default scope holding
	// /Users/me/Notes, the folder of the E16-7 files.
	scope *ports.KnowledgeScope
}

var ksw *knowledgeSearchWorld

func (w *knowledgeSearchWorld) build() error {
	if w.built {
		return nil
	}
	w.built = true
	p, err := policy.WithDefaults(w.rules, knowledge.Defaults()...)
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	core, err := command.NewCore(command.Deps{Policy: p, Approver: w.approver, Journal: w.journal, Timeout: agentToolTimeout})
	if err != nil {
		return fmt.Errorf("core: %w", err)
	}
	cmd, err := core.Wrap(knowledge.NewSearch(knowledge.SearchDeps{
		Index: w.index, Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
		Scope: func(context.Context) (ports.KnowledgeScope, error) {
			if w.scope != nil {
				return *w.scope, nil
			}
			return scope.Default([]string{"/Users/me/Notes"}), nil
		},
	}))
	if err != nil {
		return fmt.Errorf("wrap: %w", err)
	}
	if err := builtin.New(w.tools, builtin.Module{Manifest: knowledge.Manifest(), Commands: []*command.Command{cmd}}).
		Apply(ports.Settings{}); err != nil {
		return fmt.Errorf("modules: %w", err)
	}
	return nil
}

func initKnowledgeSearch(sc *godog.ScenarioContext) {
	initScopedSearch(sc)
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		ksw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if ksw != nil {
			_ = ksw.index.Close()
			_ = os.RemoveAll(ksw.dir)
		}
		return ctx, nil
	})
	world := func(ctx context.Context) (*knowledgeSearchWorld, error) {
		if ksw != nil {
			return ksw, nil
		}
		dir, err := os.MkdirTemp("", "kleia-knowledge-search-")
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		idx, err := sqlite.OpenKnowledge(ctx, filepath.Join(dir, "knowledge.db"), nil)
		if err != nil {
			return nil, err
		}
		emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 64})
		if _, err := idx.SetModel(ctx, emb.Model()); err != nil {
			return nil, err
		}
		ksw = &knowledgeSearchWorld{
			dir: dir, index: idx, embedder: emb,
			approver: &commandtest.Approver{Log: &commandtest.Log{}},
			journal:  &commandtest.Journal{Log: &commandtest.Log{}},
			tools:    registry.New(), conv: &ports.Conversation{ID: "conversation"},
		}
		return ksw, nil
	}

	step(sc, `^the indexed file "([^"]+)" holds the passages:$`, func(ctx context.Context, ref string, table *godog.Table) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		var chunks []ports.KnowledgeChunk
		for _, row := range table.Rows {
			t := row.Cells[0].Value
			chunks = append(chunks, ports.KnowledgeChunk{Text: t, Vector: embeddertest.Vector(t, 64)})
		}
		return w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: ref}}, chunks)
	})
	step(sc, `^the user's rule sets "([^"]+)" to "([^"]+)"$`, func(ctx context.Context, pattern, level string) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		w.rules = append(w.rules, ports.PermissionRule{Pattern: pattern, Level: ports.PermissionLevel(level)})
		return nil
	})
	step(sc, `^the model searches the knowledge for "([^"]+)", (\d+) passages at most, then answers "([^"]+)"$`,
		func(ctx context.Context, q string, limit int, answer string) error {
			w, err := world(ctx)
			if err != nil {
				return err
			}
			args, _ := json.Marshal(map[string]any{"query": q, "limit": limit})
			w.turns = append(w.turns, llmtest.Calls("", llmtest.Call("k-1", knowledge.SearchName, string(args))), llmtest.Text(answer))
			return nil
		})
	step(sc, `^the user writes to Kleia "([^"]+)"$`, func(ctx context.Context, text string) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		if err := w.build(); err != nil {
			return err
		}
		w.llm = llmtest.New(w.turns...).WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: 200_000})
		a, err := agent.New(w.llm, w.tools, agent.Config{})
		if err != nil {
			return fmt.Errorf("agent: %w", err)
		}
		if err := a.Send(ctx, w.conv, text); err != nil {
			return fmt.Errorf("the message failed: %w", err)
		}
		return nil
	})
	step(sc, `^the knowledge search is called with the arguments (.+)$`, func(ctx context.Context, args string) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		if err := w.build(); err != nil {
			return err
		}
		w.result, w.err = w.tools.Execute(ctx, command.Invocation{Conversation: "conversation"},
			ports.ToolCall{ID: "k-1", Name: knowledge.SearchName, Args: json.RawMessage(args)})
		return nil
	})

	lastResult := func(w *knowledgeSearchWorld) (ports.ToolResultPart, error) {
		req, ok := w.llm.LastRequest()
		if !ok {
			return ports.ToolResultPart{}, errors.New("the model received nothing")
		}
		for _, m := range req.Messages {
			for _, p := range m.Parts {
				if r, ok := p.(ports.ToolResultPart); ok && r.CallID == "k-1" {
					return r, nil
				}
			}
		}
		return ports.ToolResultPart{}, errors.New("the model received no knowledge result")
	}
	step(sc, `^the model receives the knowledge result:$`, func(ctx context.Context, doc *godog.DocString) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		r, err := lastResult(w)
		if err != nil {
			return err
		}
		if r.Content != doc.Content {
			return fmt.Errorf("result:\n%s", r.Content)
		}
		return nil
	})
	step(sc, `^the result view receives (\d+) passages, the first from "([^"]+)"$`, func(ctx context.Context, n int, ref string) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		r, err := lastResult(w)
		if err != nil {
			return err
		}
		var data knowledge.Results
		if err := json.Unmarshal(r.Data, &data); err != nil {
			return fmt.Errorf("data %s: %w", r.Data, err)
		}
		if len(data.Results) != n || data.Results[0].Source != ref || data.Results[0].Text == "" {
			return fmt.Errorf("data %s", r.Data)
		}
		return nil
	})
	step(sc, `^no confirmation was asked for the knowledge search$`, func(ctx context.Context) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		if reqs := w.approver.Requests(); len(reqs) != 0 {
			return fmt.Errorf("%d confirmations asked", len(reqs))
		}
		return nil
	})
	step(sc, `^the knowledge search asked the user first$`, func(ctx context.Context) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		reqs := w.approver.Requests()
		if len(reqs) != 1 || reqs[0].Tool != knowledge.SearchName {
			return fmt.Errorf("confirmations %+v", reqs)
		}
		return nil
	})
	step(sc, `^the journal records "([^"]+)" as run automatically$`, func(ctx context.Context, tool string) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		for _, e := range w.journal.Entries() {
			if e.Tool == tool && e.Decision == ports.DecisionAuto {
				return nil
			}
		}
		return fmt.Errorf("journal %+v", w.journal.Entries())
	})
	step(sc, `^the conversation is tainted by the knowledge search$`, func(ctx context.Context) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		r, err := lastResult(w)
		if err != nil {
			return err
		}
		if !w.conv.Contaminated || !r.Untrusted {
			return fmt.Errorf("contaminated %v, result untrusted %v", w.conv.Contaminated, r.Untrusted)
		}
		return nil
	})
	step(sc, `^the registry offers "([^"]+)", read-only, with an untrusted output$`, func(ctx context.Context, name string) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		if err := w.build(); err != nil {
			return err
		}
		for _, t := range w.tools.Tools(context.Background(), "") {
			if t.Name == name {
				h := knowledge.NewSearch(knowledge.SearchDeps{})
				if e := h.Effects(); e.Impact != command.ReadOnly || e.Output != command.Untrusted {
					return fmt.Errorf("effects %+v", e)
				}
				return nil
			}
		}
		return fmt.Errorf("%s is not offered", name)
	})
	step(sc, `^the knowledge search fails with the code "([^"]+)"$`, func(ctx context.Context, code string) error {
		w, err := world(ctx)
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("the call failed outside the core: %w", w.err)
		}
		// The code the interface shows for the tool block.
		got, failed := wails.ToolErrorCode(w.result.Status)
		if !failed || string(got) != code {
			return fmt.Errorf("status %s, code %s (%s)", w.result.Status, got, w.result.Note)
		}
		return nil
	})
}
