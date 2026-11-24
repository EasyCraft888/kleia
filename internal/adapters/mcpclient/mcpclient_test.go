package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// fakeServerEnv makes the test binary an MCP server over stdio: the stdio
// transport is tested on a real subprocess, without building anything.
const fakeServerEnv = "KLEIA_MCP_FAKE_SERVER"

func TestMain(m *testing.M) {
	if os.Getenv(fakeServerEnv) == "1" {
		server := mcp.NewServer(&mcp.Implementation{Name: "fake", Version: "1"}, nil)
		server.AddTool(&mcp.Tool{Name: "token", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				text := fmt.Sprintf("%s|%s", os.Getenv("FAKE_TOKEN"), os.Getenv("ANTHROPIC_API_KEY"))
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
			})
		if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type secrets map[ports.SecretRef]string

func (s secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := s[ref]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}

func (s secrets) Set(_ context.Context, ref ports.SecretRef, v string) error {
	s[ref] = v
	return nil
}

func (s secrets) Delete(_ context.Context, ref ports.SecretRef) error {
	delete(s, ref)
	return nil
}

func newManager(t *testing.T, tools *registry.Registry, sec SecretStore, dial Dialer) *Manager {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	m := New(Deps{Core: env.Core, Registry: tools, Secrets: sec, Dial: dial})
	t.Cleanup(m.Stop)
	return m
}

func waitState(t *testing.T, m *Manager, id string, want State) Status {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		for _, st := range m.Servers() {
			if st.Config.ID == id && st.State == want {
				return st
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("server %s never %s: %+v", id, want, m.Servers())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func callText(t *testing.T, tools *registry.Registry, name string) string {
	t.Helper()
	res, err := tools.Execute(context.Background(), command.Invocation{}, ports.ToolCall{Name: name, Args: json.RawMessage(`{}`)})
	if err != nil || res.Status != command.StatusSuccess {
		t.Fatalf("%s: %+v, %v", name, res, err)
	}
	return res.Output.Text
}

func TestStdioServerGetsItsVariablesOnly(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-should-not-leak")
	tools := registry.New()
	m := newManager(t, tools, secrets{"mcp/local/env/fake_token": "tok-1"}, nil)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m.Start(context.Background(), []ports.MCPServerConfig{{
		ID: "local", Transport: ports.MCPStdio, Command: exe, Enabled: true,
		Env: []ports.MCPVariable{{Name: fakeServerEnv, Value: "1"}, {Name: "FAKE_TOKEN", Secret: true}},
	}})
	waitState(t, m, "local", StateRunning)
	if got := callText(t, tools, "local.token"); got != "tok-1|" {
		t.Errorf("the server saw %q, want its secret and no other variable", got)
	}
}

func TestStartFailures(t *testing.T) {
	cases := map[string]struct {
		cfg  ports.MCPServerConfig
		code errcode.Code
	}{
		"program not found": {ports.MCPServerConfig{ID: "x", Transport: ports.MCPStdio, Command: "/nonexistent/kleia-mcp", Enabled: true}, errcode.MCPStartFailed},
		"secret missing": {ports.MCPServerConfig{
			ID: "x", Transport: ports.MCPHTTP, URL: "http://127.0.0.1:1/mcp", Enabled: true,
			Headers: []ports.MCPVariable{{Name: "Authorization", Secret: true}},
		}, errcode.MCPStartFailed},
		"unknown transport": {ports.MCPServerConfig{ID: "x", Transport: "ftp", Enabled: true}, errcode.MCPStartFailed},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			m := newManager(t, registry.New(), secrets{}, nil)
			m.Start(context.Background(), []ports.MCPServerConfig{c.cfg})
			st := waitState(t, m, "x", StateFailed)
			if st.Error == nil || st.Error.Code != c.code {
				t.Errorf("error %v, want %s", st.Error, c.code)
			}
		})
	}
}

func TestHTTPServerGetsItsHeaders(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "remote", Version: "1"}, nil)
	var (
		mu   sync.Mutex
		seen string
	)
	server.AddTool(&mcp.Tool{Name: "whoami", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			mu.Lock()
			defer mu.Unlock()
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: seen}}}, nil
		})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = r.Header.Get("Authorization") + "|" + r.Header.Get("X-Team")
		mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close) // after the manager's Stop, which ends the stream

	tools := registry.New()
	m := newManager(t, tools, secrets{"mcp/remote/header/authorization": "Bearer tok"}, nil)
	m.Start(context.Background(), []ports.MCPServerConfig{{
		ID: "remote", Transport: ports.MCPHTTP, URL: ts.URL, Enabled: true,
		Headers: []ports.MCPVariable{{Name: "Authorization", Secret: true}, {Name: "X-Team", Value: "core"}},
	}})
	waitState(t, m, "remote", StateRunning)
	if got := callText(t, tools, "remote.whoami"); got != "Bearer tok|core" {
		t.Errorf("headers %q", got)
	}
}

// inMemory dials an SDK server in the process.
func inMemory(server *mcp.Server) Dialer {
	return func(ctx context.Context, _ Endpoint) (mcp.Transport, error) {
		client, srv := mcp.NewInMemoryTransports()
		if _, err := server.Connect(ctx, srv, nil); err != nil {
			return nil, err
		}
		return client, nil
	}
}

// A server named like a module never touches the module's tools.
func TestPrefixOfAModuleIsRefused(t *testing.T) {
	tools := registry.New()
	env := commandtest.NewEnv(t, command.Deps{})
	if err := tools.Register(env.Wrap(t, commandtest.NewHandler("files.read"))); err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "files", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "read", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
	m := newManager(t, tools, nil, inMemory(server))
	m.Start(context.Background(), []ports.MCPServerConfig{{ID: "files", Transport: ports.MCPStdio, Command: "x", Enabled: true}})
	st := waitState(t, m, "files", StateFailed)
	if st.Error == nil || st.Error.Code != errcode.MCPNameCollision {
		t.Errorf("error %v", st.Error)
	}
	m.Stop()
	if names := tools.Names(); len(names) != 1 || names[0] != "files.read" {
		t.Errorf("registry %v", names)
	}
}

// Apply restarts a changed server only, and stops a removed one.
func TestApplyTouchesTheChangedServersOnly(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "s", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "ping", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
	var mu sync.Mutex
	dials := map[string]int{}
	dial := inMemory(server)
	tools := registry.New()
	m := newManager(t, tools, nil, func(ctx context.Context, e Endpoint) (mcp.Transport, error) {
		mu.Lock()
		dials[e.Config.ID+" "+strings.Join(e.Config.Args, " ")]++
		mu.Unlock()
		return dial(ctx, e)
	})
	a := ports.MCPServerConfig{ID: "a", Transport: ports.MCPStdio, Command: "a", Enabled: true}
	b := ports.MCPServerConfig{ID: "b", Transport: ports.MCPStdio, Command: "b", Enabled: true}
	m.Apply([]ports.MCPServerConfig{a}) // before Start: nothing
	m.Start(context.Background(), []ports.MCPServerConfig{a, b})
	waitState(t, m, "a", StateRunning)
	waitState(t, m, "b", StateRunning)
	b2 := b.Clone()
	b2.Args = []string{"--v2"}
	m.Apply([]ports.MCPServerConfig{a, b2})
	waitState(t, m, "b", StateRunning)
	m.Apply([]ports.MCPServerConfig{b2})
	if got := m.Servers(); len(got) != 1 || got[0].Config.ID != "b" {
		t.Errorf("servers %+v", got)
	}
	if names := tools.Names(); len(names) != 1 || names[0] != "b.ping" {
		t.Errorf("registry %v", names)
	}
	mu.Lock()
	defer mu.Unlock()
	if dials["a "] != 1 || dials["b "] != 1 || dials["b --v2"] != 1 {
		t.Errorf("dials %v", dials)
	}
}

func TestBackoff(t *testing.T) {
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second, time.Minute, time.Minute}
	for attempt, d := range want {
		if got := Backoff(attempt); got != d {
			t.Errorf("Backoff(%d) = %s, want %s", attempt, got, d)
		}
	}
	if Backoff(1000) != MaxBackoff {
		t.Error("the delay is capped")
	}
}

func TestToolName(t *testing.T) {
	cases := map[string]string{
		"search-issues": "gh.search_issues", "Search.Issues": "gh.search_issues", "list_repos": "gh.list_repos",
		"café 2": "gh.caf__2",
	}
	for in, want := range cases {
		if got, ok := ToolName("gh", in); !ok || got != want {
			t.Errorf("ToolName(%q) = %q, %v, want %q", in, got, ok, want)
		}
	}
	if _, ok := ToolName("gh", ""); ok {
		t.Error("an empty name is refused")
	}
}

func TestOutput(t *testing.T) {
	out, err := output(&mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: "one"}, &mcp.ImageContent{MIMEType: "image/png"}, &mcp.AudioContent{},
		&mcp.ResourceLink{URI: "file:///a"}, &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "x", Text: "embedded"}},
		&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "y", Blob: []byte{1}}},
	}})
	if err != nil || out.Text != "one\n[image]\n[audio]\n[resource file:///a]\nembedded\n[resource]" {
		t.Errorf("output %q, %v", out.Text, err)
	}
	out, err = output(&mcp.CallToolResult{StructuredContent: map[string]any{"n": 1}})
	if err != nil || string(out.Data) != `{"n":1}` || out.Text != `{"n":1}` {
		t.Errorf("structured %+v, %v", out, err)
	}
	if _, err := output(&mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "no such repo"}}}); err == nil || err.Error() != "no such repo" {
		t.Errorf("isError: %v", err)
	}
	if _, err := output(&mcp.CallToolResult{IsError: true}); err == nil {
		t.Error("isError without text still fails")
	}
}

func TestEnvironment(t *testing.T) {
	lookup := func(name string) (string, bool) {
		switch name {
		case "PATH":
			return "/bin", true
		case "HOME":
			return "/home/u", true
		}
		return "", false
	}
	env := environment(lookup, map[string]string{"HOME": "/srv", "TOKEN": "t"})
	got := strings.Join(env, " ")
	if !strings.Contains(got, "PATH=/bin") || !strings.Contains(got, "HOME=/srv") || strings.Contains(got, "/home/u") || !strings.Contains(got, "TOKEN=t") {
		t.Errorf("environment %v", env)
	}
}
