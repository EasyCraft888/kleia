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
func (clients KleiaClients) For(url string) (KleiaClient, bool) {
	client, ok := clients[url]
	return client, ok && client.ID != ""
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

func (stored storedClient) config() *oauth2.Config {
	return &oauth2.Config{
		ClientID: stored.ClientID, ClientSecret: stored.ClientSecret, Scopes: stored.Scopes,
		Endpoint: oauth2.Endpoint{AuthURL: stored.AuthURL, TokenURL: stored.TokenURL, AuthStyle: oauth2.AuthStyle(stored.AuthStyle)},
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
func (dependencies *Deps) sessionHandler(ctx context.Context, id string) (auth.OAuthHandler, error) {
	if dependencies.Secrets == nil {
		return nil, errSignInRequired
	}
	rawClient, err := dependencies.Secrets.Get(ctx, ports.MCPOAuthRef(id, ports.MCPOAuthClient))
	if err != nil {
		return nil, errors.Join(errSignInRequired, err)
	}
	rawToken, err := dependencies.Secrets.Get(ctx, ports.MCPOAuthRef(id, ports.MCPOAuthToken))
	if err != nil {
		return nil, errors.Join(errSignInRequired, err)
	}
	var client storedClient
	var token oauth2.Token
	if json.Unmarshal([]byte(rawClient), &client) != nil || json.Unmarshal([]byte(rawToken), &token) != nil {
		return nil, fmt.Errorf("%w: unreadable session", errSignInRequired)
	}
	refresh := context.WithValue(context.Background(), oauth2.HTTPClient, dependencies.httpClient())
	source := &persistingSource{
		base: client.config().TokenSource(refresh, &token), last: token.AccessToken,
		save: func(token *oauth2.Token) error { return dependencies.saveToken(context.Background(), id, token) },
	}
	return sessionHandler{source}, nil
}

func (dependencies *Deps) httpClient() *http.Client {
	if dependencies.HTTPClient != nil {
		return dependencies.HTTPClient
	}
	return http.DefaultClient
}

func (dependencies *Deps) saveToken(ctx context.Context, id string, token *oauth2.Token) error {
	raw, err := json.Marshal(token) //nolint:gosec // G117: the token goes to the keychain only
	if err != nil {
		return fmt.Errorf("mcp: token: %w", err)
	}
	if err := dependencies.Secrets.Set(ctx, ports.MCPOAuthRef(id, ports.MCPOAuthToken), string(raw)); err != nil {
		return fmt.Errorf("mcp: save the token: %w", err)
	}
	return nil
}

// sessionHandler sends the session's token. A request refused anyway (the
// token was revoked, or the refresh refused) means the user signs in
// again: it never opens a browser itself.
type sessionHandler struct{ source oauth2.TokenSource }

func (handler sessionHandler) TokenSource(context.Context) (oauth2.TokenSource, error) {
	return handler.source, nil
}

func (sessionHandler) Authorize(_ context.Context, _ *http.Request, response *http.Response) error {
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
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

func (source *persistingSource) Token() (*oauth2.Token, error) {
	source.mu.Lock()
	defer source.mu.Unlock()
	token, err := source.base.Token()
	if err != nil {
		return nil, err //nolint:wrapcheck // the transport reads oauth2.RetrieveError
	}
	if token.AccessToken != source.last {
		if err := source.save(token); err != nil {
			return nil, err
		}
		source.last = token.AccessToken
	}
	return token, nil
}

// signIn runs the MCP authorization flow for the server: it asks the
// server, unauthenticated, for the challenge that names its authorization
// server, then has the SDK's handler discover it, use the user's client,
// else Kleia's own client for that server, else register Kleia, open the
// consent page and exchange the code. The session is written to the
// keychain, client first.
func (dependencies *Deps) signIn(ctx context.Context, config ports.MCPServerConfig) error {
	if dependencies.Open == nil || dependencies.Secrets == nil {
		return errors.New("mcp: no browser or no keychain")
	}
	var credentials *oauthex.ClientCredentials
	if config.OAuthClientID != "" {
		credentials = &oauthex.ClientCredentials{ClientID: config.OAuthClientID}
		if secret, err := dependencies.Secrets.Get(ctx, ports.MCPOAuthRef(config.ID, ports.MCPOAuthClientSecret)); err == nil && secret != "" {
			credentials.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: secret}
		}
	} else if client, ok := dependencies.KleiaClients.For(config.URL); ok {
		credentials = &oauthex.ClientCredentials{ClientID: client.ID}
		if client.Secret != "" {
			credentials.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: client.Secret}
		}
	}
	port := 0
	if credentials != nil {
		port = dependencies.OwnClientPort
		if port == 0 {
			port = OwnClientPort
		}
	}
	listener, err := oauthloopback.Listen("127.0.0.1", port)
	if err != nil {
		return err //nolint:wrapcheck // already says what failed
	}
	defer listener.Close()
	var got struct {
		config *oauth2.Config
		token  *oauth2.Token
	}
	handlerConfig := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL:         listener.Redirect,
		RequestRefreshToken: true,
		Client:              dependencies.httpClient(),
		AuthorizationCodeFetcher: func(ctx context.Context, arguments *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			return dependencies.consent(ctx, listener, arguments.URL)
		},
		NewTokenSource: func(_ context.Context, config *oauth2.Config, token *oauth2.Token) (oauth2.TokenSource, error) {
			got.config, got.token = config, token
			return oauth2.StaticTokenSource(token), nil
		},
	}
	if credentials != nil {
		handlerConfig.PreregisteredClient = credentials
	} else {
		handlerConfig.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "Kleia", RedirectURIs: []string{listener.Redirect},
			GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"},
			TokenEndpointAuthMethod: "none",
		}}
	}
	handler, err := auth.NewAuthorizationCodeHandler(handlerConfig)
	if err != nil {
		return fmt.Errorf("mcp: sign-in: %w", err)
	}
	request, response, err := dependencies.challenge(ctx, config) //nolint:bodyclose // Authorize closes it
	if err != nil {
		return err
	}
	if err := handler.Authorize(ctx, request, response); err != nil {
		if strings.Contains(err.Error(), "no configured client registration methods") {
			return errors.Join(errOAuthUnsupported, err)
		}
		return fmt.Errorf("mcp: sign-in: %w", err)
	}
	if got.token == nil || got.config == nil {
		return errors.New("mcp: sign-in: no token")
	}
	client := storedClient{
		ClientID: got.config.ClientID, ClientSecret: got.config.ClientSecret, AuthURL: got.config.Endpoint.AuthURL,
		TokenURL: got.config.Endpoint.TokenURL, AuthStyle: int(got.config.Endpoint.AuthStyle), Scopes: got.config.Scopes,
	}
	raw, err := json.Marshal(client) //nolint:gosec // G117: the client goes to the keychain only
	if err != nil {
		return fmt.Errorf("mcp: client: %w", err)
	}
	if err := dependencies.Secrets.Set(ctx, ports.MCPOAuthRef(config.ID, ports.MCPOAuthClient), string(raw)); err != nil {
		return fmt.Errorf("mcp: save the client: %w", err)
	}
	return dependencies.saveToken(ctx, config.ID, got.token)
}

// consent sends the browser to the authorization page and waits for its
// answer on the loopback.
func (dependencies *Deps) consent(ctx context.Context, listener *oauthloopback.Listener, page string) (*auth.AuthorizationResult, error) {
	parsed, err := url.Parse(page)
	if err != nil || !safePage(parsed) {
		return nil, errAuthURL
	}
	state := parsed.Query().Get("state")
	timeout := dependencies.SignInTimeout
	if timeout == 0 {
		timeout = oauthloopback.Timeout
	}
	callback, err := listener.Await(ctx, state, timeout, func() error { return dependencies.Open(page) })
	if err != nil {
		return nil, err //nolint:wrapcheck // ErrTimeout, ctx's error or the browser's, read by signInError
	}
	if callback.Error != "" || callback.Code == "" {
		return nil, errSignInDenied
	}
	return &auth.AuthorizationResult{Code: callback.Code, State: state, Iss: callback.Iss}, nil
}

// safePage accepts an https page, or an http one on loopback (a local
// authorization server).
func safePage(page *url.URL) bool {
	if page.Scheme == "https" && page.Host != "" {
		return true
	}
	if page.Scheme != "http" {
		return false
	}
	host := page.Hostname()
	address := net.ParseIP(host)
	return host == "localhost" || (address != nil && address.IsLoopback())
}

// initialize is the request that draws the server's challenge.
var initialize = []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25",` +
	`"capabilities":{},"clientInfo":{"name":"kleia","version":"0"}}}`)

// challenge sends an unauthenticated initialize to the server, with its
// other headers: an OAuth server answers 401 with the challenge the
// handler reads.
func (dependencies *Deps) challenge(ctx context.Context, config ports.MCPServerConfig) (*http.Request, *http.Response, error) {
	endpoint, err := endpointOf(ctx, config, dependencies.Secrets)
	if err != nil {
		return nil, nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, config.URL, bytes.NewReader(initialize))
	if err != nil {
		return nil, nil, fmt.Errorf("mcp: sign-in: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	for key, value := range endpoint.Headers {
		request.Header.Set(key, value)
	}
	baseClient := dependencies.httpClient()
	client := &http.Client{Transport: baseClient.Transport, Timeout: 30 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return nil, nil, fmt.Errorf("mcp: sign-in: %w", err)
	}
	if response.StatusCode != http.StatusUnauthorized && response.StatusCode != http.StatusForbidden {
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		return nil, nil, errNoChallenge
	}
	return request, response, nil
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
	var failures []error
	for _, name := range []string{ports.MCPOAuthToken, ports.MCPOAuthClient} {
		if err := secrets.Delete(ctx, ports.MCPOAuthRef(id, name)); err != nil && !errors.Is(err, ports.ErrSecretNotFound) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
