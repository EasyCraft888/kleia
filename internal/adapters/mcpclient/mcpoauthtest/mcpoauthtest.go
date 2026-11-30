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

	httpServer *httptest.Server
	mu         sync.Mutex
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
	issued  int
}

type grant struct {
	client, redirect, challenge string
}

// New starts the fake; it stops with the test.
func New(cleanup func(func())) *Server {
	server := &Server{
		MCP:     mcp.NewServer(&mcp.Implementation{Name: "oauth-fake", Version: "1"}, nil),
		Clients: map[string]string{}, codes: map[string]grant{}, access: map[string]bool{}, refresh: map[string]bool{},
	}
	router := http.NewServeMux()
	server.httpServer = httptest.NewServer(router)
	cleanup(server.httpServer.Close)
	server.URL, server.Issuer = server.httpServer.URL+"/mcp", server.httpServer.URL
	router.HandleFunc("/.well-known/oauth-protected-resource/mcp", server.resource)
	router.HandleFunc("/.well-known/oauth-authorization-server", server.metadata)
	router.HandleFunc("/register", server.register)
	router.HandleFunc("/authorize", server.authorize)
	router.HandleFunc("/token", server.token)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server.MCP }, nil)
	router.Handle("/mcp", auth.RequireBearerToken(server.verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: server.httpServer.URL + "/.well-known/oauth-protected-resource/mcp",
	})(handler))
	return server
}

// Lock locks the fields.
func (server *Server) Lock() { server.mu.Lock() }

// Unlock unlocks the fields.
func (server *Server) Unlock() { server.mu.Unlock() }

// Preregister declares a client of the user's, with its secret.
func (server *Server) Preregister(id string) {
	server.mu.Lock()
	defer server.mu.Unlock()
	server.Clients[id] = "*"
}

// RevokeAll revokes every access and refresh token: the next request is
// refused and the refresh fails with invalid_grant.
func (server *Server) RevokeAll() {
	server.mu.Lock()
	defer server.mu.Unlock()
	server.access, server.refresh = map[string]bool{}, map[string]bool{}
}

// ExpireAccess revokes the access tokens only: the next request refreshes.
func (server *Server) ExpireAccess() {
	server.mu.Lock()
	defer server.mu.Unlock()
	server.access = map[string]bool{}
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func (server *Server) resource(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{"resource": server.URL, "authorization_servers": []string{server.Issuer}})
}

func (server *Server) metadata(writer http.ResponseWriter, _ *http.Request) {
	server.mu.Lock()
	defer server.mu.Unlock()
	metadata := map[string]any{
		"issuer": server.Issuer, "authorization_endpoint": server.Issuer + "/authorize", "token_endpoint": server.Issuer + "/token",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none", "client_secret_post"},
	}
	if !server.NoRegistration {
		metadata["registration_endpoint"] = server.Issuer + "/register"
	}
	writeJSON(writer, http.StatusOK, metadata)
}

func (server *Server) register(writer http.ResponseWriter, request *http.Request) {
	var metadata struct {
		RedirectURIs []string `json:"redirect_uris"`
	}
	if json.NewDecoder(request.Body).Decode(&metadata) != nil || len(metadata.RedirectURIs) != 1 {
		writeJSON(writer, http.StatusBadRequest, map[string]string{"error": "invalid_client_metadata"})
		return
	}
	server.mu.Lock()
	server.issued++
	server.Registrations++
	id := "dcr-" + strconv.Itoa(server.issued)
	server.Clients[id] = metadata.RedirectURIs[0]
	server.mu.Unlock()
	writeJSON(writer, http.StatusCreated, map[string]any{"client_id": id, "redirect_uris": metadata.RedirectURIs, "token_endpoint_auth_method": "none"})
}

func (server *Server) authorize(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	redirect := query.Get("redirect_uri")
	server.mu.Lock()
	want, ok := server.Clients[query.Get("client_id")]
	if !ok || (want != "*" && want != redirect) || query.Get("code_challenge_method") != "S256" || query.Get("resource") != server.URL {
		server.mu.Unlock()
		http.Error(writer, "bad authorization request", http.StatusBadRequest)
		return
	}
	server.issued++
	code := "code-" + strconv.Itoa(server.issued)
	server.codes[code] = grant{client: query.Get("client_id"), redirect: redirect, challenge: query.Get("code_challenge")}
	server.mu.Unlock()
	back := url.Values{"state": {query.Get("state")}}
	if query.Get("deny") != "" {
		back.Set("error", "access_denied")
	} else {
		back.Set("code", code)
	}
	http.Redirect(writer, request, redirect+"?"+back.Encode(), http.StatusFound) //nolint:gosec // G710: a test double, its redirect URI checked above
}

func (server *Server) token(writer http.ResponseWriter, request *http.Request) {
	if request.ParseForm() != nil {
		writeJSON(writer, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	server.LastClientSecret = request.PostForm.Get("client_secret")
	switch request.PostForm.Get("grant_type") {
	case "authorization_code":
		grant, ok := server.codes[request.PostForm.Get("code")]
		delete(server.codes, request.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(request.PostForm.Get("code_verifier")))
		if !ok || grant.redirect != request.PostForm.Get("redirect_uri") || base64.RawURLEncoding.EncodeToString(sum[:]) != grant.challenge {
			writeJSON(writer, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
	case "refresh_token":
		refreshToken := request.PostForm.Get("refresh_token")
		if !server.refresh[refreshToken] {
			writeJSON(writer, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		delete(server.refresh, refreshToken) // rotation
		server.Refreshes++
	default:
		writeJSON(writer, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	server.issued++
	accessToken, refreshToken := "at-"+strconv.Itoa(server.issued), "rt-"+strconv.Itoa(server.issued)
	server.access[accessToken], server.refresh[refreshToken] = true, true
	life := server.ExpiresIn
	if life == 0 {
		life = time.Hour
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"access_token": accessToken, "refresh_token": refreshToken, "token_type": "Bearer", "expires_in": int(life.Seconds()),
	})
}

func (server *Server) verify(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	server.mu.Lock()
	defer server.mu.Unlock()
	if !server.access[token] {
		return nil, fmt.Errorf("%w: unknown token", auth.ErrInvalidToken)
	}
	server.Calls++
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
func (browser *Browser) Open(page string) error {
	browser.mu.Lock()
	browser.Opened = append(browser.Opened, page)
	deny, ignore := browser.Deny, browser.Ignore
	browser.mu.Unlock()
	if ignore {
		return nil
	}
	if deny {
		page += "&deny=1"
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, page, nil)
	if err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	go func() {
		response, err := http.DefaultClient.Do(request) // follows the redirection to the loopback
		if err == nil {
			_ = response.Body.Close()
		}
	}()
	return nil
}

// Pages is the number of consent pages opened.
func (browser *Browser) Pages() int {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	return len(browser.Opened)
}
