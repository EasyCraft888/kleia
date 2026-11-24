package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/easycraft/kleia/internal/adapters/mcpclient"
	"github.com/easycraft/kleia/internal/adapters/mcpclient/mcpoauthtest"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// lockedKeychain is the keychain of the MCP scenarios: a running OAuth
// server writes its refreshed session from its own goroutine.
type lockedKeychain struct {
	mu sync.Mutex
	k  keychain
}

func (l *lockedKeychain) Get(ctx context.Context, ref ports.SecretRef) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.k.Get(ctx, ref)
}

func (l *lockedKeychain) Set(ctx context.Context, ref ports.SecretRef, v string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.k.Set(ctx, ref, v)
}

func (l *lockedKeychain) Delete(ctx context.Context, ref ports.SecretRef) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.k.Delete(ctx, ref)
}

func (l *lockedKeychain) get(ref ports.SecretRef) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.k[ref]
}

// under lists the references of a server.
func (l *lockedKeychain) under(id string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for ref := range l.k {
		if strings.HasPrefix(string(ref), "mcp/"+id+"/") {
			out = append(out, string(ref))
		}
	}
	return out
}

func freeLoopbackPort() (int, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func initMCPOAuth(sc *godog.ScenarioContext, world func() *mcpWorld) {
	var cleanups []func()
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		for _, c := range cleanups {
			c()
		}
		cleanups = nil
		return ctx, nil
	})
	step(sc, `^a remote MCP server "([^"]+)" that signs in with OAuth and offers the tool "([^"]+)"$`, func(_, tool string) error {
		w := world()
		w.oauth = mcpoauthtest.New(func(f func()) { cleanups = append(cleanups, f) })
		w.oauth.MCP.AddTool(&mcp.Tool{Name: tool, InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "found"}}}, nil
			})
		port, err := freeLoopbackPort()
		w.port = port
		return err
	})
	server := func(id, clientID string) ports.MCPServerConfig {
		return ports.MCPServerConfig{
			ID: id, Transport: ports.MCPHTTP, URL: world().oauth.URL, Auth: ports.MCPAuthOAuth, OAuthClientID: clientID, Enabled: true,
		}
	}
	addOAuth := func(id, clientID, secret string) error {
		w := world()
		if err := w.settings(nil); err != nil {
			return err
		}
		c := server(id, clientID)
		return w.service.Add(context.Background(), wails.MCPServerDraft{
			ID: c.ID, Transport: c.Transport, URL: c.URL, Auth: c.Auth, OAuthClientID: c.OAuthClientID,
			OAuthClientSecret: secret, Enabled: true,
		})
	}
	step(sc, `^the user (?:adds|added) the OAuth server "([^"]+)"$`, func(id string) error {
		return addOAuth(id, "", "")
	})
	step(sc, `^the user added the OAuth server "([^"]+)" with the client "([^"]+)" and the secret "([^"]+)"$`, func(id, client, secret string) error {
		world().oauth.Preregister(client)
		return addOAuth(id, client, secret)
	})
	signIn := func(id string) {
		w := world()
		w.signInErr = w.service.SignIn(context.Background(), id)
		w.session = w.secrets.get(ports.MCPOAuthRef(id, ports.MCPOAuthToken))
	}
	step(sc, `^the user signs in to "([^"]+)" and consents$`, signIn)
	step(sc, `^the user signs in to "([^"]+)" and refuses$`, func(id string) {
		world().browser.Deny = true
		signIn(id)
	})
	step(sc, `^the user signs in to "([^"]+)" and never answers$`, func(id string) error {
		w := world()
		w.browser.Ignore = true
		w.timeout = 50 * time.Millisecond
		w.manager.Stop()
		if err := w.start(w.store.Current().MCPServers); err != nil {
			return err
		}
		w.newService()
		signIn(id)
		return nil
	})
	step(sc, `^the user starts signing in to "([^"]+)" then cancels$`, func(id string) error {
		w := world()
		w.browser.Ignore = true
		done := make(chan error, 1)
		go func() { done <- w.service.SignIn(context.Background(), id) }()
		if err := eventually(func() error {
			if w.browser.Pages() == 0 {
				return errors.New("no consent page opened")
			}
			return nil
		}); err != nil {
			return err
		}
		w.service.CancelSignIn(id)
		w.signInErr = <-done
		return nil
	})
	step(sc, `^the user signed in to "([^"]+)"$`, func(id string) error {
		if err := addOAuth(id, "", ""); err != nil {
			return err
		}
		signIn(id)
		if err := world().signInErr; err != nil {
			return err
		}
		_, err := world().waitState(id, mcpclient.StateRunning)
		return err
	})
	step(sc, `^the sign-in is refused with "([^"]+)"$`, func(code string) error {
		c, ok := errcode.As(world().signInErr)
		if !ok || string(c.Code) != code {
			return fmt.Errorf("sign-in: %w, want %s", world().signInErr, code)
		}
		return nil
	})
	step(sc, `^the server "([^"]+)" waits for a sign-in$`, func(id string) error {
		w := world()
		st, err := w.waitState(id, mcpclient.StateSignInRequired)
		if err != nil {
			return err
		}
		if codeOf(st.Error) != string(errcode.MCPSignInRequired) {
			return fmt.Errorf("error %s", codeOf(st.Error))
		}
		// It does not retry: still waiting once the restart delays elapse.
		w.clock.fire()
		time.Sleep(20 * time.Millisecond)
		if st, _ := w.status(id); st.State != mcpclient.StateSignInRequired {
			return fmt.Errorf("server %s is %s", id, st.State)
		}
		return nil
	})
	step(sc, `^no consent page was opened$`, func() error {
		if n := world().browser.Pages(); n != 0 {
			return fmt.Errorf("%d consent pages opened", n)
		}
		return nil
	})
	step(sc, `^(\d+) consent pages? (?:was|were) opened$`, func(n int) error {
		if got := world().browser.Pages(); got != n {
			return fmt.Errorf("%d consent pages opened, want %d", got, n)
		}
		return nil
	})
	step(sc, `^the tool "([^"]+)" is offered$`, func(name string) error {
		return eventually(func() error {
			if _, ok := world().offered(name); !ok {
				return fmt.Errorf("%s is not offered", name)
			}
			return nil
		})
	})
	registrations := func() int {
		w := world()
		w.oauth.Lock()
		defer w.oauth.Unlock()
		return w.oauth.Registrations
	}
	step(sc, `^Kleia registered itself with the authorization server$`, func() error {
		if n := registrations(); n != 1 {
			return fmt.Errorf("%d registrations", n)
		}
		return nil
	})
	step(sc, `^Kleia did not register itself$`, func() error {
		if n := registrations(); n != 0 {
			return fmt.Errorf("%d registrations", n)
		}
		return nil
	})
	step(sc, `^the token request carried the client secret "([^"]+)"$`, func(secret string) error {
		w := world()
		w.oauth.Lock()
		defer w.oauth.Unlock()
		if w.oauth.LastClientSecret != secret {
			return fmt.Errorf("client secret %q", w.oauth.LastClientSecret)
		}
		return nil
	})
	step(sc, `^the keychain holds a session for "([^"]+)"$`, func(id string) error {
		w := world()
		var tok struct {
			Access  string `json:"access_token"`
			Refresh string `json:"refresh_token"`
		}
		if err := json.Unmarshal([]byte(w.secrets.get(ports.MCPOAuthRef(id, ports.MCPOAuthToken))), &tok); err != nil {
			return fmt.Errorf("session: %w", err)
		}
		if tok.Access == "" || tok.Refresh == "" || w.secrets.get(ports.MCPOAuthRef(id, ports.MCPOAuthClient)) == "" {
			return fmt.Errorf("keychain %v", w.secrets.under(id))
		}
		return nil
	})
	step(sc, `^the keychain holds a newer session for "([^"]+)"$`, func(id string) error {
		w := world()
		return eventually(func() error {
			if now := w.secrets.get(ports.MCPOAuthRef(id, ports.MCPOAuthToken)); now == w.session || now == "" {
				return errors.New("the session was not written back")
			}
			return nil
		})
	})
	step(sc, `^the keychain holds nothing for "([^"]+)"$`, func(id string) error {
		if refs := world().secrets.under(id); len(refs) != 0 {
			return fmt.Errorf("keychain still holds %v", refs)
		}
		return nil
	})
	step(sc, `^the settings file holds no token$`, func() error {
		w := world()
		data, err := os.ReadFile(w.store.Path())
		if err != nil {
			return err
		}
		for _, leak := range []string{"at-", "rt-", "dcr-"} {
			if strings.Contains(string(data), leak) {
				return fmt.Errorf("the settings file contains %q:\n%s", leak, data)
			}
		}
		if !strings.Contains(string(data), "auth: oauth") {
			return fmt.Errorf("the settings file does not say OAuth:\n%s", data)
		}
		return nil
	})
	step(sc, `^Kleia starts again with its MCP servers$`, func() error {
		w := world()
		w.manager.Stop()
		if err := w.start(w.store.Current().MCPServers); err != nil {
			return err
		}
		w.newService()
		return nil
	})
	step(sc, `^the authorization server hands out tokens that expire at once$`, func() {
		w := world()
		w.oauth.Lock()
		w.oauth.ExpiresIn = 5 * time.Second // under oauth2's margin: every request refreshes
		w.oauth.Unlock()
	})
	step(sc, `^the authorization server revoked every token$`, func() { world().oauth.RevokeAll() })
	step(sc, `^the authorization server allows no registration$`, func() {
		w := world()
		w.oauth.Lock()
		w.oauth.NoRegistration = true
		w.oauth.Unlock()
	})
	step(sc, `^the user signs out of "([^"]+)"$`, func(id string) error {
		return world().service.SignOut(context.Background(), id)
	})
	step(sc, `^the user removes the server "([^"]+)" in the settings$`, func(id string) error {
		return world().service.Remove(context.Background(), id)
	})
	step(sc, `^the user saves the OAuth server "([^"]+)" over "([^"]+)" with the header "([^"]+)"$`, func(id, transport, header string) error {
		w := world()
		if err := w.settings(nil); err != nil {
			return err
		}
		d := wails.MCPServerDraft{
			ID: id, Transport: transport, Auth: ports.MCPAuthOAuth, Enabled: true,
			Headers: []wails.MCPVariableView{{Name: header, Value: "v"}},
		}
		if transport == ports.MCPStdio {
			d.Command, d.Headers = "x", nil
		} else {
			d.URL = w.oauth.URL
		}
		w.refusal = w.service.Add(context.Background(), d)
		return nil
	})
	step(sc, `^the server is refused with "([^"]+)" on "([^"]+)"$`, func(code, field string) error {
		c, ok := errcode.As(world().refusal)
		if !ok || string(c.Code) != code || c.Params["field"] != field {
			return fmt.Errorf("refusal %w, want %s on %s", world().refusal, code, field)
		}
		return nil
	})
}
