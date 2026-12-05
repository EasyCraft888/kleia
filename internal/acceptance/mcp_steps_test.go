package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/easycraft/kleia/internal/adapters/mcpcatalog"
	"github.com/easycraft/kleia/internal/adapters/mcpclient"
	"github.com/easycraft/kleia/internal/adapters/mcpclient/mcpoauthtest"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// fakeMCP is an MCP server of the SDK, in the test process, reached over an
// in-memory transport: no subprocess, no network.
type fakeMCP struct {
	id        string
	transport string
	server    *mcp.Server
	schemas   map[string]json.RawMessage
	cancelled chan struct{} // a blocking call saw its cancellation
	reached   chan struct{} // a call reached the server

	mu       sync.Mutex
	session  *mcp.ServerSession
	calls    []fakeMCPCall
	block    map[string]bool
	failAt   string // "start" or "handshake": every start fails there
	failNext int    // the next starts fail at the handshake
}

type fakeMCPCall struct {
	tool string
	args json.RawMessage
}

func newFakeMCP(id, transport string) *fakeMCP {
	return &fakeMCP{
		id: id, transport: transport,
		server:    mcp.NewServer(&mcp.Implementation{Name: id, Version: "1"}, nil),
		schemas:   map[string]json.RawMessage{},
		cancelled: make(chan struct{}, 1),
		reached:   make(chan struct{}, 1),
		block:     map[string]bool{},
	}
}

func (f *fakeMCP) add(tool, description string, schema json.RawMessage) {
	f.schemas[tool] = schema
	f.server.AddTool(&mcp.Tool{Name: tool, Description: description, InputSchema: schema},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			f.mu.Lock()
			f.calls = append(f.calls, fakeMCPCall{tool: tool, args: req.Params.Arguments})
			blocks := f.block[tool]
			f.mu.Unlock()
			select {
			case f.reached <- struct{}{}:
			default:
			}
			if blocks {
				<-ctx.Done()
				select {
				case f.cancelled <- struct{}{}:
				default:
				}
				return nil, ctx.Err()
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: tool + " answered"}}}, nil
		})
}

func (f *fakeMCP) config() ports.MCPServerConfig {
	c := ports.MCPServerConfig{ID: f.id, Transport: f.transport, Enabled: true}
	if f.transport == ports.MCPStdio {
		c.Command = f.id + "-mcp"
	} else {
		c.URL = "https://" + f.id + ".example/mcp"
	}
	return c
}

// mcpClock records the restart delays; they elapse only when the scenario
// says so.
type mcpClock struct {
	mu      sync.Mutex
	waits   []time.Duration
	pending []chan time.Time
}

func (c *mcpClock) Now() time.Time { return time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC) }

func (c *mcpClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.waits = append(c.waits, d)
	c.pending = append(c.pending, ch)
	return ch
}

func (c *mcpClock) fire() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ch := range c.pending {
		ch <- c.Now()
	}
	fired := len(c.pending) > 0
	c.pending = nil
	return fired
}

type mcpWorld struct {
	order    []string
	fakes    map[string]*fakeMCP
	clock    *mcpClock
	limit    time.Duration
	approver *commandtest.Approver
	tools    *registry.Registry
	manager  *mcpclient.Manager
	finished []agent.ToolCallFinished
	conv     ports.Conversation

	mu        sync.Mutex
	endpoints map[string]mcpclient.Endpoint
	starts    map[string]int

	dir     string
	store   *yamlconfig.Store
	secrets *lockedKeychain
	service *wails.MCPService

	// OAuth (ADR 0044)
	oauth     *mcpoauthtest.Server
	browser   *mcpoauthtest.Browser
	port      int                    // redirect port of the user's own client
	timeout   time.Duration          // of a sign-in
	signInErr error                  // the last sign-in
	session   string                 // the session of the last sign-in, as stored
	missing   map[string]bool        // runtimes not on the PATH
	refusal   error                  // the last refused preset
	kleia     mcpclient.KleiaClients // Kleia's own OAuth clients linked into the build
}

func newMCPWorld() *mcpWorld {
	return &mcpWorld{
		fakes: map[string]*fakeMCP{}, clock: &mcpClock{}, tools: registry.New(),
		endpoints: map[string]mcpclient.Endpoint{}, starts: map[string]int{}, secrets: &lockedKeychain{k: keychain{}},
		browser: &mcpoauthtest.Browser{},
	}
}

func (w *mcpWorld) fake(id string) *fakeMCP {
	w.mu.Lock()
	defer w.mu.Unlock()
	f, ok := w.fakes[id]
	if !ok {
		f = newFakeMCP(id, ports.MCPHTTP)
		w.fakes[id] = f
	}
	return f
}

// dial connects the fake server of the endpoint, or fails where the
// scenario says.
func (w *mcpWorld) dial(ctx context.Context, e mcpclient.Endpoint) (mcp.Transport, error) {
	id := e.Config.ID
	w.mu.Lock()
	w.endpoints[id] = e
	w.starts[id]++
	w.mu.Unlock()
	if w.oauth != nil && e.Config.URL == w.oauth.URL {
		return mcpclient.Dial(ctx, e) // a real Streamable HTTP client, on loopback
	}
	f := w.fake(id)
	f.mu.Lock()
	failAt, next := f.failAt, f.failNext > 0
	if next {
		f.failNext--
	}
	f.mu.Unlock()
	if failAt == "start" {
		return nil, errors.New("program not found")
	}
	client, server := mcp.NewInMemoryTransports()
	if failAt == "handshake" || next {
		conn, err := server.Connect(ctx)
		if err == nil {
			_ = conn.Close()
		}
		return client, nil
	}
	session, err := f.server.Connect(ctx, server, nil)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.session = session
	f.mu.Unlock()
	return client, nil
}

func (w *mcpWorld) newCore() (*command.Core, error) {
	if w.approver == nil {
		w.approver = &commandtest.Approver{Log: &commandtest.Log{}}
	}
	// No rule: every MCP tool asks the user.
	return command.NewCore(command.Deps{
		Approver: w.approver,
		Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
		Timeout:  w.limit,
	})
}

func (w *mcpWorld) start(servers []ports.MCPServerConfig) error {
	core, err := w.newCore()
	if err != nil {
		return err
	}
	w.manager = mcpclient.New(mcpclient.Deps{
		Core: core, Registry: w.tools, Secrets: w.secrets, Dial: w.dial, Clock: w.clock,
		Open: w.browser.Open, OwnClientPort: w.port, SignInTimeout: w.timeout, KleiaClients: w.kleia,
	})
	w.manager.Start(context.Background(), servers)
	return eventually(func() error {
		for _, st := range w.manager.Servers() {
			if st.State == mcpclient.StateStarting {
				return fmt.Errorf("%s is still starting", st.Config.ID)
			}
		}
		return nil
	})
}

func (w *mcpWorld) configs() []ports.MCPServerConfig {
	var out []ports.MCPServerConfig
	for _, id := range w.order {
		out = append(out, w.fakes[id].config())
	}
	return out
}

func (w *mcpWorld) status(id string) (mcpclient.Status, error) {
	if w.manager == nil {
		return mcpclient.Status{}, errors.New("no MCP server started")
	}
	for _, st := range w.manager.Servers() {
		if st.Config.ID == id {
			return st, nil
		}
	}
	return mcpclient.Status{}, fmt.Errorf("no server %q", id)
}

func (w *mcpWorld) waitState(id string, want mcpclient.State) (mcpclient.Status, error) {
	var st mcpclient.Status
	err := eventually(func() error {
		var err error
		if st, err = w.status(id); err != nil {
			return err
		}
		if st.State != want {
			return fmt.Errorf("server %s is %s (%s), want %s", id, st.State, codeOf(st.Error), want)
		}
		return nil
	})
	return st, err
}

// call has the model call a tool once, then answer.
func (w *mcpWorld) call(ctx context.Context, tool, args string, approve bool) error {
	w.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		if approve {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
		}
		return ports.Decision{Verdict: ports.VerdictRejected}, nil
	}
	w.finished = nil
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("c1", tool, args)), llmtest.Text("Done."))
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, ok := e.(agent.ToolCallFinished); ok {
			w.finished = append(w.finished, f)
		}
	})
	a, err := agent.New(llm, w.tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	w.conv = ports.Conversation{ID: "mcp"}
	return a.Send(ctx, &w.conv, "Go")
}

func (w *mcpWorld) last() (agent.ToolCallFinished, error) {
	if len(w.finished) != 1 {
		return agent.ToolCallFinished{}, fmt.Errorf("%d tool calls finished, want 1", len(w.finished))
	}
	return w.finished[0], nil
}

func (w *mcpWorld) offered(name string) (ports.ToolSpec, bool) {
	for _, t := range w.tools.Tools(context.Background(), "") {
		if t.Name == name {
			return t, true
		}
	}
	return ports.ToolSpec{}, false
}

// codeOf is the code of a status error, "none" without one.
func codeOf(e *errcode.Error) string {
	if e == nil {
		return "none"
	}
	return string(e.Code)
}

// eventually retries a check while the servers start, list or crash.
func eventually(check func() error) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := check()
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (w *mcpWorld) settings(servers []ports.MCPServerConfig) error {
	dir, err := os.MkdirTemp("", "kleia-mcp-")
	if err != nil {
		return err
	}
	w.dir = dir
	w.store = yamlconfig.New(filepath.Join(dir, "config.yaml"))
	if _, err := w.store.Load(context.Background()); err != nil {
		return err
	}
	s := w.store.Current()
	s.MCPServers = servers
	if err := w.store.Save(s); err != nil {
		return err
	}
	if err := w.start(w.store.Current().MCPServers); err != nil {
		return err
	}
	w.newService()
	return nil
}

func (w *mcpWorld) newService() {
	w.service = wails.NewMCPService(w.store, w.secrets, w.manager, wails.WithLookPath(func(name string) (string, error) {
		if w.missing[name] {
			return "", exec.ErrNotFound
		}
		return "/usr/bin/" + name, nil
	}), wails.WithKleiaClients(w.kleia))
}

func initMCP(sc *godog.ScenarioContext) {
	var w *mcpWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = newMCPWorld()
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.manager != nil {
			w.manager.Stop()
		}
		if w.dir != "" {
			_ = os.RemoveAll(w.dir)
		}
		return ctx, nil
	})

	offering := func(f *fakeMCP, table *godog.Table) {
		for _, row := range table.Rows[1:] {
			f.add(row.Cells[0].Value, row.Cells[1].Value, json.RawMessage(row.Cells[2].Value))
		}
	}
	step(sc, `^the MCP server "([^"]+)" over "([^"]+)" offering:$`, func(id, transport string, table *godog.Table) {
		f := newFakeMCP(id, transport)
		w.fakes[id] = f
		w.order = append(w.order, id)
		offering(f, table)
	})
	step(sc, `^the MCP server "([^"]+)" also offers:$`, func(id string, table *godog.Table) {
		offering(w.fake(id), table)
	})
	step(sc, `^the MCP servers (?:start|are running)$`, func() error {
		return w.start(w.configs())
	})
	step(sc, `^the server "([^"]+)" is "([^"]+)"$`, func(id, state string) error {
		_, err := w.waitState(id, mcpclient.State(state))
		return err
	})
	step(sc, `^the server "([^"]+)" is "([^"]+)" with "([^"]+)"$`, func(id, state, code string) error {
		st, err := w.waitState(id, mcpclient.State(state))
		if err != nil {
			return err
		}
		if st.Error == nil || string(st.Error.Code) != code {
			return fmt.Errorf("server %s: error %s, want %s", id, codeOf(st.Error), code)
		}
		return nil
	})
	step(sc, `^the assistant is offered the tool "([^"]+)" with the schema of "([^"]+)"$`, func(name, tool string) error {
		f := w.fake(strings.SplitN(name, ".", 2)[0])
		return eventually(func() error {
			spec, ok := w.offered(name)
			if !ok {
				return fmt.Errorf("%s is not offered: %v", name, w.tools.Names())
			}
			if !sameJSON(spec.InputSchema, f.schemas[tool]) {
				return fmt.Errorf("%s: schema %s, want %s", name, spec.InputSchema, f.schemas[tool])
			}
			return nil
		})
	})
	step(sc, `^the assistant is not offered the tool "([^"]+)"$`, func(name string) error {
		return eventually(func() error {
			if _, ok := w.offered(name); ok {
				return fmt.Errorf("%s is offered", name)
			}
			return nil
		})
	})
	step(sc, `^the model calls "([^"]+)" with (\{.*\}) and the user (approves|refuses)$`, func(tool, args, answer string) error {
		return w.call(context.Background(), tool, args, answer == "approves")
	})
	step(sc, `^the user was asked to validate "([^"]+)"$`, func(tool string) error {
		reqs := w.approver.Requests()
		if len(reqs) != 1 || reqs[0].Tool != tool {
			return fmt.Errorf("validations: %+v, want one for %s", reqs, tool)
		}
		return nil
	})
	step(sc, `^the user was not asked anything$`, func() error {
		if reqs := w.approver.Requests(); len(reqs) != 0 {
			return fmt.Errorf("validations: %+v, want none", reqs)
		}
		return nil
	})
	step(sc, `^the server "([^"]+)" received the call "([^"]+)" with (\{.*\})$`, func(id, tool, args string) error {
		f := w.fake(id)
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.calls) != 1 || f.calls[0].tool != tool || !sameJSON(f.calls[0].args, json.RawMessage(args)) {
			return fmt.Errorf("server %s received %+v, want %s %s", id, f.calls, tool, args)
		}
		return nil
	})
	step(sc, `^the server "([^"]+)" received no call$`, func(id string) error {
		f := w.fake(id)
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.calls) != 0 {
			return fmt.Errorf("server %s received %+v", id, f.calls)
		}
		return nil
	})
	step(sc, `^the model receives "([^"]+)"$`, func(text string) error {
		f, err := w.last()
		if err != nil {
			return err
		}
		if f.Status != command.StatusSuccess || f.Result != text {
			return fmt.Errorf("status %s, result %q, want %q", f.Status, f.Result, text)
		}
		return nil
	})
	step(sc, `^the MCP result is untrusted and the conversation is tainted$`, func() error {
		f, err := w.last()
		if err != nil {
			return err
		}
		if !f.Untrusted || !w.conv.Contaminated {
			return fmt.Errorf("untrusted %v, tainted %v", f.Untrusted, w.conv.Contaminated)
		}
		return nil
	})
	step(sc, `^the MCP call ends "([^"]+)"$`, func(status string) error {
		f, err := w.last()
		if err != nil {
			return err
		}
		if string(f.Status) != status {
			return fmt.Errorf("status %s (%s), want %s", f.Status, f.Result, status)
		}
		return nil
	})
	step(sc, `^the server "([^"]+)" skipped its tool "([^"]+)" with "([^"]+)"$`, func(id, tool, code string) error {
		st, err := w.status(id)
		if err != nil {
			return err
		}
		for _, t := range st.Tools {
			if t.Server == tool {
				if t.Error == nil || string(t.Error.Code) != code {
					return fmt.Errorf("tool %s: error %s, want %s", tool, codeOf(t.Error), code)
				}
				return nil
			}
		}
		return fmt.Errorf("server %s does not list %s: %+v", id, tool, st.Tools)
	})
	initMCPLifecycle(sc, func() *mcpWorld { return w })
	initMCPSettings(sc, func() *mcpWorld { return w })
	initMCPCatalog(sc, func() *mcpWorld { return w })
	initMCPOAuth(sc, func() *mcpWorld { return w })
	initMCPReservedIDs(sc, func() *mcpWorld { return w })
}

func initMCPLifecycle(sc *godog.ScenarioContext, world func() *mcpWorld) {
	step(sc, `^the server "([^"]+)" adds the tool "([^"]+)" and removes "([^"]+)"$`, func(id, added, removed string) {
		f := world().fake(id)
		f.add(added, "Close an issue", json.RawMessage(`{"type":"object","properties":{"issue":{"type":"integer"}}}`))
		f.server.RemoveTools(removed)
	})
	crash := func(id string) error {
		w := world()
		f := w.fake(id)
		f.mu.Lock()
		session := f.session
		f.mu.Unlock()
		if session == nil {
			return fmt.Errorf("server %s is not connected", id)
		}
		_ = session.Close()
		_, err := w.waitState(id, mcpclient.StateCrashed)
		return err
	}
	step(sc, `^the server "([^"]+)" crashes$`, crash)
	step(sc, `^the server "([^"]+)" crashed and its next start fails$`, func(id string) error {
		f := world().fake(id)
		f.mu.Lock()
		f.failNext = 1
		f.mu.Unlock()
		return crash(id)
	})
	step(sc, `^a call to "([^"]+)" with (\{.*\}) still answers "([^"]+)"$`, func(tool, args, text string) error {
		w := world()
		if err := w.call(context.Background(), tool, args, true); err != nil {
			return err
		}
		f, err := w.last()
		if err != nil {
			return err
		}
		if f.Status != command.StatusSuccess || f.Result != text {
			return fmt.Errorf("status %s, result %q, want %q", f.Status, f.Result, text)
		}
		return nil
	})
	step(sc, `^the restart delays elapse$`, func() error {
		w := world()
		for range 10 {
			err := eventually(func() error {
				w.clock.mu.Lock()
				pending := len(w.clock.pending)
				w.clock.mu.Unlock()
				if st, _ := w.status("github"); st.State == mcpclient.StateRunning || pending > 0 {
					return nil
				}
				return errors.New("no restart pending")
			})
			if err != nil {
				return err
			}
			if !w.clock.fire() {
				return nil
			}
		}
		return errors.New("the server never came back")
	})
	step(sc, `^the server "([^"]+)" was restarted after waiting "([^"]+)"$`, func(_, want string) error {
		w := world()
		w.clock.mu.Lock()
		defer w.clock.mu.Unlock()
		var got []string
		for _, d := range w.clock.waits {
			got = append(got, d.String())
		}
		if strings.Join(got, ", ") != want {
			return fmt.Errorf("delays %v, want %s", got, want)
		}
		return nil
	})
	step(sc, `^the server "([^"]+)" fails at the (start|handshake)$`, func(id, at string) {
		world().fake(id).failAt = at
	})
	step(sc, `^the calls are limited to (\d+) milliseconds$`, func(ms int) {
		world().limit = time.Duration(ms) * time.Millisecond
	})
	step(sc, `^the tool "([^"]+)" of "([^"]+)" waits until it is cancelled$`, func(tool, id string) {
		world().fake(id).block[tool] = true
	})
	step(sc, `^the server "([^"]+)" saw the call cancelled$`, func(id string) error {
		select {
		case <-world().fake(id).cancelled:
			return nil
		case <-time.After(settleLimit):
			return fmt.Errorf("server %s never saw the cancellation", id)
		}
	})
	step(sc, `^the user stops the conversation while "([^"]+)" runs$`, func(tool string) error {
		w := world()
		f := w.fake(strings.SplitN(tool, ".", 2)[0])
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- w.call(ctx, tool, `{"city":"Lyon"}`, true) }()
		select {
		case <-f.reached:
		case <-time.After(settleLimit):
			cancel()
			return errors.New("the call never reached the server")
		}
		cancel()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	})
}

func initMCPSettings(sc *godog.ScenarioContext, world func() *mcpWorld) {
	step(sc, `^the user saves the server "([^"]+)" over "([^"]+)" at "([^"]+)" with:$`, func(id, transport, url string, table *godog.Table) error {
		w := world()
		if err := w.settings(nil); err != nil {
			return err
		}
		d := wails.MCPServerDraft{ID: id, Transport: transport, URL: url, Enabled: true}
		for _, row := range table.Rows[1:] {
			v := wails.MCPVariableView{Name: row.Cells[1].Value, Value: row.Cells[2].Value, Secret: row.Cells[3].Value == "yes"}
			if row.Cells[0].Value == "header" {
				d.Headers = append(d.Headers, v)
			} else {
				d.Env = append(d.Env, v)
			}
		}
		return w.service.Add(context.Background(), d)
	})
	step(sc, `^the settings file does not contain "([^"]+)"$`, func(text string) error {
		w := world()
		data, err := os.ReadFile(w.store.Path())
		if err != nil {
			return err
		}
		if strings.Contains(string(data), text) {
			return fmt.Errorf("the settings file contains %q:\n%s", text, data)
		}
		if !strings.Contains(string(data), "secret: true") {
			return fmt.Errorf("the settings file does not mark the secret:\n%s", data)
		}
		return nil
	})
	step(sc, `^the keychain holds "([^"]+)" under the reference "([^"]+)"$`, func(value, ref string) error {
		if got := world().secrets.get(ports.SecretRef(ref)); got != value {
			return fmt.Errorf("keychain %s = %q, want %q", ref, got, value)
		}
		return nil
	})
	step(sc, `^the server "([^"]+)" is started with the header "([^"]+)" set to "([^"]+)"$`, func(id, header, value string) error {
		w := world()
		return eventually(func() error {
			w.mu.Lock()
			defer w.mu.Unlock()
			if got := w.endpoints[id].Headers[header]; got != value {
				return fmt.Errorf("header %s = %q, want %q", header, got, value)
			}
			return nil
		})
	})
	step(sc, `^the MCP servers are running from the settings$`, func() error {
		w := world()
		return w.settings(w.configs())
	})
	step(sc, `^the user disables the server "([^"]+)" in the settings$`, func(id string) error {
		return world().service.SetEnabled(id, false)
	})
	step(sc, `^the server "([^"]+)" was started once$`, func(id string) error {
		w := world()
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.starts[id] != 1 {
			return fmt.Errorf("server %s started %d times", id, w.starts[id])
		}
		return nil
	})
}

func initMCPCatalog(sc *godog.ScenarioContext, world func() *mcpWorld) {
	step(sc, `^the MCP settings$`, func() error {
		return world().settings(nil)
	})
	step(sc, `^"([^"]+)" is on the PATH but not "([^"]+)"$`, func(_, missing string) {
		world().missing = map[string]bool{missing: true}
	})
	add := func(id string, values map[string]string) error {
		w := world()
		w.refusal = w.service.AddPreset(context.Background(), id, values)
		return nil
	}
	added := func(id string, values map[string]string) error {
		_ = add(id, values)
		return world().refusal
	}
	step(sc, `^the user adds the preset "([^"]+)" with "([^"]+)" set to "([^"]+)"$`, func(id, name, value string) error {
		return added(id, map[string]string{name: value})
	})
	// The refusal of "adds … with:" is checked by a next step: a value may
	// be missing on purpose.
	step(sc, `^the user adds the preset "([^"]+)" with:$`, func(id string, table *godog.Table) error {
		values := map[string]string{}
		for _, row := range table.Rows {
			values[row.Cells[0].Value] = row.Cells[1].Value
		}
		return add(id, values)
	})
	// The refusal of "adds … with nothing" is checked by the next step; an
	// earlier preset ("added") must succeed.
	step(sc, `^the user adds the preset "([^"]+)" with nothing$`, func(id string) error {
		return add(id, nil)
	})
	step(sc, `^the user added the preset "([^"]+)" with nothing$`, func(id string) error {
		return added(id, nil)
	})
	step(sc, `^the preset is refused with "([^"]+)"$`, func(code string) error {
		coded, ok := errcode.As(world().refusal)
		if !ok || string(coded.Code) != code {
			return fmt.Errorf("refusal %w, want %s", world().refusal, code)
		}
		return nil
	})
	step(sc, `^the settings hold the server "([^"]+)" running "([^"]+)" with the arguments "([^"]+)"$`, func(id, command, args string) error {
		for _, c := range world().store.Current().MCPServers {
			if c.ID == id {
				if c.Command != command || strings.Join(c.Args, ", ") != args || !c.Enabled {
					return fmt.Errorf("server %s: %+v", id, c)
				}
				return nil
			}
		}
		return fmt.Errorf("no server %s in the settings", id)
	})
	step(sc, `^the settings hold the remote server "([^"]+)" at "([^"]+)"$`, func(id, url string) error {
		w := world()
		if w.refusal != nil {
			return w.refusal
		}
		for _, c := range w.store.Current().MCPServers {
			if c.ID == id {
				if !c.Remote() || c.URL != url || c.OAuth() || !c.Enabled {
					return fmt.Errorf("server %s: %+v", id, c)
				}
				return nil
			}
		}
		return fmt.Errorf("no server %s in the settings", id)
	})
	step(sc, `^the server "([^"]+)" is started with the variable "([^"]+)" set to "([^"]+)"$`, func(id, name, value string) error {
		w := world()
		return eventually(func() error {
			w.mu.Lock()
			defer w.mu.Unlock()
			if got := w.endpoints[id].Env[name]; got != value {
				return fmt.Errorf("variable %s = %q, want %q", name, got, value)
			}
			return nil
		})
	})
	step(sc, `^a build with Kleia's own GitHub app$`, func() {
		world().kleia = mcpclient.KleiaClients{mcpcatalog.GitHubURL: {ID: "kleia-gh", Secret: "kleia-gh-shh"}}
	})
	step(sc, `^the catalog has no preset "([^"]+)"$`, func(id string) error {
		for _, p := range world().service.Presets() {
			if p.ID == id {
				return fmt.Errorf("the catalog offers %s", id)
			}
		}
		return nil
	})
	step(sc, `^the catalog offers "([^"]+)" with no field to fill$`, func(id string) error {
		for _, p := range world().service.Presets() {
			if p.ID == id {
				if len(p.Inputs) != 0 || p.NeedsClient || !p.OAuth {
					return fmt.Errorf("%s: %+v", id, p)
				}
				return nil
			}
		}
		return fmt.Errorf("the catalog has no %s", id)
	})
	step(sc, `^the catalog shows:$`, func(table *godog.Table) error {
		got := map[string]wails.MCPPresetView{}
		for _, p := range world().service.Presets() {
			got[p.ID] = p
		}
		for _, row := range table.Rows[1:] {
			id := row.Cells[0].Value
			p, ok := got[id]
			if !ok {
				return fmt.Errorf("the catalog has no %s", id)
			}
			if p.Added != (row.Cells[1].Value == "yes") || p.RuntimeMissing != (row.Cells[2].Value == "yes") {
				return fmt.Errorf("%s: added %v, runtime missing %v", id, p.Added, p.RuntimeMissing)
			}
		}
		return nil
	})
}
