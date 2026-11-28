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
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Memory module steps (E9-4): the memory module wired as the composition
// root wires it. The memories live in the real SQLite database, in a
// temporary folder. The real security core wraps memory.save and
// memory.search once; the real built-in catalog registers them while the
// settings enable the module; the agent runs a scripted model (llmtest).
// The memory list of the settings is the Wails MemoryService, reached
// directly, as the interface reaches it: its JSON is the wire contract.

// Tools and module of E9-4.
const (
	memorySaveTool   = "memory.save"
	memorySearchTool = "memory.search"
	memoryModuleID   = "memory"
)

// memoryViewJSON is a row of the memory list, as the frontend receives it:
// the JSON of wails.MemoryView.
type memoryViewJSON struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
}

// memoryDelivery is what E9-4 delivers to the composition root: the memory
// module (its manifest and its two tools, wrapped by the core) and the
// memory list of the settings.
type memoryDelivery struct {
	module builtin.Module
	list   func(ctx context.Context) (any, error)
	remove func(ctx context.Context, id string) error
}

// deliverMemory is the only place the steps reach E9-4's code. Once it
// exists, its body becomes, in substance:
//
//	var cmds []*command.Command
//	for _, h := range memory.New(store, now, incognito, conversations, nil) { // memory.save, memory.search
//		c, err := core.Wrap(h)
//		if err != nil {
//			return memoryDelivery{}, err
//		}
//		cmds = append(cmds, c)
//	}
//	svc := wails.NewMemoryService(store)
//	return memoryDelivery{
//		module: builtin.Module{Manifest: memory.Manifest(), Commands: cmds},
//		list:   func(ctx context.Context) (any, error) { return svc.List(ctx) },
//		remove: svc.Delete,
//	}, nil
func deliverMemory(core *command.Core, store *sqlite.Store, now func() time.Time) (memoryDelivery, error) {
	var cmds []*command.Command
	// Never incognito here: memory_source_steps_test.go covers it (E25-5).
	for _, h := range memory.New(store, now, incognitotest.New(), nil, nil) { // memory.save, memory.search
		c, err := core.Wrap(h)
		if err != nil {
			return memoryDelivery{}, err
		}
		cmds = append(cmds, c)
	}
	svc := wails.NewMemoryService(store)
	return memoryDelivery{
		module: builtin.Module{Manifest: memory.Manifest(), Commands: cmds},
		list:   func(ctx context.Context) (any, error) { return svc.List(ctx) },
		remove: svc.Delete,
	}, nil
}

// memoryWorld is the state of a memory scenario.
type memoryWorld struct {
	dir       string
	db        *sqlite.Store
	config    *yamlconfig.Store
	settings  *wails.SettingsService
	approver  *commandtest.Approver
	tools     *registry.Registry
	llm       *llmtest.LLM
	agent     *agent.Agent
	conv      *ports.Conversation
	memory    memoryDelivery
	now       time.Time
	calls     int   // tool calls scripted so far, to number their ids
	earlier   int   // earlier conversations, to name them
	applyErr  error // a failure to apply saved settings to the registry
	deleteErr error // the outcome of the user's last deletion
}

// mem is the current scenario's world, built by its first step.
var mem *memoryWorld

func initMemory(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		mem = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if mem != nil {
			if mem.db != nil {
				_ = mem.db.Close()
			}
			_ = os.RemoveAll(mem.dir)
		}
		return ctx, nil // the step error is already reported: returning it would merge it again
	})

	// The clock and the settings.
	step(sc, `^Kleia's clock reads "([^"]+)"$`, func(ctx context.Context, at string) error {
		now, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("clock %q: %w", at, err)
		}
		_, err = memWorld(ctx, now)
		return err
	})
	step(sc, `^the user disabled the memory module in the settings$`, func(ctx context.Context) error {
		err := mem.settings.SaveModuleConfig(ctx, memoryModuleID, json.RawMessage(`{}`), false)
		return errors.Join(err, mem.applyErr)
	})
	step(sc, `^the conversation is already tainted by external content$`, func() error {
		// A conversation reopened after the model read an email or a web
		// page: the taint is persisted with it.
		mem.conv.Contaminated = true
		return nil
	})

	// The model.
	step(sc, `^the model saved the memory "([^"]+)" in an earlier conversation$`, func(ctx context.Context, text string) error {
		w := mem
		w.earlier++
		earlier := &ports.Conversation{ID: ports.ConversationID(fmt.Sprintf("earlier-%d", w.earlier))}
		w.llm.Push(w.turn(memorySaveTool, `{"text":`+quote(text)+`}`), llmtest.Text("I will remember it."))
		if err := w.agent.Send(ctx, earlier, "Remember: "+text); err != nil {
			return fmt.Errorf("the earlier conversation failed: %w", err)
		}
		return nil
	})
	step(sc, `^the model searches its memory for "([^"]+)" then answers "([^"]+)"$`, func(query, answer string) error {
		w := mem
		w.llm.Push(w.turn(memorySearchTool, `{"query":`+quote(query)+`}`), llmtest.Text(answer))
		return nil
	})
	step(sc, `^the model saves the memory "([^"]+)" then answers "([^"]+)"$`, func(text, answer string) error {
		w := mem
		w.llm.Push(w.turn(memorySaveTool, `{"text":`+quote(text)+`}`), llmtest.Text(answer))
		return nil
	})
	step(sc, `^the model saves the memory "([^"]+)", saves it again, then answers "([^"]+)"$`, func(text, answer string) error {
		w := mem
		args := `{"text":` + quote(text) + `}`
		w.llm.Push(w.turn(memorySaveTool, args), w.turn(memorySaveTool, args), llmtest.Text(answer))
		return nil
	})

	// Actions.
	step(sc, `^the user tells Kleia "([^"]+)"$`, func(ctx context.Context, text string) error {
		return mem.send(ctx, text)
	})
	step(sc, `^the user deletes the memory "([^"]+)" from the memory list$`, func(ctx context.Context, text string) error {
		rows, err := mem.list(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Text == text {
				return mem.memory.remove(ctx, r.ID)
			}
		}
		return fmt.Errorf("the memory list does not show %q: %+v", text, rows)
	})
	step(sc, `^the user deletes the memory with the id "([^"]+)"$`, func(ctx context.Context, id string) error {
		mem.deleteErr = mem.memory.remove(ctx, id)
		return nil
	})

	// Outcomes: what the model receives.
	step(sc, `^the model receives these memories, numbered in order:$`, func(table *godog.Table) error {
		r, err := mem.lastResult(memorySearchTool)
		if err != nil {
			return err
		}
		if r.IsError {
			return fmt.Errorf("the memory search failed: %q", r.Content)
		}
		at := 0
		for i, row := range table.Rows {
			line := fmt.Sprintf("%d. %s", i+1, row.Cells[0].Value)
			n := strings.Index(r.Content[at:], line)
			if n < 0 {
				return fmt.Errorf("memory %d not found (in order) in what the model received:\n%s\nwant: %s", i+1, r.Content, line)
			}
			at += n + len(line)
		}
		if extra := fmt.Sprintf("%d. ", len(table.Rows)+1); strings.Contains(r.Content[at:], extra) {
			return fmt.Errorf("the model received more than %d memories:\n%s", len(table.Rows), r.Content)
		}
		return nil
	})
	step(sc, `^the model is told "([^"]+)" for each save$`, func(text string) error {
		results := mem.results(memorySaveTool)
		if len(results) == 0 {
			return errors.New("the model received no result of memory.save")
		}
		for i, r := range results {
			if r.IsError || strings.TrimSpace(r.Content) != text {
				return fmt.Errorf("save %d told the model %q (error = %v), want %q", i+1, r.Content, r.IsError, text)
			}
		}
		return nil
	})
	step(sc, `^on the user's next message, a memory search for "([^"]+)" tells the model "([^"]+)"$`,
		func(ctx context.Context, query, text string) error {
			w := mem
			w.llm.Push(w.turn(memorySearchTool, `{"query":`+quote(query)+`}`), llmtest.Text("Nothing found."))
			if err := w.send(ctx, "What do you know about it?"); err != nil {
				return err
			}
			r, err := w.lastResult(memorySearchTool)
			if err != nil {
				return err
			}
			if r.IsError || strings.TrimSpace(r.Content) != text {
				return fmt.Errorf("the search told the model %q (error = %v), want %q", r.Content, r.IsError, text)
			}
			return nil
		})
	step(sc, `^on the user's next message, the model is offered neither "([^"]+)" nor "([^"]+)"$`,
		func(ctx context.Context, a, b string) error {
			w := mem
			w.llm.Push(llmtest.Text("Ready."))
			if err := w.send(ctx, "And now?"); err != nil {
				return err
			}
			req, ok := w.llm.LastRequest()
			if !ok {
				return errors.New("the model was not called for the next message")
			}
			if offers(req, a) || offers(req, b) {
				return fmt.Errorf("the next message offers %v to the model", toolNames(req))
			}
			return nil
		})

	// Outcomes: confirmation.
	step(sc, `^no confirmation was asked to the user$`, func() error {
		if reqs := mem.approver.Requests(); len(reqs) != 0 {
			return fmt.Errorf("%d confirmation(s) asked: %+v", len(reqs), reqs)
		}
		return nil
	})
	step(sc, `^saving the memory asked the user because the conversation is tainted, offering the scopes ((?:"[^"]+"(?:, | and )?)+)$`,
		func(list string) error {
			req, err := mem.onlyApproval()
			if err != nil {
				return err
			}
			want := asScopes(quotedWords(list))
			if req.Tool != memorySaveTool || req.Reason != ports.ReasonContaminated || !req.Contaminated ||
				!slices.Equal(req.Scopes, want) {
				return fmt.Errorf("confirmation for %s, reason %q, scopes %q; want %s, tainted conversation, %q",
					req.Tool, req.Reason, req.Scopes, memorySaveTool, want)
			}
			return nil
		})
	step(sc, `^the confirmation shows the text "([^"]+)"$`, func(text string) error {
		req, err := mem.onlyApproval()
		if err != nil {
			return err
		}
		var args struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(req.Args, &args); err != nil || args.Text != text {
			return fmt.Errorf("the confirmation shows %s, want the text %q (%w)", req.Args, text, err)
		}
		return nil
	})

	// Outcomes: the memory list.
	listShows := func(ctx context.Context, table *godog.Table) error {
		return mem.expectList(ctx, table)
	}
	step(sc, `^the memory list shows exactly:$`, listShows)
	step(sc, `^once the user approved, the memory list shows exactly:$`, listShows)
	step(sc, `^the deletion fails with the error code "([^"]+)" for the id "([^"]+)"$`, func(code, id string) error {
		if mem.deleteErr == nil {
			return errors.New("the deletion succeeded")
		}
		coded := wails.Classify(mem.deleteErr)
		if string(coded.Code) != code || coded.Params["id"] != id {
			return fmt.Errorf("the deletion failed with %q %v, want %q with the id %q", coded.Code, coded.Params, code, id)
		}
		return nil
	})
}

// memWorld builds what the composition root builds at startup: database,
// core with its default rules, registry, built-in catalog, settings,
// agent, and the memory list.
func memWorld(ctx context.Context, now time.Time) (*memoryWorld, error) {
	dir, err := os.MkdirTemp("", "kleia-memory")
	if err != nil {
		return nil, err
	}
	w := &memoryWorld{
		dir:      dir,
		config:   yamlconfig.New(filepath.Join(dir, "config.yaml")),
		approver: &commandtest.Approver{Log: &commandtest.Log{}},
		tools:    registry.New(),
		conv:     &ports.Conversation{ID: "conversation"},
		now:      now,
	}
	mem = w
	if _, err := w.config.Load(ctx); err != nil {
		return nil, err
	}
	if w.db, err = openStore(ctx, filepath.Join(dir, "kleia.db")); err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	rules, err := memoryPolicy(w.config.Current().Permissions)
	if err != nil {
		return nil, err
	}
	core, err := command.NewCore(command.Deps{
		Policy: rules, Approver: w.approver,
		Journal: &commandtest.Journal{Log: &commandtest.Log{}}, Timeout: agentToolTimeout,
		Grants: &commandtest.Grants{Perms: &commandtest.Permissions{}},
	})
	if err != nil {
		return nil, fmt.Errorf("core: %w", err)
	}
	if w.memory, err = deliverMemory(core, w.db, func() time.Time { return w.now }); err != nil {
		return nil, err
	}
	modules := builtin.New(w.tools, w.memory.module)
	if err := modules.Apply(w.config.Current()); err != nil {
		return nil, fmt.Errorf("modules at startup: %w", err)
	}
	vault := &mutableSecrets{values: map[ports.SecretRef]string{}}
	w.settings = wails.NewSettingsService(w.config, vault, func(s ports.Settings) {
		if p, err := memoryPolicy(s.Permissions); err == nil {
			core.SetPolicy(p)
		}
		w.applyErr = errors.Join(w.applyErr, modules.Apply(s))
	}, modules)
	w.llm = llmtest.New().WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: 200_000})
	w.agent, err = agent.New(w.llm, w.tools, agent.Config{})
	if err != nil {
		return nil, fmt.Errorf("agent: %w", err)
	}
	return w, nil
}

// memoryPolicy is the policy of the composition root (corePolicy in
// cmd/assistant): the user's rules, then ask_user, memory.save and
// memory.search Automatic by default.
func memoryPolicy(rules []ports.PermissionRule) (*policy.Policy, error) {
	p, err := policy.WithDefaults(rules,
		ports.PermissionRule{Pattern: askuser.Name, Level: ports.LevelAuto},
		ports.PermissionRule{Pattern: memorySaveTool, Level: ports.LevelAuto},
		ports.PermissionRule{Pattern: memorySearchTool, Level: ports.LevelAuto},
	)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	return p, nil
}

func (w *memoryWorld) turn(tool, args string) llmtest.Turn {
	w.calls++
	return llmtest.Calls("", llmtest.Call(fmt.Sprintf("memory-%d", w.calls), tool, args))
}

func (w *memoryWorld) send(ctx context.Context, text string) error {
	if err := w.agent.Send(ctx, w.conv, text); err != nil {
		return fmt.Errorf("the message %q failed: %w", text, err)
	}
	return nil
}

// results returns the results of this tool the model received in the
// current conversation, in the order of the calls.
func (w *memoryWorld) results(tool string) []ports.ToolResultPart {
	req, ok := w.llm.LastRequest()
	if !ok {
		return nil
	}
	names := map[string]string{}
	var out []ports.ToolResultPart
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			switch p := p.(type) {
			case ports.ToolCallPart:
				names[p.ID] = p.Name
			case ports.ToolResultPart:
				if names[p.CallID] == tool {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

func (w *memoryWorld) lastResult(tool string) (ports.ToolResultPart, error) {
	results := w.results(tool)
	if len(results) == 0 {
		return ports.ToolResultPart{}, fmt.Errorf("the model received no result of %s", tool)
	}
	return results[len(results)-1], nil
}

func (w *memoryWorld) onlyApproval() (ports.ApprovalRequest, error) {
	reqs := w.approver.Requests()
	if len(reqs) != 1 {
		return ports.ApprovalRequest{}, fmt.Errorf("%d confirmations asked, want 1: %+v", len(reqs), reqs)
	}
	return reqs[0], nil
}

// list reads the memory list as the interface receives it.
func (w *memoryWorld) list(ctx context.Context) ([]memoryViewJSON, error) {
	out, err := w.memory.list(ctx)
	if err != nil {
		return nil, fmt.Errorf("the memory list failed: %w", err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("the memory list: %w", err)
	}
	var rows []memoryViewJSON
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("the memory list %s: %w", raw, err)
	}
	return rows, nil
}

// expectList checks the memory list holds exactly the rows of the table
// (columns "text" and "saved at"), in any order, each with an id.
func (w *memoryWorld) expectList(ctx context.Context, table *godog.Table) error {
	rows, err := w.list(ctx)
	if err != nil {
		return err
	}
	var want, got []string
	for _, row := range table.Rows[1:] {
		at, err := time.Parse(time.RFC3339, row.Cells[1].Value)
		if err != nil {
			return fmt.Errorf("saved at %q: %w", row.Cells[1].Value, err)
		}
		want = append(want, row.Cells[0].Value+" @ "+at.UTC().Format(time.RFC3339))
	}
	for _, r := range rows {
		if r.ID == "" {
			return fmt.Errorf("the memory %q has no id", r.Text)
		}
		got = append(got, r.Text+" @ "+r.CreatedAt.UTC().Format(time.RFC3339))
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		return fmt.Errorf("the memory list shows %q, want %q", got, want)
	}
	return nil
}
