package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/modules/websearch"
	"github.com/easycraft/kleia/internal/modules/websearch/brave"
	"github.com/easycraft/kleia/internal/modules/websearch/searxng"
	"github.com/easycraft/kleia/internal/modules/websearch/tavily"
	"github.com/easycraft/kleia/internal/modules/websearch/webpage"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Web search module steps (E9-2): the websearch module wired as the
// composition root wires it. The real security core (policy, Command,
// registry) wraps websearch.search once; the settings service saves the
// module page and, through its applied callback, updates the policy and has
// the real built-in catalog (internal/modules/builtin) register or
// unregister the tool, without rebuilding the agent. The
// agent runs a scripted model (llmtest); the Tavily adapter reads its key
// from the in-memory vault and replays cassettes through the transport of
// the E9-1 world (webSearch), so the E9-1 provider steps apply here too.

// webSearchToolName is the tool of the websearch module.
const webSearchToolName = "websearch.search"

// webSearchModuleID is the module, and the prefix of its tools.
const webSearchModuleID = "websearch"

// searchModuleWorld is the state of a web search module scenario.
type searchModuleWorld struct {
	dir      string
	store    *yamlconfig.Store
	settings *wails.SettingsService
	approver *commandtest.Approver
	tools    *registry.Registry
	llm      *llmtest.LLM
	agent    *agent.Agent
	conv     *ports.Conversation
	calls    int   // tool calls scripted so far, to number their ids
	applyErr error // a failure to apply saved settings to the registry

	mu     sync.Mutex
	events []wails.AgentEvent
}

// searchModule is the current scenario's world, built by its first step.
var searchModule *searchModuleWorld

func initWebSearchModule(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		searchModule = nil
		return ctx, nil
	})
	// The hook reports only its own failure: returning the step's error
	// would have godog repeat it in the report.
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if searchModule != nil {
			_ = os.RemoveAll(searchModule.dir)
		}
		return ctx, nil
	})

	// The user's settings.
	step(sc, `^the permission of "([^"]+)" is "([^"]+)" in the settings$`, func(pattern, level string) error {
		w, err := moduleWorld()
		if err != nil {
			return err
		}
		err = w.settings.SavePermissions([]wails.PermissionView{{Pattern: pattern, Level: level}})
		return errors.Join(err, w.applyErr)
	})
	step(sc, `^the user (?:enabled|enables) the web search module in the settings with the API key "([^"]+)"$`,
		func(ctx context.Context, key string) error {
			return enableWebSearch(ctx, `{"api_key":`+quote(key)+`}`)
		})
	step(sc, `^the user enabled the web search module in the settings without an API key$`,
		func(ctx context.Context) error {
			return enableWebSearch(ctx, `{}`)
		})
	step(sc, `^the user never enabled the web search module$`, func() error {
		w, err := moduleWorld()
		if err != nil {
			return err
		}
		if _, set := w.store.Current().Modules[webSearchModuleID]; set {
			return errors.New("the settings already hold the web search module")
		}
		return nil
	})

	// The model.
	step(sc, `^the model searches the web for "([^"]+)" then answers "([^"]+)"$`, func(query, answer string) error {
		w, err := moduleWorld()
		if err != nil {
			return err
		}
		w.llm.Push(w.searchTurn(query), llmtest.Text(answer))
		return nil
	})
	step(sc, `^the model searches the web for "([^"]+)", then for "([^"]+)", then answers "([^"]+)"$`,
		func(first, second, answer string) error {
			w, err := moduleWorld()
			if err != nil {
				return err
			}
			w.llm.Push(w.searchTurn(first), w.searchTurn(second), llmtest.Text(answer))
			return nil
		})
	step(sc, `^the model only replies "([^"]+)"$`, func(text string) error {
		w, err := moduleWorld()
		if err != nil {
			return err
		}
		w.llm.Push(llmtest.Text(text))
		return nil
	})

	// Actions.
	// "the user asks Kleia" is shared with the email scenarios: see
	// initEmailTools.
	step(sc, `^the user already exchanged a message with Kleia$`, func(ctx context.Context) error {
		w, err := moduleWorld()
		if err != nil {
			return err
		}
		w.llm.Push(llmtest.Text("Hello."))
		return w.send(ctx, "Hello")
	})

	// Outcomes: what the model receives and is offered.
	step(sc, `^the model receives these search results, numbered in order:$`, func(table *godog.Table) error {
		return searchModule.expectSearchResults(table)
	})
	step(sc, `^the model is told the search failed with "([^"]+)"$`, func(text string) error {
		return searchModule.expectSearchFailure(text)
	})
	step(sc, `^the model was not offered the tool "([^"]+)"$`, func(name string) error {
		reqs := searchModule.llm.Requests()
		if len(reqs) == 0 {
			return errors.New("the model was never called")
		}
		for i, req := range reqs {
			if offers(req, name) {
				return fmt.Errorf("request %d offers %s to the model: %v", i+1, name, toolNames(req))
			}
		}
		return nil
	})
	step(sc, `^the model is offered the tool "([^"]+)" on the user's next message$`, func(ctx context.Context, name string) error {
		w := searchModule
		w.llm.Push(llmtest.Text("Ready."))
		if err := w.send(ctx, "And now?"); err != nil {
			return err
		}
		req, ok := w.llm.LastRequest()
		if !ok {
			return errors.New("the model was not called for the next message")
		}
		if !offers(req, name) {
			return fmt.Errorf("the next message offers %v to the model, without %s", toolNames(req), name)
		}
		return nil
	})

	// Outcomes: contamination and confirmation.
	step(sc, `^the conversation is tainted$`, func() error {
		if !searchModule.conv.Contaminated {
			return errors.New("the conversation is not tainted")
		}
		return nil
	})
	step(sc, `^the first search ran without asking the user$`, func() error {
		if n := len(searchModule.searches()); n < 2 {
			return fmt.Errorf("%d search(es) ran, want two", n)
		}
		// Before the results taint the conversation, only the user's rule
		// could ask: any validation asked by the configuration is the first.
		for _, req := range searchModule.approver.Requests() {
			if req.Reason == ports.ReasonPolicy {
				return fmt.Errorf("a search asked the user because of the configuration: %+v", req)
			}
		}
		return nil
	})
	step(sc, `^the second search asked the user because the conversation is tainted, offering only the scope "([^"]+)"$`,
		func(word string) error {
			reqs := searchModule.approver.Requests()
			if len(reqs) != 1 {
				return fmt.Errorf("%d validations asked, want 1 for the second search", len(reqs))
			}
			req := reqs[0]
			scope, err := lookup(map[string]ports.Scope{"once": ports.ScopeOnce, "session": ports.ScopeSession}, "scope", word)
			if err != nil {
				return err
			}
			if req.Tool != webSearchToolName || req.Reason != ports.ReasonContaminated ||
				!slices.Equal(req.Scopes, []ports.Scope{scope}) {
				return fmt.Errorf("validation for %s, reason %q, scopes %q; want %s, tainted conversation, only %q",
					req.Tool, req.Reason, req.Scopes, webSearchToolName, scope)
			}
			return nil
		})

	// Outcomes: the interface and the settings.
	step(sc, `^the interface shows the search as failed with the error code "([^"]+)"$`, func(code string) error {
		for _, e := range searchModule.recorded() {
			if e.Kind != "tool_call_finished" || e.ToolCall == nil || e.ToolCall.Name != webSearchToolName {
				continue
			}
			call := e.ToolCall
			if call.Status != string(command.StatusFailed) || call.Error == nil || string(call.Error.Code) != code {
				return fmt.Errorf("tool block %+v, want a failure with the code %q", call, code)
			}
			return nil
		}
		return fmt.Errorf("no tool block finished for %s", webSearchToolName)
	})
	step(sc, `^the settings list the module "([^"]+)" as (enabled|disabled), its secret field "([^"]+)" kept in the keychain under "([^"]+)"$`,
		func(ctx context.Context, id, state, field, ref string) error {
			w := searchModule
			for _, v := range w.settings.Modules(ctx) {
				if v.ID != id {
					continue
				}
				if v.Enabled != (state == "enabled") {
					return fmt.Errorf("module %s enabled = %v, want %s", id, v.Enabled, state)
				}
				if stored, ok := v.Secrets["/"+field]; !ok || !stored {
					return fmt.Errorf("secret fields %v, want %q stored", v.Secrets, field)
				}
				if got, err := webSearch.vault.Get(ctx, ports.SecretRef(ref)); err != nil || got == "" {
					return fmt.Errorf("keychain entry %q: %q, %w", ref, got, err)
				}
				if data, err := os.ReadFile(w.store.Path()); err != nil || strings.Contains(string(data), "tvly-") {
					return fmt.Errorf("configuration file holds the key (or is unreadable: %w):\n%s", err, data)
				}
				return nil
			}
			return fmt.Errorf("the settings do not list the module %q", id)
		})
}

// moduleWorld builds, at the scenario's first step, what the composition
// root builds at startup: core, registry, settings, agent.
func moduleWorld() (*searchModuleWorld, error) {
	if searchModule != nil {
		return searchModule, nil
	}
	dir, err := os.MkdirTemp("", "kleia-websearch")
	if err != nil {
		return nil, err
	}
	w := &searchModuleWorld{
		dir:      dir,
		store:    yamlconfig.New(filepath.Join(dir, "config.yaml")),
		approver: &commandtest.Approver{Log: &commandtest.Log{}},
		tools:    registry.New(),
		conv:     &ports.Conversation{ID: "conversation"},
	}
	searchModule = w
	if _, err := w.store.Load(context.Background()); err != nil {
		return nil, err
	}
	core, err := command.NewCore(command.Deps{
		Policy: mustPolicy(w.store.Current().Permissions), Approver: w.approver,
		Journal: &commandtest.Journal{Log: &commandtest.Log{}}, Timeout: agentToolTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("core: %w", err)
	}
	provider, err := tavily.New(webSearch.vault, tavily.Config{
		APIKey:     module.SecretRef(webSearchModuleID, "/api_key"),
		HTTPClient: &http.Client{Transport: webSearch.transport, Timeout: providerTimeout},
	})
	if err != nil {
		return nil, fmt.Errorf("tavily adapter: %w", err)
	}
	// The provider is picked from the saved settings on every search, as the
	// composition root does (E9-6).
	webConfig := func() websearch.Config {
		return websearch.ParseConfig(w.store.Current().Modules[webSearchModuleID].Config)
	}
	braveSearch, err := brave.New(webSearch.vault, brave.Config{
		APIKey:     module.SecretRef(webSearchModuleID, "/brave_api_key"),
		HTTPClient: &http.Client{Transport: webSearch.transport, Timeout: providerTimeout},
	})
	if err != nil {
		return nil, fmt.Errorf("brave adapter: %w", err)
	}
	searx, err := searxng.New(searxng.Config{
		BaseURL:    func() string { return webConfig().SearXNGURL },
		HTTPClient: &http.Client{Transport: webSearch.transport, Timeout: providerTimeout},
	})
	if err != nil {
		return nil, fmt.Errorf("searxng adapter: %w", err)
	}
	search, err := core.Wrap(websearch.NewSelecting(webConfig, websearch.Providers{Brave: braveSearch, Tavily: provider, SearXNG: searx}))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", webSearchToolName, err)
	}
	// The page reader (E9-7) replays its pages through the same transport;
	// its literal-address checks are the real ones.
	fetch, err := core.Wrap(websearch.NewFetch(webpage.New(webpage.Config{
		HTTPClient: &http.Client{Transport: webSearch.transport, Timeout: providerTimeout},
	})))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", websearch.FetchName, err)
	}
	modules := builtin.New(w.tools, builtin.Module{Manifest: websearch.Manifest(), Commands: []*command.Command{search, fetch}})
	if err := modules.Apply(w.store.Current()); err != nil {
		return nil, fmt.Errorf("modules at startup: %w", err)
	}
	w.settings = wails.NewSettingsService(w.store, webSearch.vault, func(s ports.Settings) {
		if p, err := policy.New(s.Permissions); err == nil {
			core.SetPolicy(p)
		}
		w.applyErr = errors.Join(w.applyErr, modules.Apply(s))
	}, modules)
	w.llm = llmtest.New().WithCapabilities(ports.Capabilities{Tools: true, ContextWindow: 200_000})
	hub := agent.NewHub(w.record)
	w.agent, err = agent.New(w.llm, w.tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return nil, fmt.Errorf("agent: %w", err)
	}
	return w, nil
}

// enableWebSearch saves the web search module page of the settings,
// enabled, with this configuration.
func enableWebSearch(ctx context.Context, config string) error {
	w, err := moduleWorld()
	if err != nil {
		return err
	}
	err = w.settings.SaveModuleConfig(ctx, webSearchModuleID, json.RawMessage(config), true)
	return errors.Join(err, w.applyErr)
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (w *searchModuleWorld) searchTurn(query string) llmtest.Turn {
	w.calls++
	return llmtest.Calls("", llmtest.Call(fmt.Sprintf("search-%d", w.calls), webSearchToolName,
		`{"query":`+quote(query)+`}`))
}

func (w *searchModuleWorld) send(ctx context.Context, text string) error {
	if err := w.agent.Send(ctx, w.conv, text); err != nil {
		return fmt.Errorf("the message %q failed: %w", text, err)
	}
	return nil
}

func (w *searchModuleWorld) record(conv ports.ConversationID, e agent.Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.events = append(w.events, wails.NewAgentEvent(conv, e))
}

func (w *searchModuleWorld) recorded() []wails.AgentEvent {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.events)
}

// searches returns the results of websearch.search the model received, in
// the order of the calls, as the last request to the model carries them.
func (w *searchModuleWorld) searches() []ports.ToolResultPart {
	return w.toolResults(webSearchToolName)
}

// toolResults are the results of this tool the model received, in order.
func (w *searchModuleWorld) toolResults(tool string) []ports.ToolResultPart {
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

func (w *searchModuleWorld) lastSearch() (ports.ToolResultPart, error) {
	results := w.searches()
	if len(results) == 0 {
		return ports.ToolResultPart{}, fmt.Errorf("the model received no result of %s", webSearchToolName)
	}
	return results[len(results)-1], nil
}

// expectSearchResults checks the numbered blocks of the search result:
// "n. <title>", "Source: <url>", "<snippet>", in the order of the table.
func (w *searchModuleWorld) expectSearchResults(table *godog.Table) error {
	r, err := w.lastSearch()
	if err != nil {
		return err
	}
	if r.IsError {
		return fmt.Errorf("the search failed: %q", r.Content)
	}
	at := 0
	for i, row := range table.Rows[1:] {
		block := fmt.Sprintf("%d. %s\nSource: %s\n%s", i+1, row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value)
		n := strings.Index(r.Content[at:], block)
		if n < 0 {
			return fmt.Errorf("result %d not found (in order) in what the model received:\n%s\nwant the block:\n%s",
				i+1, r.Content, block)
		}
		at += n + len(block)
	}
	if extra := fmt.Sprintf("\n%d. ", len(table.Rows)); strings.Contains(r.Content[at:], extra) {
		return fmt.Errorf("the model received more than %d results:\n%s", len(table.Rows)-1, r.Content)
	}
	return nil
}

// expectSearchFailure checks the search failed, the model being told why in
// this text, and nothing of the provider's own error.
func (w *searchModuleWorld) expectSearchFailure(text string) error {
	r, err := w.lastSearch()
	if err != nil {
		return err
	}
	if !r.IsError || !strings.Contains(r.Content, text) {
		return fmt.Errorf("the model received %q (error = %v), want a failure saying %q", r.Content, r.IsError, text)
	}
	if strings.Contains(r.Content, string(module.SecretRef(webSearchModuleID, "/api_key"))) {
		return fmt.Errorf("the model received the keychain reference: %q", r.Content)
	}
	return nil
}

func offers(req ports.Request, name string) bool {
	return slices.Contains(toolNames(req), name)
}

func toolNames(req ports.Request) []string {
	names := make([]string, 0, len(req.Tools))
	for _, t := range req.Tools {
		names = append(names, t.Name)
	}
	return names
}

// Set and Delete make the in-memory vault of the E9-1 world the keychain of
// the settings service too.
func (s *mutableSecrets) Set(_ context.Context, ref ports.SecretRef, v string) error {
	s.set(ref, v)
	return nil
}

func (s *mutableSecrets) Delete(_ context.Context, ref ports.SecretRef) error {
	s.remove(ref)
	return nil
}
