package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/plugins/host"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// exportWorld runs several installed plugins on one registry and one
// security core (real policy, recording approver and journal), each behind
// a fake Wasm host whose guest is scripted in Go: it lists its tools and,
// on tools/call, calls the targets it was given through kleia.mcp (the
// host function the real host links), keeping each JSON-RPC answer. The
// model's call enters through registry.Execute with the chain [agent].
type exportWorld struct {
	plugins  map[string]*exportPlugin
	order    []string
	rules    []ports.PermissionRule
	refuse   bool
	reg      *registry.Registry
	core     *command.Core
	journal  *commandtest.Journal
	approver *commandtest.Approver
	running  map[string]*host.Plugin
	result   command.Result
	callErr  error
	called   bool
}

type exportPlugin struct {
	decl  installedPlugin
	guest *exportGuest
}

func (xw *exportWorld) declare(id string, tools []string) *exportPlugin {
	if xw.plugins == nil {
		xw.plugins = map[string]*exportPlugin{}
	}
	p := xw.plugins[id]
	if p == nil {
		p = &exportPlugin{decl: installedPlugin{id: id}, guest: &exportGuest{}}
		xw.plugins[id] = p
		xw.order = append(xw.order, id)
	}
	p.guest.tools = tools
	return p
}

// exporting declares a plugin listing tools and exporting one of them.
func (xw *exportWorld) exporting(id string, tools []string, export, visibility string) {
	p := xw.declare(id, tools)
	p.decl.exports = map[string]string{export: visibility}
}

// dependent declares a plugin depending on dep, whose one tool calls the
// targets through kleia.mcp (the modules capability links it).
func (xw *exportWorld) dependent(id, dep, tool string, targets ...string) {
	p := xw.declare(id, []string{tool})
	p.decl.capabilities = []string{"modules"}
	p.decl.dependencies = []string{dep}
	p.guest.targets = targets
}

func (xw *exportWorld) ensure() error {
	if xw.core != nil {
		return nil
	}
	pol, err := policy.New(xw.rules)
	if err != nil {
		return err
	}
	log := &commandtest.Log{}
	xw.journal = &commandtest.Journal{Log: log}
	xw.approver = &commandtest.Approver{Log: log}
	if xw.refuse {
		xw.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictRejected}, nil
		}
	}
	core, err := command.NewCore(command.Deps{Policy: pol, Approver: xw.approver, Journal: xw.journal})
	if err != nil {
		return err
	}
	xw.core = core
	xw.reg = registry.New()
	xw.running = map[string]*host.Plugin{}
	return nil
}

// start starts the plugins in the order given, each knowing every declared
// plugin as installed.
func (xw *exportWorld) start(ids ...string) error {
	if err := xw.ensure(); err != nil {
		return err
	}
	installed := make([]installedPlugin, 0, len(xw.order))
	for _, id := range xw.order {
		installed = append(installed, xw.plugins[id].decl)
	}
	for _, id := range ids {
		p := xw.plugins[id]
		if p == nil {
			return fmt.Errorf("plugin %s is not declared", id)
		}
		started, err := startInstalled(context.Background(), exportLinker{guest: p.guest}, xw.reg, xw.core, p.decl, installed)
		if err != nil {
			return fmt.Errorf("start %s: %w", id, err)
		}
		xw.running[id] = started
	}
	return nil
}

func (xw *exportWorld) stop(id string) error {
	p := xw.running[id]
	if p == nil {
		return fmt.Errorf("plugin %s is not running", id)
	}
	delete(xw.running, id)
	return p.Close(context.Background())
}

func (xw *exportWorld) close() {
	for id, p := range xw.running {
		_ = p.Close(context.Background())
		delete(xw.running, id)
	}
}

func (xw *exportWorld) modelCalls(agent, tool string) error {
	if xw.reg == nil {
		return errors.New("no plugin is running")
	}
	inv := command.Invocation{Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: agent}}}
	xw.result, xw.callErr = xw.reg.Execute(context.Background(), inv, ports.ToolCall{Name: tool, Args: json.RawMessage(`{}`)})
	xw.called = true
	return nil
}

func (xw *exportWorld) guestOf(id string) (*exportGuest, error) {
	p := xw.plugins[id]
	if p == nil {
		return nil, fmt.Errorf("plugin %s is not declared", id)
	}
	return p.guest, nil
}

func (xw *exportWorld) offered() ([]string, error) {
	if xw.reg == nil {
		return nil, errors.New("no plugin is running")
	}
	tools := xw.reg.Tools(context.Background(), "")
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	return names, nil
}

func agentThenPlugin(agent, plugin string) []ports.Caller {
	return []ports.Caller{{Kind: ports.CallerAgent, ID: agent}, {Kind: ports.CallerPlugin, ID: plugin}}
}

// exportReply is one JSON-RPC answer kleia.mcp gave the guest.
type exportReply struct {
	text string
	code int
	err  error
}

func (r exportReply) String() string {
	switch {
	case r.err != nil:
		return "host error " + r.err.Error()
	case r.code != 0:
		return "JSON-RPC error " + strconv.Itoa(r.code)
	default:
		return "text " + strconv.Quote(r.text)
	}
}

// exportGuest is a guest scripted in Go: initialize, tools/list of its
// tools, and tools/call answered "found" after calling each target through
// kleia.mcp.
type exportGuest struct {
	mu        sync.Mutex
	tools     []string
	targets   []string
	spec      ports.WasmGuestSpec
	toolCalls int
	replies   map[string]exportReply
	closed    bool
}

func (g *exportGuest) calls() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.toolCalls
}

func (g *exportGuest) reply(target string) (exportReply, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.replies[target]
	if !ok {
		return exportReply{}, fmt.Errorf("the guest did not get an answer for %s (it got %v)", target, g.replies)
	}
	return r, nil
}

func (g *exportGuest) Exchange(ctx context.Context, request []byte) ([]byte, error) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.Unmarshal(request, &req); err != nil {
		return nil, err
	}
	switch req.Method {
	case "initialize":
		return scriptResult(req.ID, map[string]any{})
	case "tools/list":
		tools := make([]any, 0, len(g.tools))
		for _, name := range g.tools {
			tools = append(tools, map[string]any{
				"name":        name,
				"description": name,
				"inputSchema": json.RawMessage(`{"type":"object"}`),
			})
		}
		return scriptResult(req.ID, map[string]any{"tools": tools})
	case "tools/call":
		g.mu.Lock()
		g.toolCalls++
		closed := g.closed
		g.mu.Unlock()
		if closed {
			return nil, errors.New("guest closed")
		}
		for _, target := range g.targets {
			r := g.callHost(ctx, target)
			g.mu.Lock()
			if g.replies == nil {
				g.replies = map[string]exportReply{}
			}
			g.replies[target] = r
			g.mu.Unlock()
		}
		return scriptResult(req.ID, map[string]any{"content": []map[string]string{{"type": "text", "text": "found"}}})
	default:
		return nil, fmt.Errorf("method %s", req.Method)
	}
}

// callHost is the guest's tools/call through kleia.mcp.
func (g *exportGuest) callHost(ctx context.Context, target string) exportReply {
	if g.spec.MCP == nil {
		return exportReply{err: errors.New("kleia.mcp is not linked")}
	}
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "tools/call",
		"params":  map[string]any{"name": target, "arguments": map[string]any{}},
	})
	if err != nil {
		return exportReply{err: err}
	}
	raw, err := g.spec.MCP(ctx, g.spec.PluginID, body)
	if err != nil {
		return exportReply{err: err}
	}
	var resp struct {
		Result *struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return exportReply{err: err}
	}
	switch {
	case resp.Error != nil:
		return exportReply{code: resp.Error.Code}
	case resp.Result != nil && len(resp.Result.Content) > 0:
		return exportReply{text: resp.Result.Content[0].Text}
	default:
		return exportReply{err: fmt.Errorf("answer %s", raw)}
	}
}

func (g *exportGuest) Close(context.Context) error {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
	return nil
}

type exportLinker struct{ guest *exportGuest }

func (l exportLinker) Compile(context.Context, []byte, uint64) (ports.WasmHostModule, error) {
	return exportModule(l), nil
}

type exportModule struct{ guest *exportGuest }

func (m exportModule) Instantiate(_ context.Context, spec ports.WasmGuestSpec) (ports.WasmGuest, error) {
	m.guest.mu.Lock()
	m.guest.spec = spec
	m.guest.closed = false
	m.guest.mu.Unlock()
	return m.guest, nil
}

func (m exportModule) Close(context.Context) error { return nil }

func registerExports(sc *godog.ScenarioContext, current func() *exportWorld) {
	step(sc, `^the plugin "([^"]*)" lists the tools "([^"]*)" and "([^"]*)" and exports "([^"]*)" to "([^"]*)"$`, func(id, a, b, export, visibility string) {
		current().exporting(id, []string{a, b}, export, visibility)
	})
	step(sc, `^the plugin "([^"]*)" lists the tool "([^"]*)" and exports it to "([^"]*)"$`, func(id, tool, visibility string) {
		current().exporting(id, []string{tool}, tool, visibility)
	})
	step(sc, `^the plugin "([^"]*)" depends on "([^"]*)" and its tool "([^"]*)" calls "([^"]*)"$`, func(id, dep, tool, target string) {
		current().dependent(id, dep, tool, target)
	})
	step(sc, `^the plugin "([^"]*)" depends on "([^"]*)" and its tool "([^"]*)" calls "([^"]*)" then "([^"]*)"$`, func(id, dep, tool, first, second string) {
		current().dependent(id, dep, tool, first, second)
	})
	step(sc, `^the rule for "([^"]*)" is "(auto|confirm|forbidden)"$`, func(tool, level string) {
		xw := current()
		xw.rules = append(xw.rules, ports.PermissionRule{Pattern: tool, Level: ports.PermissionLevel(level)})
	})
	step(sc, `^the user refuses every approval$`, func() {
		current().refuse = true
	})
	step(sc, `^only the plugin "([^"]*)" is running$`, func(id string) error {
		return current().start(id)
	})
	step(sc, `^the plugins "([^"]*)" and "([^"]*)" are running$`, func(a, b string) error {
		return current().start(a, b)
	})
	step(sc, `^the plugins "([^"]*)", "([^"]*)" and "([^"]*)" are running$`, func(a, b, c string) error {
		return current().start(a, b, c)
	})
	step(sc, `^the plugin "([^"]*)" has been stopped$`, func(id string) error {
		return current().stop(id)
	})
	step(sc, `^the model of the agent "([^"]*)" calls "([^"]*)"$`, func(agent, tool string) error {
		return current().modelCalls(agent, tool)
	})
	step(sc, `^the model's tool list leaves out "([^"]*)"$`, func(tool string) error {
		names, err := current().offered()
		if err != nil {
			return err
		}
		if slices.Contains(names, tool) {
			return fmt.Errorf("the model is offered %s (%v)", tool, names)
		}
		return nil
	})
	step(sc, `^the model's tool list includes "([^"]*)"$`, func(tool string) error {
		names, err := current().offered()
		if err != nil {
			return err
		}
		if !slices.Contains(names, tool) {
			return fmt.Errorf("the model is not offered %s (%v)", tool, names)
		}
		return nil
	})
	step(sc, `^the model gets the status "([^"]*)"$`, func(status string) error {
		xw := current()
		if !xw.called {
			return errors.New("the model called nothing")
		}
		if xw.callErr != nil {
			return xw.callErr
		}
		if string(xw.result.Status) != status {
			return fmt.Errorf("the model got %s (%q), want %s", xw.result.Status, xw.result.Text(), status)
		}
		return nil
	})
	step(sc, `^the guest of "([^"]*)" never received tools/call$`, func(id string) error {
		g, err := current().guestOf(id)
		if err != nil {
			return err
		}
		if n := g.calls(); n != 0 {
			return fmt.Errorf("the guest of %s received tools/call %d times", id, n)
		}
		return nil
	})
	step(sc, `^the guest of "([^"]*)" received the text "([^"]*)" from "([^"]*)"$`, func(id, text, target string) error {
		g, err := current().guestOf(id)
		if err != nil {
			return err
		}
		r, err := g.reply(target)
		if err != nil {
			return err
		}
		if r.err != nil || r.code != 0 || r.text != text {
			return fmt.Errorf("the guest of %s got %s from %s, want the text %q", id, r, target, text)
		}
		return nil
	})
	step(sc, `^the guest of "([^"]*)" received the JSON-RPC error (-?\d+) from "([^"]*)"$`, func(id string, code int, target string) error {
		g, err := current().guestOf(id)
		if err != nil {
			return err
		}
		r, err := g.reply(target)
		if err != nil {
			return err
		}
		if r.err != nil || r.code != code {
			return fmt.Errorf("the guest of %s got %s from %s, want the JSON-RPC error %d", id, r, target, code)
		}
		return nil
	})
	step(sc, `^the guest of "([^"]*)" received a JSON-RPC error from "([^"]*)"$`, func(id, target string) error {
		g, err := current().guestOf(id)
		if err != nil {
			return err
		}
		r, err := g.reply(target)
		if err != nil {
			return err
		}
		if r.err != nil || r.code == 0 {
			return fmt.Errorf("the guest of %s got %s from %s, want a JSON-RPC error", id, r, target)
		}
		return nil
	})
	step(sc, `^the journaled chain of "([^"]*)" is the agent "([^"]*)" then the plugin "([^"]*)"$`, func(tool, agent, plugin string) error {
		xw := current()
		if xw.journal == nil {
			return errors.New("nothing was journaled")
		}
		want := agentThenPlugin(agent, plugin)
		for _, e := range xw.journal.Entries() {
			if e.Tool == tool {
				if !slices.Equal(e.Chain, want) {
					return fmt.Errorf("the journal chain of %s is %+v, want %+v", tool, e.Chain, want)
				}
				return nil
			}
		}
		return fmt.Errorf("no journal entry for %s (%s)", tool, formatEntries(xw.journal.Entries()))
	})
	step(sc, `^the user was asked to approve "([^"]*)" for the agent "([^"]*)" then the plugin "([^"]*)"$`, func(tool, agent, plugin string) error {
		xw := current()
		if xw.approver == nil {
			return errors.New("no approval was asked")
		}
		want := agentThenPlugin(agent, plugin)
		var asked []string
		for _, req := range xw.approver.Requests() {
			if req.Tool == tool && slices.Equal(req.Chain, want) {
				return nil
			}
			asked = append(asked, fmt.Sprintf("%s %+v", req.Tool, req.Chain))
		}
		return fmt.Errorf("approvals asked %v, want %s for %+v", asked, tool, want)
	})
	step(sc, `^the user was not asked to approve "([^"]*)"$`, func(tool string) error {
		xw := current()
		if xw.approver == nil {
			return nil
		}
		for _, req := range xw.approver.Requests() {
			if req.Tool == tool {
				return fmt.Errorf("the user was asked to approve %s", tool)
			}
		}
		return nil
	})
	step(sc, `^the journal has no entry for "([^"]*)"$`, func(tool string) error {
		xw := current()
		if xw.journal == nil {
			return nil
		}
		for _, e := range xw.journal.Entries() {
			if e.Tool == tool {
				return fmt.Errorf("the journal recorded %s (%s)", tool, formatEntries(xw.journal.Entries()))
			}
		}
		return nil
	})
}
