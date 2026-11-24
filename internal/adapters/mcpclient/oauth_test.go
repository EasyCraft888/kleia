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

func (k *keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.values[ref]
	if !ok {
		return "", fmt.Errorf("%s: %w", ref, ports.ErrSecretNotFound)
	}
	return v, nil
}

func (k *keychain) Set(_ context.Context, ref ports.SecretRef, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.values[ref] = v
	return nil
}

func (k *keychain) Delete(_ context.Context, ref ports.SecretRef) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.values, ref)
	return nil
}

func (k *keychain) token(t *testing.T, id string) oauth2.Token {
	t.Helper()
	raw, err := k.Get(context.Background(), ports.MCPOAuthRef(id, ports.MCPOAuthToken))
	if err != nil {
		t.Fatal(err)
	}
	var tok oauth2.Token
	if err := json.Unmarshal([]byte(raw), &tok); err != nil {
		t.Fatal(err)
	}
	return tok
}

type oauthEnv struct {
	fake    *mcpoauthtest.Server
	browser *mcpoauthtest.Browser
	keys    *keychain
	tools   *registry.Registry
	port    int
}

func newOAuthEnv(t *testing.T) *oauthEnv {
	t.Helper()
	fake := mcpoauthtest.New(t.Cleanup)
	fake.MCP.AddTool(&mcp.Tool{Name: "search", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "found"}}}, nil
		})
	return &oauthEnv{fake: fake, browser: &mcpoauthtest.Browser{}, keys: newKeychain(), tools: registry.New(), port: freePort(t)}
}

func freePort(t *testing.T) int {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}

func (e *oauthEnv) manager(t *testing.T) *Manager {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	m := New(Deps{Core: env.Core, Registry: e.tools, Secrets: e.keys, Open: e.browser.Open, OwnClientPort: e.port})
	t.Cleanup(m.Stop)
	return m
}

func (e *oauthEnv) config(clientID string) ports.MCPServerConfig {
	return ports.MCPServerConfig{
		ID: "notes", Transport: ports.MCPHTTP, URL: e.fake.URL, Auth: ports.MCPAuthOAuth, OAuthClientID: clientID, Enabled: true,
	}
}

func codeOf(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

func TestSignInRegistersAndKeepsTheSessionInTheKeychain(t *testing.T) {
	e := newOAuthEnv(t)
	m := e.manager(t)
	m.Start(context.Background(), []ports.MCPServerConfig{e.config("")})
	st := waitState(t, m, "notes", StateSignInRequired)
	if st.Error == nil || st.Error.Code != errcode.MCPSignInRequired || e.browser.Pages() != 0 {
		t.Fatalf("before sign-in: %+v, %d pages", st.Error, e.browser.Pages())
	}

	if err := m.SignIn(context.Background(), "notes"); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, "notes", StateRunning)
	if got := callText(t, e.tools, "notes.search"); got != "found" {
		t.Errorf("call: %q", got)
	}
	if !SignedIn(context.Background(), e.keys, "notes") {
		t.Error("no session in the keychain")
	}
	raw, _ := e.keys.Get(context.Background(), ports.MCPOAuthRef("notes", ports.MCPOAuthClient))
	var client storedClient
	if err := json.Unmarshal([]byte(raw), &client); err != nil || !strings.HasPrefix(client.ClientID, "dcr-") ||
		client.TokenURL != e.fake.Issuer+"/token" {
		t.Errorf("client %+v %v", client, err)
	}
	page, _ := url.Parse(e.browser.Opened[0])
	if page.Query().Get("resource") != e.fake.URL || page.Query().Get("code_challenge_method") != "S256" {
		t.Errorf("consent page %s", page)
	}

	// A new launch starts signed in, without a browser.
	m.Stop()
	m2 := e.manager(t)
	m2.Start(context.Background(), []ports.MCPServerConfig{e.config("")})
	waitState(t, m2, "notes", StateRunning)
	if e.browser.Pages() != 1 {
		t.Errorf("%d consent pages", e.browser.Pages())
	}

	if err := m2.SignOut(context.Background(), "notes"); err != nil {
		t.Fatal(err)
	}
	waitState(t, m2, "notes", StateSignInRequired)
	if SignedIn(context.Background(), e.keys, "notes") || len(e.keys.values) != 0 {
		t.Errorf("signed out, keychain %v", e.keys.values)
	}
}

func TestRotatedRefreshTokenIsWrittenBack(t *testing.T) {
	e := newOAuthEnv(t)
	e.fake.Lock()
	e.fake.ExpiresIn = 5 * time.Second // under oauth2's margin: every request refreshes
	e.fake.Unlock()
	m := e.manager(t)
	m.Start(context.Background(), []ports.MCPServerConfig{e.config("")})
	waitState(t, m, "notes", StateSignInRequired)
	if err := m.SignIn(context.Background(), "notes"); err != nil {
		t.Fatal(err)
	}
	first := e.keys.token(t, "notes")
	waitState(t, m, "notes", StateRunning)
	callText(t, e.tools, "notes.search")
	e.fake.Lock()
	refreshes := e.fake.Refreshes
	e.fake.Unlock()
	now := e.keys.token(t, "notes")
	if refreshes == 0 || now.RefreshToken == first.RefreshToken || now.AccessToken == first.AccessToken {
		t.Errorf("%d refreshes, token %q then %q", refreshes, first.RefreshToken, now.RefreshToken)
	}
}

func TestRevokedSessionWaitsForASignIn(t *testing.T) {
	e := newOAuthEnv(t)
	m := e.manager(t)
	m.Start(context.Background(), []ports.MCPServerConfig{e.config("")})
	waitState(t, m, "notes", StateSignInRequired)
	if err := m.SignIn(context.Background(), "notes"); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, "notes", StateRunning)
	m.Stop()

	e.fake.RevokeAll()
	m2 := e.manager(t)
	m2.Start(context.Background(), []ports.MCPServerConfig{e.config("")})
	st := waitState(t, m2, "notes", StateSignInRequired)
	if st.Error.Code != errcode.MCPSignInRequired || e.browser.Pages() != 1 {
		t.Errorf("revoked: %+v, %d pages", st.Error, e.browser.Pages())
	}
	time.Sleep(50 * time.Millisecond)
	if st := waitState(t, m2, "notes", StateSignInRequired); st.State != StateSignInRequired {
		t.Error("retried")
	}
}

func TestSignInWithTheUsersOwnClient(t *testing.T) {
	e := newOAuthEnv(t)
	e.fake.Lock()
	e.fake.NoRegistration = true
	e.fake.Unlock()
	m := e.manager(t)
	m.Start(context.Background(), []ports.MCPServerConfig{e.config(""), {
		ID: "mine", Transport: ports.MCPHTTP, URL: e.fake.URL, Auth: ports.MCPAuthOAuth, OAuthClientID: "user-app", Enabled: true,
	}})
	waitState(t, m, "notes", StateSignInRequired)
	if c := codeOf(m.SignIn(context.Background(), "notes")); c != errcode.MCPOAuthUnsupported {
		t.Errorf("no registration, no client: %s", c)
	}

	e.fake.Preregister("user-app")
	_ = e.keys.Set(context.Background(), ports.MCPOAuthRef("mine", ports.MCPOAuthClientSecret), "app-secret")
	if err := m.SignIn(context.Background(), "mine"); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, "mine", StateRunning)
	e.fake.Lock()
	defer e.fake.Unlock()
	if e.fake.Registrations != 0 || e.fake.LastClientSecret != "app-secret" {
		t.Errorf("%d registrations, secret %q", e.fake.Registrations, e.fake.LastClientSecret)
	}
	if !strings.Contains(e.browser.Opened[len(e.browser.Opened)-1], fmt.Sprintf("127.0.0.1%%3A%d", e.port)) {
		t.Errorf("redirect not on the fixed port: %s", e.browser.Opened[len(e.browser.Opened)-1])
	}
}

func TestSignInRefusals(t *testing.T) {
	e := newOAuthEnv(t)
	m := e.manager(t)
	m.Start(context.Background(), []ports.MCPServerConfig{e.config(""),
		{ID: "headers", Transport: ports.MCPHTTP, URL: e.fake.URL, Enabled: true}})
	waitState(t, m, "notes", StateSignInRequired)

	e.browser.Deny = true
	if c := codeOf(m.SignIn(context.Background(), "notes")); c != errcode.MCPSignInDenied {
		t.Errorf("denied: %s", c)
	}
	e.browser.Deny, e.browser.Ignore = false, true
	m.deps.SignInTimeout = 50 * time.Millisecond
	if c := codeOf(m.SignIn(context.Background(), "notes")); c != errcode.MCPSignInTimeout {
		t.Errorf("timeout: %s", c)
	}
	m.deps.SignInTimeout = 0
	done := make(chan error, 1)
	go func() { done <- m.SignIn(context.Background(), "notes") }()
	for e.browser.Pages() < 3 {
		time.Sleep(5 * time.Millisecond)
	}
	m.CancelSignIn("notes")
	if c := codeOf(<-done); c != errcode.MCPSignInCancelled {
		t.Errorf("cancelled: %s", c)
	}
	m.CancelSignIn("nothing in progress")

	if c := codeOf(m.SignIn(context.Background(), "headers")); c != errcode.MCPInvalidServer {
		t.Errorf("not oauth: %s", c)
	}
	if c := codeOf(m.SignIn(context.Background(), "nope")); c != errcode.MCPUnknownServer {
		t.Errorf("unknown: %s", c)
	}
	if SignedIn(context.Background(), nil, "notes") {
		t.Error("no keychain, no session")
	}
}

func TestSignInNeedsAChallenge(t *testing.T) {
	e := newOAuthEnv(t)
	// The MCP endpoint itself answers without any token: nothing to sign
	// in to.
	open := httpServer(t, e.fake.MCP)
	m := e.manager(t)
	m.Start(context.Background(), []ports.MCPServerConfig{{
		ID: "open", Transport: ports.MCPHTTP, URL: open, Auth: ports.MCPAuthOAuth, Enabled: true,
	}})
	waitState(t, m, "open", StateSignInRequired)
	err := m.SignIn(context.Background(), "open")
	if codeOf(err) != errcode.MCPSignInFailed || !errors.Is(err, errNoChallenge) {
		t.Errorf("no challenge: %v", err)
	}
	if e.browser.Pages() != 0 {
		t.Error("a browser opened")
	}
}

func TestOnlySafeConsentPagesOpen(t *testing.T) {
	for page, want := range map[string]bool{
		"https://as.example/authorize": true, "http://127.0.0.1:9/a": true, "http://localhost/a": true,
		"http://as.example/authorize": false, "javascript:alert(1)": false, "file:///etc/passwd": false, "https:///x": false,
	} {
		u, err := url.Parse(page)
		if err != nil {
			t.Fatal(err)
		}
		if safePage(u) != want {
			t.Errorf("%s: %v", page, !want)
		}
	}
}

func TestStoredSessionUnreadable(t *testing.T) {
	keys := newKeychain()
	d := &Deps{Secrets: keys}
	if _, err := d.sessionHandler(context.Background(), "x"); !errors.Is(err, errSignInRequired) {
		t.Errorf("none: %v", err)
	}
	_ = keys.Set(context.Background(), ports.MCPOAuthRef("x", ports.MCPOAuthClient), "{")
	_ = keys.Set(context.Background(), ports.MCPOAuthRef("x", ports.MCPOAuthToken), "{}")
	if _, err := d.sessionHandler(context.Background(), "x"); !errors.Is(err, errSignInRequired) {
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
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(srv.Close)
	return srv.URL
}
