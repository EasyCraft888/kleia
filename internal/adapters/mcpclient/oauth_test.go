package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"

	"github.com/easycraft/kleia/internal/adapters/mcpclient/mcpoauthtest"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// keychain is a keychain safe for the refreshes of a running server.
type keychain struct {
	mu     sync.Mutex
	values map[ports.SecretRef]string
}

func newKeychain() *keychain { return &keychain{values: map[ports.SecretRef]string{}} }

func (keychain *keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	keychain.mu.Lock()
	defer keychain.mu.Unlock()
	value, ok := keychain.values[ref]
	if !ok {
		return "", fmt.Errorf("%s: %w", ref, ports.ErrSecretNotFound)
	}
	return value, nil
}

func (keychain *keychain) Set(_ context.Context, ref ports.SecretRef, value string) error {
	keychain.mu.Lock()
	defer keychain.mu.Unlock()
	keychain.values[ref] = value
	return nil
}

func (keychain *keychain) Delete(_ context.Context, ref ports.SecretRef) error {
	keychain.mu.Lock()
	defer keychain.mu.Unlock()
	delete(keychain.values, ref)
	return nil
}

func (keychain *keychain) token(t *testing.T, id string) oauth2.Token {
	t.Helper()
	raw, err := keychain.Get(context.Background(), ports.MCPOAuthRef(id, ports.MCPOAuthToken))
	if err != nil {
		t.Fatal(err)
	}
	var token oauth2.Token
	if err := json.Unmarshal([]byte(raw), &token); err != nil {
		t.Fatal(err)
	}
	return token
}

type oauthEnvironment struct {
	fake    *mcpoauthtest.Server
	browser *mcpoauthtest.Browser
	keys    *keychain
	tools   *registry.Registry
	port    int
}

func newOAuthEnvironment(t *testing.T) *oauthEnvironment {
	t.Helper()
	fake := mcpoauthtest.New(t.Cleanup)
	fake.MCP.AddTool(&mcp.Tool{Name: "search", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "found"}}}, nil
		})
	return &oauthEnvironment{fake: fake, browser: &mcpoauthtest.Browser{}, keys: newKeychain(), tools: registry.New(), port: freePort(t)}
}

func freePort(t *testing.T) int {
	t.Helper()
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().(*net.TCPAddr).Port
}

func (environment *oauthEnvironment) manager(t *testing.T) *Manager {
	t.Helper()
	commandEnvironment := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	manager := New(Deps{Core: commandEnvironment.Core, Registry: environment.tools, Secrets: environment.keys, Open: environment.browser.Open, OwnClientPort: environment.port})
	t.Cleanup(manager.Stop)
	return manager
}

func (environment *oauthEnvironment) config(clientID string) ports.MCPServerConfig {
	return ports.MCPServerConfig{
		ID: "notes", Transport: ports.MCPHTTP, URL: environment.fake.URL, Auth: ports.MCPAuthOAuth, OAuthClientID: clientID, Enabled: true,
	}
}

func codeOf(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	return ""
}

func TestSignInRegistersAndKeepsTheSessionInTheKeychain(t *testing.T) {
	environment := newOAuthEnvironment(t)
	manager := environment.manager(t)
	manager.Start(context.Background(), []ports.MCPServerConfig{environment.config("")})
	status := waitState(t, manager, "notes", StateSignInRequired)
	if status.Error == nil || status.Error.Code != errcode.MCPSignInRequired || environment.browser.Pages() != 0 {
		t.Fatalf("before sign-in: %+v, %d pages", status.Error, environment.browser.Pages())
	}

	if err := manager.SignIn(context.Background(), "notes"); err != nil {
		t.Fatal(err)
	}
	waitState(t, manager, "notes", StateRunning)
	if got := callText(t, environment.tools, "notes.search"); got != "found" {
		t.Errorf("call: %q", got)
	}
	if !SignedIn(context.Background(), environment.keys, "notes") {
		t.Error("no session in the keychain")
	}
	raw, _ := environment.keys.Get(context.Background(), ports.MCPOAuthRef("notes", ports.MCPOAuthClient))
	var client storedClient
	if err := json.Unmarshal([]byte(raw), &client); err != nil || !strings.HasPrefix(client.ClientID, "dcr-") ||
		client.TokenURL != environment.fake.Issuer+"/token" {
		t.Errorf("client %+v %v", client, err)
	}
	page, _ := url.Parse(environment.browser.Opened[0])
	if page.Query().Get("resource") != environment.fake.URL || page.Query().Get("code_challenge_method") != "S256" {
		t.Errorf("consent page %s", page)
	}

	// A new launch starts signed in, without a browser.
	manager.Stop()
	reopened := environment.manager(t)
	reopened.Start(context.Background(), []ports.MCPServerConfig{environment.config("")})
	waitState(t, reopened, "notes", StateRunning)
	if environment.browser.Pages() != 1 {
		t.Errorf("%d consent pages", environment.browser.Pages())
	}

	if err := reopened.SignOut(context.Background(), "notes"); err != nil {
		t.Fatal(err)
	}
	waitState(t, reopened, "notes", StateSignInRequired)
	if SignedIn(context.Background(), environment.keys, "notes") || len(environment.keys.values) != 0 {
		t.Errorf("signed out, keychain %v", environment.keys.values)
	}
}

func TestRotatedRefreshTokenIsWrittenBack(t *testing.T) {
	environment := newOAuthEnvironment(t)
	environment.fake.Lock()
	environment.fake.ExpiresIn = 5 * time.Second // under oauth2's margin: every request refreshes
	environment.fake.Unlock()
	manager := environment.manager(t)
	manager.Start(context.Background(), []ports.MCPServerConfig{environment.config("")})
	waitState(t, manager, "notes", StateSignInRequired)
	if err := manager.SignIn(context.Background(), "notes"); err != nil {
		t.Fatal(err)
	}
	first := environment.keys.token(t, "notes")
	waitState(t, manager, "notes", StateRunning)
	callText(t, environment.tools, "notes.search")
	environment.fake.Lock()
	refreshes := environment.fake.Refreshes
	environment.fake.Unlock()
	now := environment.keys.token(t, "notes")
	if refreshes == 0 || now.RefreshToken == first.RefreshToken || now.AccessToken == first.AccessToken {
		t.Errorf("%d refreshes, token %q then %q", refreshes, first.RefreshToken, now.RefreshToken)
	}
}

func TestRevokedSessionWaitsForASignIn(t *testing.T) {
	environment := newOAuthEnvironment(t)
	manager := environment.manager(t)
	manager.Start(context.Background(), []ports.MCPServerConfig{environment.config("")})
	waitState(t, manager, "notes", StateSignInRequired)
	if err := manager.SignIn(context.Background(), "notes"); err != nil {
		t.Fatal(err)
	}
	waitState(t, manager, "notes", StateRunning)
	manager.Stop()

	environment.fake.RevokeAll()
	reopened := environment.manager(t)
	reopened.Start(context.Background(), []ports.MCPServerConfig{environment.config("")})
	status := waitState(t, reopened, "notes", StateSignInRequired)
	if status.Error.Code != errcode.MCPSignInRequired || environment.browser.Pages() != 1 {
		t.Errorf("revoked: %+v, %d pages", status.Error, environment.browser.Pages())
	}
	time.Sleep(50 * time.Millisecond)
	if status := waitState(t, reopened, "notes", StateSignInRequired); status.State != StateSignInRequired {
		t.Error("retried")
	}
}

func TestSignInWithTheUsersOwnClient(t *testing.T) {
	environment := newOAuthEnvironment(t)
	environment.fake.Lock()
	environment.fake.NoRegistration = true
	environment.fake.Unlock()
	manager := environment.manager(t)
	manager.Start(context.Background(), []ports.MCPServerConfig{environment.config(""), {
		ID: "mine", Transport: ports.MCPHTTP, URL: environment.fake.URL, Auth: ports.MCPAuthOAuth, OAuthClientID: "user-app", Enabled: true,
	}})
	waitState(t, manager, "notes", StateSignInRequired)
	if code := codeOf(manager.SignIn(context.Background(), "notes")); code != errcode.MCPOAuthUnsupported {
		t.Errorf("no registration, no client: %s", code)
	}

	environment.fake.Preregister("user-app")
	_ = environment.keys.Set(context.Background(), ports.MCPOAuthRef("mine", ports.MCPOAuthClientSecret), "app-secret")
	if err := manager.SignIn(context.Background(), "mine"); err != nil {
		t.Fatal(err)
	}
	waitState(t, manager, "mine", StateRunning)
	environment.fake.Lock()
	defer environment.fake.Unlock()
	if environment.fake.Registrations != 0 || environment.fake.LastClientSecret != "app-secret" {
		t.Errorf("%d registrations, secret %q", environment.fake.Registrations, environment.fake.LastClientSecret)
	}
	if !strings.Contains(environment.browser.Opened[len(environment.browser.Opened)-1], fmt.Sprintf("127.0.0.1%%3A%d", environment.port)) {
		t.Errorf("redirect not on the fixed port: %s", environment.browser.Opened[len(environment.browser.Opened)-1])
	}
}

func TestSignInRefusals(t *testing.T) {
	environment := newOAuthEnvironment(t)
	manager := environment.manager(t)
	manager.Start(context.Background(), []ports.MCPServerConfig{environment.config(""),
		{ID: "headers", Transport: ports.MCPHTTP, URL: environment.fake.URL, Enabled: true}})
	waitState(t, manager, "notes", StateSignInRequired)

	environment.browser.Deny = true
	if code := codeOf(manager.SignIn(context.Background(), "notes")); code != errcode.MCPSignInDenied {
		t.Errorf("denied: %s", code)
	}
	environment.browser.Deny, environment.browser.Ignore = false, true
	manager.dependencies.SignInTimeout = 50 * time.Millisecond
	if code := codeOf(manager.SignIn(context.Background(), "notes")); code != errcode.MCPSignInTimeout {
		t.Errorf("timeout: %s", code)
	}
	manager.dependencies.SignInTimeout = 0
	done := make(chan error, 1)
	go func() { done <- manager.SignIn(context.Background(), "notes") }()
	for environment.browser.Pages() < 3 {
		time.Sleep(5 * time.Millisecond)
	}
	manager.CancelSignIn("notes")
	if code := codeOf(<-done); code != errcode.MCPSignInCancelled {
		t.Errorf("cancelled: %s", code)
	}
	manager.CancelSignIn("nothing in progress")

	if code := codeOf(manager.SignIn(context.Background(), "headers")); code != errcode.MCPInvalidServer {
		t.Errorf("not oauth: %s", code)
	}
	if code := codeOf(manager.SignIn(context.Background(), "nope")); code != errcode.MCPUnknownServer {
		t.Errorf("unknown: %s", code)
	}
	if SignedIn(context.Background(), nil, "notes") {
		t.Error("no keychain, no session")
	}
}

func TestSignInNeedsAChallenge(t *testing.T) {
	environment := newOAuthEnvironment(t)
	// The MCP endpoint itself answers without any token: nothing to sign
	// in to.
	open := httpServer(t, environment.fake.MCP)
	manager := environment.manager(t)
	manager.Start(context.Background(), []ports.MCPServerConfig{{
		ID: "open", Transport: ports.MCPHTTP, URL: open, Auth: ports.MCPAuthOAuth, Enabled: true,
	}})
	waitState(t, manager, "open", StateSignInRequired)
	err := manager.SignIn(context.Background(), "open")
	if codeOf(err) != errcode.MCPSignInFailed || !errors.Is(err, errNoChallenge) {
		t.Errorf("no challenge: %v", err)
	}
	if environment.browser.Pages() != 0 {
		t.Error("a browser opened")
	}
}

func TestOnlySafeConsentPagesOpen(t *testing.T) {
	for page, want := range map[string]bool{
		"https://as.example/authorize": true, "http://127.0.0.1:9/a": true, "http://localhost/a": true,
		"http://as.example/authorize": false, "javascript:alert(1)": false, "file:///etc/passwd": false, "https:///x": false,
	} {
		parsed, err := url.Parse(page)
		if err != nil {
			t.Fatal(err)
		}
		if safePage(parsed) != want {
			t.Errorf("%s: %v", page, !want)
		}
	}
}

func TestStoredSessionUnreadable(t *testing.T) {
	keys := newKeychain()
	dependencies := &Deps{Secrets: keys}
	if _, err := dependencies.sessionHandler(context.Background(), "x"); !errors.Is(err, errSignInRequired) {
		t.Errorf("none: %v", err)
	}
	_ = keys.Set(context.Background(), ports.MCPOAuthRef("x", ports.MCPOAuthClient), "{")
	_ = keys.Set(context.Background(), ports.MCPOAuthRef("x", ports.MCPOAuthToken), "{}")
	if _, err := dependencies.sessionHandler(context.Background(), "x"); !errors.Is(err, errSignInRequired) {
		t.Errorf("unreadable: %v", err)
	}
	if _, err := (&Deps{}).sessionHandler(context.Background(), "x"); !errors.Is(err, errSignInRequired) {
		t.Errorf("no keychain: %v", err)
	}
	if err := (&Deps{}).signIn(context.Background(), ports.MCPServerConfig{}); err == nil {
		t.Error("a sign-in without browser")
	}
}

// httpServer serves an MCP server over Streamable HTTP without any sign-in.
func httpServer(t *testing.T, server *mcp.Server) string {
	t.Helper()
	testServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(testServer.Close)
	return testServer.URL
}
