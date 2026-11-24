// Package mcpoauthtest is a remote MCP server behind OAuth, on loopback,
// for the tests of the MCP sign-in (ADR 0044): the protected resource
// metadata, an authorization server (metadata, dynamic client
// registration, authorization with PKCE, tokens with rotation) and the MCP
// endpoint, which refuses any request without one of its access tokens.
// Browser plays the user's browser: it consents, or refuses, and follows
// the redirection back to Kleia's loopback.
package mcpoauthtest

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server is the fake. Its fields are read and changed under Lock.
type Server struct {
	// MCP is the server behind the endpoint: tests add their tools to it.
	MCP *mcp.Server
	// URL is the MCP endpoint; Issuer the authorization server.
	URL, Issuer string

	srv *httptest.Server
	mu  sync.Mutex
	// NoRegistration: the authorization server allows no dynamic client
	// registration (Slack, Asana…).
	NoRegistration bool
	// ExpiresIn is the lifetime of an access token; 0: an hour.
	ExpiresIn time.Duration
	// Clients are the registered clients, by id, with their redirect URI;
	// PreregisteredClient is accepted with any loopback redirect.
	Clients map[string]string
	// Registrations counts the dynamic registrations.
	Registrations int
	// Refreshes counts the refresh grants served.
	Refreshes int
	// Calls counts the authorized MCP requests.
	Calls int
	// LastClientSecret is the secret the last token request carried.
	LastClientSecret string

	codes   map[string]grant
	access  map[string]bool
	refresh map[string]bool
	n       int
}

type grant struct {
	client, redirect, challenge string
}

// New starts the fake; it stops with the test.
func New(cleanup func(func())) *Server {
	s := &Server{
		MCP:     mcp.NewServer(&mcp.Implementation{Name: "oauth-fake", Version: "1"}, nil),
		Clients: map[string]string{}, codes: map[string]grant{}, access: map[string]bool{}, refresh: map[string]bool{},
	}
	mux := http.NewServeMux()
	s.srv = httptest.NewServer(mux)
	cleanup(s.srv.Close)
	s.URL, s.Issuer = s.srv.URL+"/mcp", s.srv.URL
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", s.resource)
	mux.HandleFunc("/.well-known/oauth-authorization-server", s.metadata)
	mux.HandleFunc("/register", s.register)
	mux.HandleFunc("/authorize", s.authorize)
	mux.HandleFunc("/token", s.token)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.MCP }, nil)
	mux.Handle("/mcp", auth.RequireBearerToken(s.verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: s.srv.URL + "/.well-known/oauth-protected-resource/mcp",
	})(handler))
	return s
}

// Lock locks the fields.
func (s *Server) Lock() { s.mu.Lock() }

// Unlock unlocks the fields.
func (s *Server) Unlock() { s.mu.Unlock() }

// Preregister declares a client of the user's, with its secret.
func (s *Server) Preregister(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Clients[id] = "*"
}

// RevokeAll revokes every access and refresh token: the next request is
// refused and the refresh fails with invalid_grant.
func (s *Server) RevokeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access, s.refresh = map[string]bool{}, map[string]bool{}
}

// ExpireAccess revokes the access tokens only: the next request refreshes.
func (s *Server) ExpireAccess() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = map[string]bool{}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) resource(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"resource": s.URL, "authorization_servers": []string{s.Issuer}})
}

func (s *Server) metadata(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[string]any{
		"issuer": s.Issuer, "authorization_endpoint": s.Issuer + "/authorize", "token_endpoint": s.Issuer + "/token",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none", "client_secret_post"},
	}
	if !s.NoRegistration {
		m["registration_endpoint"] = s.Issuer + "/register"
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var meta struct {
		RedirectURIs []string `json:"redirect_uris"`
	}
	if json.NewDecoder(r.Body).Decode(&meta) != nil || len(meta.RedirectURIs) != 1 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client_metadata"})
		return
	}
	s.mu.Lock()
	s.n++
	s.Registrations++
	id := "dcr-" + strconv.Itoa(s.n)
	s.Clients[id] = meta.RedirectURIs[0]
	s.mu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{"client_id": id, "redirect_uris": meta.RedirectURIs, "token_endpoint_auth_method": "none"})
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirect := q.Get("redirect_uri")
	s.mu.Lock()
	want, ok := s.Clients[q.Get("client_id")]
	if !ok || (want != "*" && want != redirect) || q.Get("code_challenge_method") != "S256" || q.Get("resource") != s.URL {
		s.mu.Unlock()
		http.Error(w, "bad authorization request", http.StatusBadRequest)
		return
	}
	s.n++
	code := "code-" + strconv.Itoa(s.n)
	s.codes[code] = grant{client: q.Get("client_id"), redirect: redirect, challenge: q.Get("code_challenge")}
	s.mu.Unlock()
	back := url.Values{"state": {q.Get("state")}}
	if q.Get("deny") != "" {
		back.Set("error", "access_denied")
	} else {
		back.Set("code", code)
	}
	http.Redirect(w, r, redirect+"?"+back.Encode(), http.StatusFound) //nolint:gosec // G710: a test double, its redirect URI checked above
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if r.ParseForm() != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.LastClientSecret = r.PostForm.Get("client_secret")
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		g, ok := s.codes[r.PostForm.Get("code")]
		delete(s.codes, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || g.redirect != r.PostForm.Get("redirect_uri") || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
	case "refresh_token":
		rt := r.PostForm.Get("refresh_token")
		if !s.refresh[rt] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		delete(s.refresh, rt) // rotation
		s.Refreshes++
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	s.n++
	at, rt := "at-"+strconv.Itoa(s.n), "rt-"+strconv.Itoa(s.n)
	s.access[at], s.refresh[rt] = true, true
	life := s.ExpiresIn
	if life == 0 {
		life = time.Hour
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": at, "refresh_token": rt, "token_type": "Bearer", "expires_in": int(life.Seconds()),
	})
}

func (s *Server) verify(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.access[token] {
		return nil, fmt.Errorf("%w: unknown token", auth.ErrInvalidToken)
	}
	s.Calls++
	return &auth.TokenInfo{Expiration: time.Now().Add(time.Hour)}, nil
}

// Browser plays the user's browser: it opens the consent page, which
// consents (or refuses, when Deny), and follows the redirection back to
// Kleia. Opened counts the pages; a page it cannot open fails the
// sign-in.
type Browser struct {
	Deny bool
	// Ignore: the user never answers (the sign-in times out).
	Ignore bool
	mu     sync.Mutex
	Opened []string
}

// Open is the Deps.Open of the MCP client.
func (b *Browser) Open(page string) error {
	b.mu.Lock()
	b.Opened = append(b.Opened, page)
	deny, ignore := b.Deny, b.Ignore
	b.mu.Unlock()
	if ignore {
		return nil
	}
	if deny {
		page += "&deny=1"
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, page, nil)
	if err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	go func() {
		resp, err := http.DefaultClient.Do(req) // follows the redirection to the loopback
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	return nil
}

// Pages is the number of consent pages opened.
func (b *Browser) Pages() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.Opened)
}
