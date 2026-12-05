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

// fakeServerVariable makes the test binary an MCP server over stdio: the stdio
// transport is tested on a real subprocess, without building anything.
const fakeServerVariable = "KLEIA_MCP_FAKE_SERVER"

func TestMain(tests *testing.M) {
	if os.Getenv(fakeServerVariable) == "1" {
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
	os.Exit(tests.Run())
}

type secrets map[ports.SecretRef]string

func (secrets secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if value, ok := secrets[ref]; ok {
		return value, nil
	}
	return "", errors.New("not found")
}

func (secrets secrets) Set(_ context.Context, ref ports.SecretRef, value string) error {
	secrets[ref] = value
	return nil
}

func (secrets secrets) Delete(_ context.Context, ref ports.SecretRef) error {
	delete(secrets, ref)
	return nil
}

func newManager(t *testing.T, tools *registry.Registry, secrets SecretStore, dial Dialer) *Manager {
	t.Helper()
	environment := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	manager := New(Deps{Core: environment.Core, Registry: tools, Secrets: secrets, Dial: dial})
	t.Cleanup(manager.Stop)
	return manager
}

func waitState(t *testing.T, manager *Manager, id string, want State) Status {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		for _, status := range manager.Servers() {
			if status.Config.ID == id && status.State == want {
				return status
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("server %s never %s: %+v", id, want, manager.Servers())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func callText(t *testing.T, tools *registry.Registry, name string) string {
	t.Helper()
	result, err := tools.Execute(context.Background(), command.Invocation{}, ports.ToolCall{Name: name, Args: json.RawMessage(`{}`)})
	if err != nil || result.Status != command.StatusSuccess {
		t.Fatalf("%s: %+v, %v", name, result, err)
	}
	return result.Output.Text
}

func TestStdioServerGetsItsVariablesOnly(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-should-not-leak")
	tools := registry.New()
	manager := newManager(t, tools, secrets{"mcp/fake/env/fake_token": "tok-1"}, nil)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	manager.Start(context.Background(), []ports.MCPServerConfig{{
		ID: "fake", Transport: ports.MCPStdio, Command: executable, Enabled: true,
		Env: []ports.MCPVariable{{Name: fakeServerVariable, Value: "1"}, {Name: "FAKE_TOKEN", Secret: true}},
	}})
	waitState(t, manager, "fake", StateRunning)
	if got := callText(t, tools, "fake.token"); got != "tok-1|" {
		t.Errorf("the server saw %q, want its secret and no other variable", got)
	}
}

func TestStartFailures(t *testing.T) {
	cases := map[string]struct {
		config ports.MCPServerConfig
		code   errcode.Code
	}{
		"program not found": {ports.MCPServerConfig{ID: "x", Transport: ports.MCPStdio, Command: "/nonexistent/kleia-mcp", Enabled: true}, errcode.MCPStartFailed},
		"secret missing": {ports.MCPServerConfig{
			ID: "x", Transport: ports.MCPHTTP, URL: "http://127.0.0.1:1/mcp", Enabled: true,
			Headers: []ports.MCPVariable{{Name: "Authorization", Secret: true}},
		}, errcode.MCPStartFailed},
		"unknown transport": {ports.MCPServerConfig{ID: "x", Transport: "ftp", Enabled: true}, errcode.MCPStartFailed},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			manager := newManager(t, registry.New(), secrets{}, nil)
			manager.Start(context.Background(), []ports.MCPServerConfig{testCase.config})
			status := waitState(t, manager, "x", StateFailed)
			if status.Error == nil || status.Error.Code != testCase.code {
				t.Errorf("error %v, want %s", status.Error, testCase.code)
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
	testServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		mu.Lock()
		seen = request.Header.Get("Authorization") + "|" + request.Header.Get("X-Team")
		mu.Unlock()
		handler.ServeHTTP(writer, request)
	}))
	t.Cleanup(testServer.Close) // after the manager's Stop, which ends the stream

	tools := registry.New()
	manager := newManager(t, tools, secrets{"mcp/remote/header/authorization": "Bearer tok"}, nil)
	manager.Start(context.Background(), []ports.MCPServerConfig{{
		ID: "remote", Transport: ports.MCPHTTP, URL: testServer.URL, Enabled: true,
		Headers: []ports.MCPVariable{{Name: "Authorization", Secret: true}, {Name: "X-Team", Value: "core"}},
	}})
	waitState(t, manager, "remote", StateRunning)
	if got := callText(t, tools, "remote.whoami"); got != "Bearer tok|core" {
		t.Errorf("headers %q", got)
	}
}

// inMemory dials an SDK server in the process.
func inMemory(server *mcp.Server) Dialer {
	return func(ctx context.Context, _ Endpoint) (mcp.Transport, error) {
		client, serverTransport := mcp.NewInMemoryTransports()
		if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
			return nil, err
		}
		return client, nil
	}
}

// A server named like a module never touches the module's tools, even a
// module whose id is not reserved (the reserved ones are never started).
func TestPrefixOfAModuleIsRefused(t *testing.T) {
	tools := registry.New()
	environment := commandtest.NewEnv(t, command.Deps{})
	if err := tools.Register(environment.Wrap(t, commandtest.NewHandler("atlas.read"))); err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "atlas", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "read", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
	manager := newManager(t, tools, nil, inMemory(server))
	manager.Start(context.Background(), []ports.MCPServerConfig{{ID: "atlas", Transport: ports.MCPStdio, Command: "x", Enabled: true}})
	status := waitState(t, manager, "atlas", StateFailed)
	if status.Error == nil || status.Error.Code != errcode.MCPNameCollision {
		t.Errorf("error %v", status.Error)
	}
	manager.Stop()
	if names := tools.Names(); len(names) != 1 || names[0] != "atlas.read" {
		t.Errorf("registry %v", names)
	}
}

// A server under a built-in module's id, kept from a file saved before the
// ids were reserved (ADR 0099, K-13), is never started, even enabled: its
// status says why, and the module's tools stay the module's.
func TestAServerUnderAReservedIDIsNeverStarted(t *testing.T) {
	tools := registry.New()
	environment := commandtest.NewEnv(t, command.Deps{})
	if err := tools.Register(environment.Wrap(t, commandtest.NewHandler("gh.search"))); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	dialed := 0
	manager := newManager(t, tools, nil, func(context.Context, Endpoint) (mcp.Transport, error) {
		mu.Lock()
		dialed++
		mu.Unlock()
		return nil, errors.New("never dialed")
	})
	reserved := ports.MCPServerConfig{ID: "gh", Transport: ports.MCPStdio, Command: "npx", Enabled: true}
	manager.Start(context.Background(), []ports.MCPServerConfig{reserved})
	manager.restart("gh") // a sign-in restarts it: still not started
	statuses := manager.Servers()
	if len(statuses) != 1 || statuses[0].State != StateDisabled || statuses[0].Error == nil ||
		statuses[0].Error.Code != errcode.MCPReservedID || statuses[0].Error.Params["id"] != "gh" {
		t.Fatalf("status %+v, want disabled with mcp.reserved_id", statuses)
	}
	mu.Lock()
	defer mu.Unlock()
	if dialed != 0 {
		t.Errorf("dialed %d times", dialed)
	}
	if names := tools.Names(); len(names) != 1 || names[0] != "gh.search" {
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
	manager := newManager(t, tools, nil, func(ctx context.Context, endpoint Endpoint) (mcp.Transport, error) {
		mu.Lock()
		dials[endpoint.Config.ID+" "+strings.Join(endpoint.Config.Args, " ")]++
		mu.Unlock()
		return dial(ctx, endpoint)
	})
	serverA := ports.MCPServerConfig{ID: "a", Transport: ports.MCPStdio, Command: "a", Enabled: true}
	serverB := ports.MCPServerConfig{ID: "b", Transport: ports.MCPStdio, Command: "b", Enabled: true}
	manager.Apply([]ports.MCPServerConfig{serverA}) // before Start: nothing
	manager.Start(context.Background(), []ports.MCPServerConfig{serverA, serverB})
	waitState(t, manager, "a", StateRunning)
	waitState(t, manager, "b", StateRunning)
	changedB := serverB.Clone()
	changedB.Args = []string{"--v2"}
	manager.Apply([]ports.MCPServerConfig{serverA, changedB})
	waitState(t, manager, "b", StateRunning)
	manager.Apply([]ports.MCPServerConfig{changedB})
	if got := manager.Servers(); len(got) != 1 || got[0].Config.ID != "b" {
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
	for attempt, delay := range want {
		if got := Backoff(attempt); got != delay {
			t.Errorf("Backoff(%d) = %s, want %s", attempt, got, delay)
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
	for input, want := range cases {
		if got, ok := ToolName("gh", input); !ok || got != want {
			t.Errorf("ToolName(%q) = %q, %v, want %q", input, got, ok, want)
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
	environment := environment(lookup, map[string]string{"HOME": "/srv", "TOKEN": "t"})
	got := strings.Join(environment, " ")
	if !strings.Contains(got, "PATH=/bin") || !strings.Contains(got, "HOME=/srv") || strings.Contains(got, "/home/u") || !strings.Contains(got, "TOKEN=t") {
		t.Errorf("environment %v", environment)
	}
}
