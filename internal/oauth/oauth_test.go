package oauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/easycraft/kleia/internal/ports"
)

// Scopes of the tests: Gmail's, and Graph's mail scopes.
const (
	scopeGmailRead = "https://www.googleapis.com/auth/gmail.readonly"
	scopeGmailSend = "https://www.googleapis.com/auth/gmail.send"
	scopeMailRead  = "Mail.Read"
	scopeMailSend  = "Mail.Send"
)

// authServer is a token endpoint and a consent page on loopback.
type authServer struct {
	*httptest.Server
	mu        sync.Mutex
	challenge string
	verifier  string
	refreshes int
	expires   int
	rotate    bool
	fail      int    // status of every refresh, 0 for success
	code      string // error code of a failing refresh
	scope     string
	client    string // client_id and client_secret of the last token call
	secret    string
}

func newAuth(t *testing.T) *authServer {
	t.Helper()
	a := &authServer{expires: 3600, scope: scopeGmailRead + " " + scopeGmailSend}
	a.Server = httptest.NewServer(http.HandlerFunc(a.serve))
	t.Cleanup(a.Close)
	return a
}

func (a *authServer) provider() Provider {
	p := Google(Client{}, scopeGmailRead, scopeGmailSend)
	p.AuthURL, p.TokenURL = a.URL+"/auth", a.URL+"/token"
	return p
}

func (a *authServer) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.URL.Path == "/auth" {
		a.challenge = r.URL.Query().Get("code_challenge")
		http.Redirect(w, r, r.URL.Query().Get("redirect_uri")+"?code=c1&state="+url.QueryEscape(r.URL.Query().Get("state")), http.StatusFound)
		return
	}
	_ = r.ParseForm()
	a.client, a.secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	w.Header().Set("Content-Type", "application/json")
	body := map[string]any{"access_token": "at-" + fmt.Sprint(a.refreshes), "token_type": "Bearer", "expires_in": a.expires, "scope": a.scope}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		a.verifier = r.PostForm.Get("code_verifier")
		body["refresh_token"] = "rt-0"
	case "refresh_token":
		if a.fail != 0 {
			w.WriteHeader(a.fail)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": a.code})
			return
		}
		a.refreshes++
		body["access_token"] = "at-" + fmt.Sprint(a.refreshes)
		if a.rotate {
			body["refresh_token"] = "rt-" + fmt.Sprint(a.refreshes)
		}
	}
	_ = json.NewEncoder(w).Encode(body)
}

// browser follows the consent page's redirection, as the user's click.
func browser(t *testing.T, seen *string) func(string) error {
	t.Helper()
	return func(raw string) error {
		*seen = raw
		go func() {
			resp, err := http.Get(raw) //nolint:noctx // the test's browser
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
		}()
		return nil
	}
}

func TestSignInWithPKCEAndState(t *testing.T) {
	a := newAuth(t)
	var opened string
	g, err := SignIn(context.Background(), a.provider(), "client", "secret", browser(t, &opened))
	if err != nil {
		t.Fatal(err)
	}
	if g.RefreshToken != "rt-0" || g.AccessToken != "at-0" || len(g.Scopes) != 2 {
		t.Errorf("grant %+v", g)
	}
	u, _ := url.Parse(opened)
	q := u.Query()
	state, _ := base64.RawURLEncoding.DecodeString(q.Get("state"))
	if len(state) != 32 {
		t.Errorf("state of %d bytes, want 32", len(state))
	}
	sum := sha256.Sum256([]byte(a.verifier))
	if a.verifier == "" || base64.RawURLEncoding.EncodeToString(sum[:]) != a.challenge || q.Get("code_challenge_method") != "S256" {
		t.Errorf("verifier %q does not match the challenge %q", a.verifier, a.challenge)
	}
	if q.Get("access_type") != "offline" || q.Get("prompt") != "consent" || !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") {
		t.Errorf("consent query %v", q)
	}
	// The listener is closed.
	host := strings.TrimPrefix(q.Get("redirect_uri"), "http://")
	if conn, err := net.Dial("tcp", host); err == nil {
		_ = conn.Close()
		t.Error("the loopback listener still answers")
	}
}

// startSignIn runs SignIn with an opener that hands the consent URL over,
// and follows nothing.
func startSignIn(ctx context.Context, p Provider) (<-chan string, <-chan error) {
	urls := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		_, err := SignIn(ctx, p, "client", "secret", func(raw string) error { urls <- raw; return nil })
		done <- err
	}()
	return urls, done
}

func get(t *testing.T, raw string) (int, string) {
	t.Helper()
	resp, err := http.Get(raw) //nolint:noctx // the test's browser
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestWrongStateIsTurnedAwayThenTheSignInCompletes(t *testing.T) {
	a := newAuth(t)
	urls, done := startSignIn(context.Background(), a.provider())
	u, _ := url.Parse(<-urls)
	redirect, state := u.Query().Get("redirect_uri"), u.Query().Get("state")
	if status, _ := get(t, redirect+"?code=x&state=wrong"); status != http.StatusBadRequest {
		t.Errorf("wrong state answered %d", status)
	}
	if status, _ := get(t, redirect+"/other?code=c1&state="+url.QueryEscape(state)); status != http.StatusBadRequest {
		t.Errorf("another path answered %d", status)
	}
	status, page := get(t, redirect+"?code=c1&state="+url.QueryEscape(state))
	if status != http.StatusOK {
		t.Fatalf("right state answered %d", status)
	}
	// The page carries no words: only the name, in its title.
	text := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(page, " ")
	if strings.Join(strings.Fields(text), " ") != "Kleia" {
		t.Errorf("the callback page says %q", text)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestDeniedTimeoutAndCancellation(t *testing.T) {
	a := newAuth(t)
	urls, done := startSignIn(context.Background(), a.provider())
	u, _ := url.Parse(<-urls)
	get(t, u.Query().Get("redirect_uri")+"?error=access_denied&state="+url.QueryEscape(u.Query().Get("state")))
	if err := <-done; !errors.Is(err, ErrSignInDenied) {
		t.Errorf("denied: %v", err)
	}

	signInTimeout = 50 * time.Millisecond
	t.Cleanup(func() { signInTimeout = SignInTimeout })
	_, done = startSignIn(context.Background(), a.provider())
	if err := <-done; !errors.Is(err, ErrSignInTimeout) {
		t.Errorf("timeout: %v", err)
	}
	signInTimeout = SignInTimeout

	ctx, cancel := context.WithCancel(context.Background())
	urls, done = startSignIn(ctx, a.provider())
	<-urls
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}

	_, err := SignIn(context.Background(), a.provider(), "c", "s", func(string) error { return errors.New("no browser") })
	if err == nil {
		t.Error("a browser that does not open")
	}
}

// memStore is the keychain; Set may fail.
type memStore struct {
	mu      sync.Mutex
	values  map[ports.SecretRef]string
	failSet bool
	failGet bool
}

func (s *memStore) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failGet {
		return "", errors.New("keychain locked")
	}
	v, ok := s.values[ref]
	if !ok {
		return "", fmt.Errorf("%s: %w", ref, ports.ErrSecretNotFound)
	}
	return v, nil
}

func (s *memStore) Set(_ context.Context, ref ports.SecretRef, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failSet {
		return errors.New("keychain locked")
	}
	s.values[ref] = v
	return nil
}

var account = Account{ClientID: "client", RefreshToken: "module/email/accounts/a/refreshtoken"}

func newStore() *memStore {
	return &memStore{values: map[ports.SecretRef]string{account.RefreshToken: "rt-0"}}
}

func TestSourceCachesAndRefreshes(t *testing.T) {
	a := newAuth(t)
	store := newStore()
	cache := NewCache()
	src, err := cache.Source(a.provider(), account, store)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tok, err := src.Token(context.Background())
		if err != nil || tok.Access != "at-1" || !tok.Granted(scopeGmailSend) {
			t.Fatalf("token %+v, %v", tok, err)
		}
	}
	if a.refreshes != 1 {
		t.Errorf("%d refreshes, want one", a.refreshes)
	}
	// Another refresh token under the same reference: another entry.
	store.values[account.RefreshToken] = "rt-other"
	if _, err := src.Token(context.Background()); err != nil || a.refreshes != 2 {
		t.Errorf("a new refresh token reused the access token: %d refreshes, %v", a.refreshes, err)
	}
	if cacheKey("a", "b") == cacheKey("b", "a") || cacheKey("ref", "x") == cacheKey("ref", "y") {
		t.Error("cache keys collide")
	}
}

func TestExpiresInIsHonoured(t *testing.T) {
	a := newAuth(t)
	a.expires = -60
	src, _ := NewCache().Source(a.provider(), account, newStore())
	for range 2 {
		if _, err := src.Token(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if a.refreshes != 2 {
		t.Errorf("%d refreshes of an expired token, want 2", a.refreshes)
	}
}

func TestRotatedRefreshTokenIsSaved(t *testing.T) {
	a := newAuth(t)
	a.rotate, a.expires = true, -60
	store := newStore()
	src, _ := NewCache().Source(a.provider(), account, store)
	if _, err := src.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := store.values[account.RefreshToken]; got != "rt-1" {
		t.Errorf("keychain holds %q, want the replaced rt-1", got)
	}

	// A keychain that refuses: logged with the reference, never the token.
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	store.failSet = true
	if _, err := src.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), string(account.RefreshToken)) || strings.Contains(logs.String(), "rt-2") {
		t.Errorf("log %q", logs.String())
	}
	if store.values[account.RefreshToken] != "rt-1" {
		t.Error("the stored token changed")
	}
}

func TestTokenErrors(t *testing.T) {
	a := newAuth(t)
	cases := []struct {
		status int
		code   string
		want   error
	}{
		{http.StatusBadRequest, "invalid_grant", ErrAuthFailed},
		{http.StatusUnauthorized, "invalid_client", ErrAuthFailed},
		{http.StatusServiceUnavailable, "", ErrUnreachable},
		{http.StatusTooManyRequests, "", ErrUnreachable},
	}
	for _, c := range cases {
		a.fail, a.code = c.status, c.code
		store := newStore()
		src, _ := NewCache().Source(a.provider(), account, store)
		if _, err := src.Token(context.Background()); !errors.Is(err, c.want) {
			t.Errorf("%d %s: %v, want %v", c.status, c.code, err, c.want)
		}
		if store.values[account.RefreshToken] != "rt-0" {
			t.Error("the refresh token was not kept")
		}
	}
	// No refresh token stored.
	empty := &memStore{values: map[ports.SecretRef]string{}}
	src, _ := NewCache().Source(a.provider(), account, empty)
	if _, err := src.Token(context.Background()); !errors.Is(err, ErrAuthFailed) {
		t.Errorf("no refresh token: %v", err)
	}
	// A provider that does not answer.
	down := httptest.NewServer(http.NotFoundHandler())
	p := Google(Client{})
	p.TokenURL = down.URL
	down.Close()
	src, _ = NewCache().Source(p, account, newStore())
	if _, err := src.Token(context.Background()); !errors.Is(err, ErrUnreachable) {
		t.Errorf("down: %v", err)
	}
	// A certificate that does not verify.
	tlsSrv := httptest.NewTLSServer(http.NotFoundHandler())
	defer tlsSrv.Close()
	p.TokenURL = tlsSrv.URL
	src, _ = NewCache().Source(p, account, newStore())
	if _, err := src.Token(context.Background()); !errors.Is(err, ErrTLS) {
		t.Errorf("tls: %v", err)
	}
	// A cancelled context stays cancelled.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := src.Token(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestAKeychainThatFailsIsNotRefusedCredentials(t *testing.T) {
	a := newAuth(t)
	store := newStore()
	store.failGet = true
	src, _ := NewCache().Source(a.provider(), account, store)
	_, err := src.Token(context.Background())
	if err == nil || errors.Is(err, ErrAuthFailed) || errors.Is(err, ErrUnreachable) {
		t.Errorf("failing keychain: %v, want a plain error", err)
	}
	if a.refreshes != 0 {
		t.Error("the provider was reached")
	}
}

func TestTokenCallsAreBounded(t *testing.T) {
	prev := tokenTimeout
	tokenTimeout = 50 * time.Millisecond
	t.Cleanup(func() { tokenTimeout = prev })
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) })
	p := Google(Client{})
	p.TokenURL = slow.URL
	src, _ := NewCache().Source(p, account, newStore())
	start := time.Now()
	if _, err := src.Token(context.Background()); !errors.Is(err, ErrUnreachable) {
		t.Errorf("slow refresh: %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("refresh waited %v", d)
	}
	if TokenTimeout != 30*time.Second {
		t.Errorf("TokenTimeout %v", TokenTimeout)
	}
	// A client the caller set is kept.
	own := &http.Client{}
	if c, _ := tokenContext(context.WithValue(context.Background(), oauth2.HTTPClient, own)).Value(oauth2.HTTPClient).(*http.Client); c != own {
		t.Error("the caller's client was replaced")
	}
	if c, _ := tokenContext(context.Background()).Value(oauth2.HTTPClient).(*http.Client); c == nil || c.Timeout != tokenTimeout {
		t.Error("no bounded client")
	}
}

func TestSourceRefusesANonOAuthAccount(t *testing.T) {
	c := NewCache()
	if _, err := c.Source(Google(Client{}), Account{}, newStore()); !errors.Is(err, ErrInvalidAccount) {
		t.Errorf("no OAuth: %v", err)
	}
	if _, err := c.Source(Google(Client{}), account, nil); !errors.Is(err, ErrInvalidAccount) {
		t.Errorf("no store: %v", err)
	}
	ro := ReadOnly(newStore())
	if err := ro.Set(context.Background(), "x", "y"); !errors.Is(err, errReadOnly) {
		t.Error(err)
	}
	if safeCode("Bad text!") != "no code" || safeCode("invalid_grant") != "invalid_grant" {
		t.Error("safeCode")
	}
}

func TestAConnectionTestKeepsTheStoredTokenAndCachesNothingRotated(t *testing.T) {
	a := newAuth(t)
	a.rotate = true
	store := newStore()
	cache := NewCache()
	test, _ := cache.Source(a.provider(), account, ReadOnly(store))
	tok, err := test.Token(context.Background())
	if err != nil || tok.Access != "at-1" {
		t.Fatalf("connection test: %+v, %v", tok, err)
	}
	if got := store.values[account.RefreshToken]; got != "rt-0" {
		t.Errorf("the keychain holds %q, want the stored rt-0", got)
	}
	if _, ok := cache.entries[cacheKey(account.RefreshToken, "rt-1")]; ok {
		t.Error("the cache holds an entry for the discarded rotated token")
	}
	// The saved account goes on with its stored token, from the cache.
	saved, _ := cache.Source(a.provider(), account, store)
	if tok, err := saved.Token(context.Background()); err != nil || tok.Access != "at-1" || a.refreshes != 1 {
		t.Errorf("after the test: %+v, %v, %d refreshes", tok, err, a.refreshes)
	}
}

func TestMicrosoftProvider(t *testing.T) {
	p := Microsoft("", ScopeOfflineAccess, ScopeUserRead, scopeMailRead, scopeMailSend)
	if p.AuthURL != "https://login.microsoftonline.com/common/oauth2/v2.0/authorize" ||
		p.TokenURL != "https://login.microsoftonline.com/common/oauth2/v2.0/token" {
		t.Errorf("endpoints %s %s", p.AuthURL, p.TokenURL)
	}
	if p.RedirectHost != "localhost" || len(p.AuthParams) != 0 {
		t.Errorf("redirect %s, params %v", p.RedirectHost, p.AuthParams)
	}
	for _, s := range []string{ScopeOfflineAccess, ScopeUserRead, scopeMailRead, scopeMailSend} {
		if !strings.Contains(strings.Join(p.Scopes, " "), s) {
			t.Errorf("no scope %s", s)
		}
	}
	if q := Microsoft("contoso.onmicrosoft.com"); !strings.HasPrefix(q.TokenURL, MicrosoftLogin+"/contoso.onmicrosoft.com/") {
		t.Errorf("tenant: %s", q.TokenURL)
	}
	short := Token{Scopes: []string{"User.Read", "Mail.Send"}}
	long := Token{Scopes: []string{GraphResource + "Mail.Read", GraphResource + "Mail.Send"}}
	if !short.Granted(scopeMailSend) || !long.Granted(scopeMailSend) || short.Granted(scopeMailRead) {
		t.Error("Granted: short or fully qualified")
	}
	if (Token{Scopes: []string{"https://evil.test/Mail.Send"}}).Granted(scopeMailSend) {
		t.Error("Granted: another resource")
	}
	cased := Token{Scopes: []string{"mail.send", "HTTPS://GRAPH.MICROSOFT.COM/MAIL.READ"}}
	if !cased.Granted(scopeMailSend) || !cased.Granted(scopeMailRead) {
		t.Error("Granted: scopes compare case-insensitively")
	}
	for _, bad := range []string{".", "..", "-x", ".common", "a/b", "a b", strings.Repeat("a", 65)} {
		if ValidTenant(bad) {
			t.Errorf("tenant %q is valid", bad)
		}
		if p := Microsoft(bad); p.AuthURL != "" || p.TokenURL != "" {
			t.Errorf("tenant %q gives the endpoints %s %s", bad, p.AuthURL, p.TokenURL)
		}
	}
	for _, good := range []string{"common", "organizations", "contoso.onmicrosoft.com", "9188040d-6c67-4c5b-b112-36a304b66dad"} {
		if !ValidTenant(good) {
			t.Errorf("tenant %q is invalid", good)
		}
	}
}

func TestAnAccountWithoutClientUsesTheProvidersDefault(t *testing.T) {
	a := newAuth(t)
	p := a.provider()
	builtin := Account{RefreshToken: account.RefreshToken}
	if _, err := NewCache().Source(p, builtin, newStore()); !errors.Is(err, ErrInvalidAccount) {
		t.Errorf("no client and no default: %v", err)
	}
	p.Default = Client{ID: "kleia", Secret: "kleia-secret"}
	src, err := NewCache().Source(p, builtin, newStore())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.client != "kleia" || a.secret != "kleia-secret" {
		t.Errorf("refreshed as %q/%q, want Kleia's client", a.client, a.secret)
	}
	// An account's own client, a public one, wins over the default.
	src, _ = NewCache().Source(p, account, newStore())
	if _, err := src.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.client != "client" || a.secret != "" {
		t.Errorf("refreshed as %q/%q, want the account's public client", a.client, a.secret)
	}
	if g := Google(Client{ID: "x"}); g.Default.ID != "x" {
		t.Errorf("Google's default client %+v", g.Default)
	}
}

func TestScopesAreTheCallersAndAParamIsAddedOnACopy(t *testing.T) {
	g := Google(Client{}, "a", "b")
	if strings.Join(g.Scopes, " ") != "a b" {
		t.Errorf("Google's scopes %v", g.Scopes)
	}
	hinted := g.WithAuthParam("login_hint", "alice@gmail.test")
	if hinted.AuthParams["login_hint"] != "alice@gmail.test" || hinted.AuthParams["prompt"] != "consent" {
		t.Errorf("hinted params %v", hinted.AuthParams)
	}
	if _, ok := g.AuthParams["login_hint"]; ok {
		t.Error("the provider's own params were changed")
	}
	if m := Microsoft("", "x"); strings.Join(m.Scopes, " ") != "x" {
		t.Errorf("Microsoft's scopes %v", m.Scopes)
	}
	if m := Microsoft("..", "x"); strings.Join(m.Scopes, " ") != "x" {
		t.Errorf("an invalid tenant's scopes %v", m.Scopes)
	}
}
