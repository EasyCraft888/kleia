package mcpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/oauthloopback"
	"github.com/easycraft/kleia/internal/ports"
)

// OAuth sign-in of remote servers (ADR 0044). The sign-in is an explicit
// action of the user (SignIn): a running server only sends the token of its
// stored session, refreshed when needed, and never opens a browser. A server
// whose session is missing or refused waits in StateSignInRequired.

// OwnClientPort is the port of the redirect URI of a sign-in with the
// user's own client or one of Kleia's: fixed, since a developer console
// registers an exact redirect URI. A client Kleia registers itself gets a
// random port.
const OwnClientPort = 53134

// KleiaClient is an OAuth client Kleia registered itself, on the provider's
// console, for a server that lets no client register itself (ADR 0049). Its
// secret is linked in at build time; an installed app cannot keep it, the
// sign-in rests on PKCE and the loopback redirect.
type KleiaClient struct {
	ID     string
	Secret string
}

// KleiaClients are Kleia's own clients, by the exact URL of the server they
// sign in to: a server at another address, whatever its id, never gets one,
// since its authorization server comes from its own metadata.
type KleiaClients map[string]KleiaClient

// For returns Kleia's client for a server URL.
func (k KleiaClients) For(url string) (KleiaClient, bool) {
	c, ok := k[url]
	return c, ok && c.ID != ""
}

var (
	errSignInRequired   = errors.New("mcp: sign-in required")
	errSignInDenied     = errors.New("mcp: the access was refused")
	errOAuthUnsupported = errors.New("mcp: the server does not let Kleia register itself")
	errNoChallenge      = errors.New("mcp: the server asks for no sign-in")
	errAuthURL          = errors.New("mcp: the authorization page is not https")
)

// SecretStore is the keychain: the secrets of the servers are read from it,
// and the OAuth sessions written to it.
type SecretStore interface {
	ports.Secrets
	Set(ctx context.Context, ref ports.SecretRef, value string) error
	Delete(ctx context.Context, ref ports.SecretRef) error
}

// storedClient is the OAuth client of a session, as the sign-in resolved
// it: registered on the fly, or the user's own.
type storedClient struct {
	ClientID     string   `json:"clientId"`
	ClientSecret string   `json:"clientSecret,omitempty"`
	AuthURL      string   `json:"authUrl"`
	TokenURL     string   `json:"tokenUrl"`
	AuthStyle    int      `json:"authStyle,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
}

func (c storedClient) config() *oauth2.Config {
	return &oauth2.Config{
		ClientID: c.ClientID, ClientSecret: c.ClientSecret, Scopes: c.Scopes,
		Endpoint: oauth2.Endpoint{AuthURL: c.AuthURL, TokenURL: c.TokenURL, AuthStyle: oauth2.AuthStyle(c.AuthStyle)},
	}
}

// SignedIn tells whether the keychain holds a session for the server.
func SignedIn(ctx context.Context, secrets ports.Secrets, id string) bool {
	if secrets == nil {
		return false
	}
	_, err := secrets.Get(ctx, ports.MCPOAuthRef(id, ports.MCPOAuthToken))
	return err == nil
}

// sessionHandler is the OAuth handler of a running server, from its stored
// session; errSignInRequired when there is none.
func (d *Deps) sessionHandler(ctx context.Context, id string) (auth.OAuthHandler, error) {
	if d.Secrets == nil {
		return nil, errSignInRequired
	}
	rawClient, err := d.Secrets.Get(ctx, ports.MCPOAuthRef(id, ports.MCPOAuthClient))
	if err != nil {
		return nil, errors.Join(errSignInRequired, err)
	}
	rawToken, err := d.Secrets.Get(ctx, ports.MCPOAuthRef(id, ports.MCPOAuthToken))
	if err != nil {
		return nil, errors.Join(errSignInRequired, err)
	}
	var client storedClient
	var tok oauth2.Token
	if json.Unmarshal([]byte(rawClient), &client) != nil || json.Unmarshal([]byte(rawToken), &tok) != nil {
		return nil, fmt.Errorf("%w: unreadable session", errSignInRequired)
	}
	refresh := context.WithValue(context.Background(), oauth2.HTTPClient, d.httpClient())
	src := &persistingSource{
		base: client.config().TokenSource(refresh, &tok), last: tok.AccessToken,
		save: func(t *oauth2.Token) error { return d.saveToken(context.Background(), id, t) },
	}
	return sessionHandler{src}, nil
}

func (d *Deps) httpClient() *http.Client {
	if d.HTTPClient != nil {
		return d.HTTPClient
	}
	return http.DefaultClient
}

func (d *Deps) saveToken(ctx context.Context, id string, t *oauth2.Token) error {
	raw, err := json.Marshal(t) //nolint:gosec // G117: the token goes to the keychain only
	if err != nil {
		return fmt.Errorf("mcp: token: %w", err)
	}
	if err := d.Secrets.Set(ctx, ports.MCPOAuthRef(id, ports.MCPOAuthToken), string(raw)); err != nil {
		return fmt.Errorf("mcp: save the token: %w", err)
	}
	return nil
}

// sessionHandler sends the session's token. A request refused anyway (the
// token was revoked, or the refresh refused) means the user signs in
// again: it never opens a browser itself.
type sessionHandler struct{ src oauth2.TokenSource }

func (h sessionHandler) TokenSource(context.Context) (oauth2.TokenSource, error) { return h.src, nil }

func (sessionHandler) Authorize(_ context.Context, _ *http.Request, resp *http.Response) error {
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return errSignInRequired
}

// persistingSource writes every new token back to the keychain: a rotated
// refresh token survives a restart of Kleia.
type persistingSource struct {
	mu   sync.Mutex
	base oauth2.TokenSource
	last string // access token last written
	save func(*oauth2.Token) error
}

func (p *persistingSource) Token() (*oauth2.Token, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	tok, err := p.base.Token()
	if err != nil {
		return nil, err //nolint:wrapcheck // the transport reads oauth2.RetrieveError
	}
	if tok.AccessToken != p.last {
		if err := p.save(tok); err != nil {
			return nil, err
		}
		p.last = tok.AccessToken
	}
	return tok, nil
}

// signIn runs the MCP authorization flow for the server: it asks the
// server, unauthenticated, for the challenge that names its authorization
// server, then has the SDK's handler discover it, use the user's client,
// else Kleia's own client for that server, else register Kleia, open the
// consent page and exchange the code. The session is written to the
// keychain, client first.
func (d *Deps) signIn(ctx context.Context, cfg ports.MCPServerConfig) error {
	if d.Open == nil || d.Secrets == nil {
		return errors.New("mcp: no browser or no keychain")
	}
	var creds *oauthex.ClientCredentials
	if cfg.OAuthClientID != "" {
		creds = &oauthex.ClientCredentials{ClientID: cfg.OAuthClientID}
		if secret, err := d.Secrets.Get(ctx, ports.MCPOAuthRef(cfg.ID, ports.MCPOAuthClientSecret)); err == nil && secret != "" {
			creds.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: secret}
		}
	} else if k, ok := d.KleiaClients.For(cfg.URL); ok {
		creds = &oauthex.ClientCredentials{ClientID: k.ID}
		if k.Secret != "" {
			creds.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: k.Secret}
		}
	}
	port := 0
	if creds != nil {
		port = d.OwnClientPort
		if port == 0 {
			port = OwnClientPort
		}
	}
	l, err := oauthloopback.Listen("127.0.0.1", port)
	if err != nil {
		return err //nolint:wrapcheck // already says what failed
	}
	defer l.Close()
	var got struct {
		cfg *oauth2.Config
		tok *oauth2.Token
	}
	hc := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL:         l.Redirect,
		RequestRefreshToken: true,
		Client:              d.httpClient(),
		AuthorizationCodeFetcher: func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			return d.consent(ctx, l, args.URL)
		},
		NewTokenSource: func(_ context.Context, c *oauth2.Config, t *oauth2.Token) (oauth2.TokenSource, error) {
			got.cfg, got.tok = c, t
			return oauth2.StaticTokenSource(t), nil
		},
	}
	if creds != nil {
		hc.PreregisteredClient = creds
	} else {
		hc.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "Kleia", RedirectURIs: []string{l.Redirect},
			GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"},
			TokenEndpointAuthMethod: "none",
		}}
	}
	h, err := auth.NewAuthorizationCodeHandler(hc)
	if err != nil {
		return fmt.Errorf("mcp: sign-in: %w", err)
	}
	req, resp, err := d.challenge(ctx, cfg) //nolint:bodyclose // Authorize closes it
	if err != nil {
		return err
	}
	if err := h.Authorize(ctx, req, resp); err != nil {
		if strings.Contains(err.Error(), "no configured client registration methods") {
			return errors.Join(errOAuthUnsupported, err)
		}
		return fmt.Errorf("mcp: sign-in: %w", err)
	}
	if got.tok == nil || got.cfg == nil {
		return errors.New("mcp: sign-in: no token")
	}
	client := storedClient{
		ClientID: got.cfg.ClientID, ClientSecret: got.cfg.ClientSecret, AuthURL: got.cfg.Endpoint.AuthURL,
		TokenURL: got.cfg.Endpoint.TokenURL, AuthStyle: int(got.cfg.Endpoint.AuthStyle), Scopes: got.cfg.Scopes,
	}
	raw, err := json.Marshal(client) //nolint:gosec // G117: the client goes to the keychain only
	if err != nil {
		return fmt.Errorf("mcp: client: %w", err)
	}
	if err := d.Secrets.Set(ctx, ports.MCPOAuthRef(cfg.ID, ports.MCPOAuthClient), string(raw)); err != nil {
		return fmt.Errorf("mcp: save the client: %w", err)
	}
	return d.saveToken(ctx, cfg.ID, got.tok)
}

// consent sends the browser to the authorization page and waits for its
// answer on the loopback.
func (d *Deps) consent(ctx context.Context, l *oauthloopback.Listener, page string) (*auth.AuthorizationResult, error) {
	u, err := url.Parse(page)
	if err != nil || !safePage(u) {
		return nil, errAuthURL
	}
	state := u.Query().Get("state")
	timeout := d.SignInTimeout
	if timeout == 0 {
		timeout = oauthloopback.Timeout
	}
	cb, err := l.Await(ctx, state, timeout, func() error { return d.Open(page) })
	if err != nil {
		return nil, err //nolint:wrapcheck // ErrTimeout, ctx's error or the browser's, read by signInError
	}
	if cb.Error != "" || cb.Code == "" {
		return nil, errSignInDenied
	}
	return &auth.AuthorizationResult{Code: cb.Code, State: state, Iss: cb.Iss}, nil
}

// safePage accepts an https page, or an http one on loopback (a local
// authorization server).
func safePage(u *url.URL) bool {
	if u.Scheme == "https" && u.Host != "" {
		return true
	}
	if u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// initialize is the request that draws the server's challenge.
var initialize = []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25",` +
	`"capabilities":{},"clientInfo":{"name":"kleia","version":"0"}}}`)

// challenge sends an unauthenticated initialize to the server, with its
// other headers: an OAuth server answers 401 with the challenge the
// handler reads.
func (d *Deps) challenge(ctx context.Context, cfg ports.MCPServerConfig) (*http.Request, *http.Response, error) {
	e, err := endpointOf(ctx, cfg, d.Secrets)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(initialize))
	if err != nil {
		return nil, nil, fmt.Errorf("mcp: sign-in: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range e.Headers {
		req.Header.Set(k, v)
	}
	c := d.httpClient()
	client := &http.Client{Transport: c.Transport, Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("mcp: sign-in: %w", err)
	}
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return nil, nil, errNoChallenge
	}
	return req, resp, nil
}

// signInError is the error code of a failed sign-in.
func signInError(id string, err error) *errcode.Error {
	code := errcode.MCPSignInFailed
	switch {
	case errors.Is(err, errSignInDenied):
		code = errcode.MCPSignInDenied
	case errors.Is(err, oauthloopback.ErrTimeout):
		code = errcode.MCPSignInTimeout
	case errors.Is(err, context.Canceled):
		code = errcode.MCPSignInCancelled
	case errors.Is(err, errOAuthUnsupported):
		code = errcode.MCPOAuthUnsupported
	}
	return errcode.Wrap(code, err, "id", id)
}

// deleteSession removes the server's OAuth entries from the keychain.
func deleteSession(ctx context.Context, secrets SecretStore, id string) error {
	var errs []error
	for _, name := range []string{ports.MCPOAuthToken, ports.MCPOAuthClient} {
		if err := secrets.Delete(ctx, ports.MCPOAuthRef(id, name)); err != nil && !errors.Is(err, ports.ErrSecretNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
