package acceptance_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// googleFake is Google on loopback, for the Gmail scenarios (E10-7): its
// authorization server, its Gmail API and the system browser the user signs
// in with. Nothing here reaches the network.
//
//   - The authorization server is plain HTTP on 127.0.0.1, as a provider
//     made of an authorization URL and a token URL reaches it. Its consent
//     page answers at once, as the user's choice in the scenario says: a
//     redirection to the redirect URI with a code, or with error=
//     access_denied. Its token endpoint checks what a real one checks: the
//     client and its secret, the code given once to that redirect URI, the
//     PKCE verifier of the challenge (S256), the refresh token.
//   - The Gmail API answers over TLS, with the test certificate, the
//     requests of the REST API v1 under /gmail/v1/users/me that the adapter
//     needs; every other request that would change the mailbox (modify,
//     trash, delete, import, insert, drafts…) is recorded and refused. A
//     request without a valid access token is refused with 401.
//   - The browser follows the consent page's redirection to Kleia's
//     loopback listener, as a real one would after the user's click.
//
// The fake keeps every access token it issued valid for the Gmail API: when
// the scenario wants them expired, it hands them out already expired
// (expires_in < 0), so that the only way to observe their renewal is
// Google's count of renewals.
type googleFake struct {
	mu sync.Mutex

	auth *httptest.Server // the authorization server (plain HTTP)
	api  *httptest.Server // the Gmail API (TLS)

	clients map[string]string // client id → client secret
	// kleia is Kleia's own client and its secret, as the build links them
	// in (ADR 0042): empty for a build without one.
	kleia    [2]string
	accounts map[string]*googleAccount
	user     string // the Google account the browser is signed in to

	// What the user does on the consent page.
	consent consentChoice
	granted []string // the scopes granted; nil grants every scope asked

	// Tokens.
	codes       map[string]authCode
	refresh     map[string]refreshGrant // refresh token → grant
	access      map[string]accessGrant  // access token → grant
	expired     bool                    // access tokens are issued already expired
	rotate      bool                    // every renewal hands out a new refresh token
	refreshFail string                  // "invalid_grant", "server_error" or "" (renewals succeed)

	// What Google received.
	consents  []url.Values // the consent page's requests, as the browser opened them
	exchanges []exchange   // the code exchanges
	renewals  int          // the refresh-token grants that succeeded
	changes   []string     // requests that would have changed a mailbox
	fetched   []string     // attachments downloaded
	sent      []gmailSend  // messages/send

	// The browser.
	opened   []string // the URLs Kleia asked the browser to open
	stray    *int     // the status the stray request to the loopback got
	redirect string   // the redirect URI of the latest consent
	browser  []error  // what went wrong in the browser
	onOpen   func()   // runs when the browser opens, before anything is followed
	browsing sync.WaitGroup
}

// consentChoice is what the user does on Google's consent page.
type consentChoice int

const (
	consentAllow  consentChoice = iota // the user allows the access asked
	consentDeny                        // the user refuses: error=access_denied
	consentIgnore                      // the page stays open, nothing is clicked
	consentStray                       // another page calls the redirect URI first, with another state
)

// Gmail scopes, as Google names them.
const (
	scopeGmailRead = "https://www.googleapis.com/auth/gmail.readonly"
	scopeGmailSend = "https://www.googleapis.com/auth/gmail.send"
)

// gmailScope is the full name of a scope the scenarios name short.
func gmailScope(short string) (string, error) {
	switch short {
	case "gmail.readonly":
		return scopeGmailRead, nil
	case "gmail.send":
		return scopeGmailSend, nil
	}
	return "", fmt.Errorf("unknown Gmail scope %q", short)
}

// googleAccount is a Google account and its Gmail mailbox.
type googleAccount struct {
	address  string
	messages []*gmailMessage
}

// gmailMessage is a message of a Gmail mailbox.
type gmailMessage struct {
	id, thread string
	from, to   string
	subject    string
	date       time.Time
	unread     bool
	text, html string
	attachment string // the file name of its one attachment, if any
	messageID  string // Message-ID, angle brackets included
	references string
	inReplyTo  string
}

type authCode struct {
	client, redirect, challenge, user string
	scopes                            []string
	used                              bool
}

type refreshGrant struct {
	client, user string
	scopes       []string
	valid        bool
	latest       bool // the most recent refresh token of its user
}

type accessGrant struct {
	user   string
	scopes []string
}

// exchange is a code exchange the token endpoint received.
type exchange struct {
	redirect      string
	verifierMatch bool
}

// gmailSend is a message the Gmail API was given to send.
type gmailSend struct {
	raw    []byte
	thread string
	user   string
	// upload: the message came through the multipart upload endpoint
	// (E46-1), not as JSON on messages/send.
	upload bool
}

func newGoogleFake() *googleFake {
	return &googleFake{
		clients:  map[string]string{},
		accounts: map[string]*googleAccount{},
		codes:    map[string]authCode{},
		refresh:  map[string]refreshGrant{},
		access:   map[string]accessGrant{},
	}
}

// start starts the authorization server and the Gmail API, once.
func (g *googleFake) start() error {
	if g.auth != nil {
		return nil
	}
	tc, err := testCertificate()
	if err != nil {
		return err
	}
	g.auth = httptest.NewServer(http.HandlerFunc(g.serveAuth))
	g.api = httptest.NewUnstartedServer(http.HandlerFunc(g.serveAPI))
	g.api.TLS = &tls.Config{Certificates: []tls.Certificate{tc.cert}, MinVersion: tls.VersionTLS12}
	g.api.StartTLS()
	return nil
}

func (g *googleFake) close() {
	if g == nil {
		return
	}
	g.browsing.Wait()
	if g.auth != nil {
		g.auth.Close()
	}
	if g.api != nil {
		g.api.Close()
	}
}

// started tells whether the scenario set Google up.
func (g *googleFake) started() bool { return g != nil && g.auth != nil }

// Endpoints, as an OAuth provider and the Gmail adapter are given them.

func (g *googleFake) authURL() string  { return g.auth.URL + "/o/oauth2/v2/auth" }
func (g *googleFake) tokenURL() string { return g.auth.URL + "/token" }
func (g *googleFake) apiBase() string  { return g.api.URL + "/gmail/v1/users/me" }

// apiClient is an HTTP client that trusts the Gmail API's certificate, and
// nothing else.
func (g *googleFake) apiClient() (*http.Client, error) {
	tc, err := testCertificate()
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(tc.cert.Leaf)
	return &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}},
		Timeout:   10 * time.Second,
	}, nil
}

// Scenery.

func (g *googleFake) knows(client, secret, user string) error {
	if err := g.start(); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.clients[client] = secret
	g.user = user
	g.mailbox(user)
	return nil
}

// mailbox is the Gmail mailbox of a Google account; the caller holds g.mu.
func (g *googleFake) mailbox(user string) *googleAccount {
	a, ok := g.accounts[user]
	if !ok {
		a = &googleAccount{address: user}
		g.accounts[user] = a
	}
	return a
}

func (g *googleFake) hold(user string, m *gmailMessage) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if m.thread == "" {
		m.thread = "t-" + m.id
	}
	if m.text == "" && m.html == "" {
		m.text = "Hello Alice."
	}
	if m.to == "" {
		m.to = user
	}
	a := g.mailbox(user)
	a.messages = append(a.messages, m)
}

// message finds a message of any mailbox by its subject.
func (g *googleFake) message(subject string) (*gmailMessage, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, a := range g.accounts {
		for _, m := range a.messages {
			if m.subject == subject {
				return m, nil
			}
		}
	}
	return nil, fmt.Errorf("no Gmail mailbox holds %q", subject)
}

// signedIn hands out a refresh token for the Google account, as a consent
// given earlier did: what the keychain holds for an account saved before.
func (g *googleFake) signedIn(client, user string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.clients[client]; !ok {
		return "", fmt.Errorf("Google knows no client %q", client)
	}
	return g.newRefresh(client, user, []string{scopeGmailRead, scopeGmailSend}), nil
}

// newRefresh issues a refresh token; the caller holds g.mu.
func (g *googleFake) newRefresh(client, user string, scopes []string) string {
	for tok, r := range g.refresh {
		if r.user == user {
			r.latest = false
			g.refresh[tok] = r
		}
	}
	tok := "1//refresh-" + randomToken()
	g.refresh[tok] = refreshGrant{client: client, user: user, scopes: scopes, valid: true, latest: true}
	return tok
}

// latestRefresh is the refresh token Google handed out last for the user.
func (g *googleFake) latestRefresh(user string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for tok, r := range g.refresh {
		if r.user == user && r.latest {
			return tok, nil
		}
	}
	return "", fmt.Errorf("Google handed out no refresh token for %q", user)
}

// tokens are every token Google handed out, refresh and access.
func (g *googleFake) tokens() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for tok := range g.refresh {
		out = append(out, tok)
	}
	for tok := range g.access {
		out = append(out, tok)
	}
	return out
}

// set changes how Google behaves, under its lock.
// kleiaClient is Kleia's own client and its secret, as the build carries
// them.
func (g *googleFake) kleiaClient() (string, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.kleia[0], g.kleia[1]
}

func (g *googleFake) set(change func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	change()
}

func randomToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand never fails on supported platforms
	return hex.EncodeToString(b)
}

// The browser.

// open is the system browser Kleia is given: it opens the URL, the user
// answers the consent page as the scenario says, and it follows the
// redirection to Kleia's loopback listener. It returns at once, as a real
// browser does; what goes wrong is kept for the checks.
func (g *googleFake) open(raw string) error {
	g.mu.Lock()
	g.opened = append(g.opened, raw)
	onOpen := g.onOpen
	choice := g.consent
	g.mu.Unlock()
	if onOpen != nil {
		onOpen()
	}
	if choice == consentIgnore {
		return nil
	}
	g.browsing.Add(1)
	go func() {
		defer g.browsing.Done()
		if err := g.browse(raw, choice); err != nil {
			g.mu.Lock()
			g.browser = append(g.browser, err)
			g.mu.Unlock()
		}
	}()
	return nil
}

var noRedirect = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Timeout:       10 * time.Second,
}

func (g *googleFake) browse(raw string, choice consentChoice) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("the browser was asked to open %q: %w", raw, err)
	}
	if u.Scheme+"://"+u.Host+u.Path != g.authURL() {
		return fmt.Errorf("the browser was sent to %s, not to Google's consent page %s", raw, g.authURL())
	}
	redirect := u.Query().Get("redirect_uri")
	if choice == consentStray {
		stray := redirect + "?code=stray-code&state=not-the-state"
		status, err := statusOf(stray)
		if err != nil {
			return fmt.Errorf("the stray request to the loopback listener: %w", err)
		}
		g.mu.Lock()
		g.stray = &status
		g.mu.Unlock()
	}
	page, err := fetchPage(raw)
	if err != nil {
		return fmt.Errorf("Google's consent page: %w", err)
	}
	if page.status != http.StatusFound {
		return fmt.Errorf("Google's consent page answered %d: %s", page.status, page.body)
	}
	status, err := statusOf(page.location)
	if err != nil {
		return fmt.Errorf("the redirection to Kleia's loopback listener %s: %w", page.location, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("Kleia's loopback listener answered %d to Google's redirection", status)
	}
	return nil
}

// browserPage is what the browser got from one URL.
type browserPage struct {
	status   int
	location string
	body     string
}

func fetchPage(raw string) (browserPage, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, raw, nil)
	if err != nil {
		return browserPage{}, fmt.Errorf("request %s: %w", raw, err)
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		return browserPage{}, fmt.Errorf("GET %s: %w", raw, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return browserPage{status: resp.StatusCode, location: resp.Header.Get("Location"), body: string(body)}, nil
}

func statusOf(raw string) (int, error) {
	p, err := fetchPage(raw)
	return p.status, err
}

// redirectAnswers tells whether the redirect URI of the latest consent still
// answers.
func (g *googleFake) redirectAnswers() (bool, error) {
	g.browsing.Wait()
	g.mu.Lock()
	redirect, opened := g.redirect, slices.Clone(g.opened)
	g.mu.Unlock()
	if redirect == "" {
		if len(opened) == 0 {
			return false, errors.New("the browser was never opened")
		}
		u, err := url.Parse(opened[len(opened)-1])
		if err != nil {
			return false, fmt.Errorf("opened URL: %w", err)
		}
		redirect = u.Query().Get("redirect_uri")
	}
	if redirect == "" {
		return false, errors.New("the consent page was given no redirect URI")
	}
	d := net.Dialer{Timeout: time.Second}
	u, err := url.Parse(redirect)
	if err != nil {
		return false, fmt.Errorf("redirect URI %q: %w", redirect, err)
	}
	conn, err := d.DialContext(context.Background(), "tcp", u.Host)
	if err != nil {
		return false, nil //nolint:nilerr // refused: the listener is closed, which is the answer
	}
	_ = conn.Close()
	return true, nil
}

// browserErrors is what went wrong in the browser, once it is done.
func (g *googleFake) browserErrors() error {
	g.browsing.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	return errors.Join(g.browser...)
}

// The authorization server.

func (g *googleFake) serveAuth(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/o/oauth2/v2/auth":
		g.consentPage(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/token":
		g.token(w, r)
	default:
		http.Error(w, "fake Google: no such endpoint", http.StatusNotFound)
	}
}

func (g *googleFake) consentPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.consents = append(g.consents, q)
	redirect, state := q.Get("redirect_uri"), q.Get("state")
	g.redirect = redirect
	switch {
	case g.clients[q.Get("client_id")] == "":
		http.Error(w, "fake Google: unknown client "+q.Get("client_id"), http.StatusBadRequest)
		return
	case !loopbackRedirect(redirect):
		http.Error(w, "fake Google: redirect_uri must be http on loopback: "+redirect, http.StatusBadRequest)
		return
	case q.Get("response_type") != "code" || state == "":
		http.Error(w, "fake Google: response_type=code and a state are required", http.StatusBadRequest)
		return
	case q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "":
		http.Error(w, "fake Google: a PKCE S256 challenge is required", http.StatusBadRequest)
		return
	}
	back := url.Values{"state": {state}}
	if g.consent == consentDeny {
		back.Set("error", "access_denied")
	} else {
		asked := strings.Fields(q.Get("scope"))
		scopes := asked
		if g.granted != nil {
			scopes = g.granted
		}
		code := "4/code-" + randomToken()
		g.codes[code] = authCode{
			client: q.Get("client_id"), redirect: redirect, challenge: q.Get("code_challenge"),
			user: g.user, scopes: scopes,
		}
		back.Set("code", code)
		back.Set("scope", strings.Join(scopes, " "))
	}
	http.Redirect(w, r, redirect+"?"+back.Encode(), http.StatusFound)
}

func loopbackRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || (u.Path != "" && u.Path != "/") {
		return false
	}
	host := u.Hostname()
	return (host == "127.0.0.1" || host == "::1" || host == "localhost") && u.Port() != ""
}

// clientOf reads the client's credentials, from the form or from Basic
// authentication: both are allowed by RFC 6749.
func clientOf(r *http.Request) (string, string) {
	if id, secret, ok := r.BasicAuth(); ok {
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
		return id, secret
	}
	return r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
}

func (g *googleFake) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		tokenError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	client, secret := clientOf(r)
	if want, ok := g.clients[client]; !ok || want != secret {
		tokenError(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		g.exchangeCode(w, r, client)
	case "refresh_token":
		g.renew(w, r, client)
	default:
		tokenError(w, http.StatusBadRequest, "unsupported_grant_type")
	}
}

func (g *googleFake) exchangeCode(w http.ResponseWriter, r *http.Request, client string) {
	code, ok := g.codes[r.PostForm.Get("code")]
	verifier := r.PostForm.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	match := ok && verifier != "" && base64.RawURLEncoding.EncodeToString(sum[:]) == code.challenge
	g.exchanges = append(g.exchanges, exchange{redirect: r.PostForm.Get("redirect_uri"), verifierMatch: match})
	if !ok || code.used || code.client != client || code.redirect != r.PostForm.Get("redirect_uri") || !match {
		tokenError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	code.used = true
	g.codes[r.PostForm.Get("code")] = code
	refresh := g.newRefresh(client, code.user, code.scopes)
	g.issue(w, code.user, code.scopes, refresh)
}

func (g *googleFake) renew(w http.ResponseWriter, r *http.Request, client string) {
	switch g.refreshFail {
	case "invalid_grant":
		tokenError(w, http.StatusBadRequest, "invalid_grant")
		return
	case "server_error":
		http.Error(w, "fake Google: unavailable", http.StatusServiceUnavailable)
		return
	}
	grant, ok := g.refresh[r.PostForm.Get("refresh_token")]
	if !ok || !grant.valid || grant.client != client {
		tokenError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	g.renewals++
	rotated := ""
	if g.rotate {
		// Like Microsoft's, a replaced refresh token keeps working for a
		// while: only the keychain tells whether the new one was kept.
		rotated = g.newRefresh(client, grant.user, grant.scopes)
	}
	g.issue(w, grant.user, grant.scopes, rotated)
}

// issue answers a token request with a new access token; the caller holds
// g.mu.
func (g *googleFake) issue(w http.ResponseWriter, user string, scopes []string, refresh string) {
	tok := "ya29.access-" + randomToken()
	g.access[tok] = accessGrant{user: user, scopes: scopes}
	expires := 3599
	if g.expired {
		expires = -60
	}
	body := map[string]any{
		"access_token": tok, "token_type": "Bearer", "expires_in": expires, "scope": strings.Join(scopes, " "),
	}
	if refresh != "" {
		body["refresh_token"] = refresh
	}
	writeJSON(w, http.StatusOK, body)
}

func tokenError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the test's own client reads it
}

// The Gmail API.

const gmailPrefix = "/gmail/v1/users/me/"

// gmailUploadPrefix is the Gmail API's media upload path (E46-1): a message
// sent as message/rfc822 in a multipart/related body, with no size cap of
// the JSON body.
const gmailUploadPrefix = "/upload/gmail/v1/users/me/"

func (g *googleFake) serveAPI(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	grant, ok := g.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if !ok {
		apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Request had invalid authentication credentials.")
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == gmailUploadPrefix+"messages/send" {
		g.upload(w, r, grant)
		return
	}
	path, found := strings.CutPrefix(r.URL.Path, gmailPrefix)
	if !found {
		apiError(w, http.StatusNotFound, "NOT_FOUND", "fake Gmail: no such endpoint")
		return
	}
	box := g.mailbox(grant.user)
	parts := strings.Split(path, "/")
	switch {
	case r.Method == http.MethodGet && path == "profile":
		writeJSON(w, http.StatusOK, map[string]any{
			"emailAddress": grant.user, "messagesTotal": len(box.messages), "threadsTotal": len(box.messages), "historyId": "1",
		})
	case r.Method == http.MethodGet && path == "labels":
		writeJSON(w, http.StatusOK, map[string]any{"labels": []map[string]string{
			{"id": "INBOX", "name": "INBOX", "type": "system"},
			{"id": "SENT", "name": "SENT", "type": "system"},
			{"id": "UNREAD", "name": "UNREAD", "type": "system"},
		}})
	case r.Method == http.MethodGet && path == "messages":
		g.list(w, r, box)
	case r.Method == http.MethodGet && len(parts) == 2 && parts[0] == "messages":
		g.get(w, r, box, parts[1])
	case r.Method == http.MethodGet && len(parts) == 4 && parts[0] == "messages" && parts[2] == "attachments":
		g.fetched = append(g.fetched, parts[1])
		writeJSON(w, http.StatusOK, map[string]any{"size": 9, "data": base64.URLEncoding.EncodeToString([]byte("%PDF-1.4\n"))})
	case r.Method == http.MethodPost && path == "messages/send":
		g.send(w, r, grant)
	default:
		g.changes = append(g.changes, r.Method+" "+r.URL.Path)
		apiError(w, http.StatusForbidden, "PERMISSION_DENIED", "fake Gmail: Kleia never changes a mailbox")
	}
}

func apiError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": status, "status": code, "message": message}})
}

// list answers messages.list: the messages of the label that match q, at
// most maxResults, the most recent ones. Gmail does not promise an order:
// the page comes back in id order, which is not the order of the dates.
func (g *googleFake) list(w http.ResponseWriter, r *http.Request, box *googleAccount) {
	q := r.URL.Query()
	for _, label := range q["labelIds"] {
		if label != "INBOX" {
			writeJSON(w, http.StatusOK, map[string]any{"resultSizeEstimate": 0})
			return
		}
	}
	match, err := gmailQuery(q.Get("q"))
	if err != nil {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
		return
	}
	var found []*gmailMessage
	for _, m := range box.messages {
		if match(m) {
			found = append(found, m)
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].date.After(found[j].date) })
	if limit, err := strconv.Atoi(q.Get("maxResults")); err == nil && limit > 0 && len(found) > limit {
		found = found[:limit]
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].id < found[j].id })
	if len(found) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"resultSizeEstimate": 0})
		return
	}
	refs := make([]map[string]string, 0, len(found))
	for _, m := range found {
		refs = append(refs, map[string]string{"id": m.id, "threadId": m.thread})
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": refs, "resultSizeEstimate": len(refs)})
}

// gmailQuery reads the q parameter, for the operators the adapter uses:
// "words" or words, from:"…", after:<unix>, before:<unix>, is:unread,
// rfc822msgid:<id>. Anything else is refused: the fake does not guess.
func gmailQuery(q string) (func(*gmailMessage) bool, error) {
	terms, err := queryTerms(q)
	if err != nil {
		return nil, err
	}
	var preds []func(*gmailMessage) bool
	contains := func(s, sub string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(sub)) }
	for _, t := range terms {
		op, value, hasOp := strings.Cut(t.text, ":")
		if t.quoted || !hasOp {
			text := t.text
			preds = append(preds, func(m *gmailMessage) bool {
				return contains(m.subject, text) || contains(m.text, text) || contains(m.html, text) || contains(m.from, text)
			})
			continue
		}
		value = strings.Trim(value, `"`)
		switch op {
		case "from":
			preds = append(preds, func(m *gmailMessage) bool { return contains(m.from, value) })
		case "after", "before":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("fake Gmail: %s: wants seconds since 1970, got %q", op, value)
			}
			if op == "after" {
				preds = append(preds, func(m *gmailMessage) bool { return m.date.Unix() > n })
			} else {
				preds = append(preds, func(m *gmailMessage) bool { return m.date.Unix() < n })
			}
		case "is":
			if value != "unread" {
				return nil, fmt.Errorf("fake Gmail: unsupported is:%s", value)
			}
			preds = append(preds, func(m *gmailMessage) bool { return m.unread })
		case "rfc822msgid":
			preds = append(preds, func(m *gmailMessage) bool {
				return strings.Trim(m.messageID, "<>") == strings.Trim(value, "<>")
			})
		default:
			return nil, fmt.Errorf("fake Gmail: unsupported operator %q", op)
		}
	}
	return func(m *gmailMessage) bool {
		for _, p := range preds {
			if !p(m) {
				return false
			}
		}
		return true
	}, nil
}

type queryTerm struct {
	text   string
	quoted bool // the whole term was in double quotes
}

func queryTerms(q string) ([]queryTerm, error) {
	var out []queryTerm
	var cur strings.Builder
	inQuote, quotedWhole := false, false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, queryTerm{text: cur.String(), quoted: quotedWhole})
		}
		cur.Reset()
		quotedWhole = false
	}
	for _, c := range q {
		switch {
		case c == '"':
			if !inQuote && cur.Len() == 0 {
				quotedWhole = true
			} else if !quotedWhole {
				cur.WriteRune(c)
			}
			inQuote = !inQuote
		case c == ' ' && !inQuote:
			flush()
		default:
			cur.WriteRune(c)
		}
	}
	if inQuote {
		return nil, fmt.Errorf("fake Gmail: unbalanced quotes in q=%q", q)
	}
	flush()
	return out, nil
}

func (g *googleFake) get(w http.ResponseWriter, r *http.Request, box *googleAccount, id string) {
	var m *gmailMessage
	for _, c := range box.messages {
		if c.id == id {
			m = c
		}
	}
	if m == nil {
		apiError(w, http.StatusNotFound, "NOT_FOUND", "Requested entity was not found.")
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "full"
	}
	labels := []string{"INBOX"}
	if m.unread {
		labels = append(labels, "UNREAD")
	}
	headers := m.headers()
	if format == "metadata" {
		if names := r.URL.Query()["metadataHeaders"]; len(names) > 0 {
			kept := headers[:0:0]
			for _, h := range headers {
				if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, h["name"]) }) {
					kept = append(kept, h)
				}
			}
			headers = kept
		}
	}
	payload := map[string]any{"partId": "", "mimeType": m.mimeType(), "filename": "", "headers": headers}
	if format == "full" {
		m.fillBody(payload)
	}
	body := map[string]any{
		"id": m.id, "threadId": m.thread, "labelIds": labels, "snippet": "",
		"internalDate": strconv.FormatInt(m.date.UnixMilli(), 10), "sizeEstimate": 1024,
	}
	if format != "minimal" {
		body["payload"] = payload
	}
	writeJSON(w, http.StatusOK, body)
}

func (m *gmailMessage) mimeType() string {
	if m.attachment != "" {
		return "multipart/mixed"
	}
	if m.html != "" {
		return "text/html"
	}
	return "text/plain"
}

func (m *gmailMessage) headers() []map[string]string {
	hs := []map[string]string{
		{"name": "From", "value": m.from},
		{"name": "To", "value": m.to},
		{"name": "Subject", "value": m.subject},
		{"name": "Date", "value": m.date.Format(time.RFC1123Z)},
		{"name": "Content-Type", "value": m.mimeType()},
	}
	if m.messageID != "" {
		hs = append(hs, map[string]string{"name": "Message-ID", "value": m.messageID})
	}
	if m.inReplyTo != "" {
		hs = append(hs, map[string]string{"name": "In-Reply-To", "value": m.inReplyTo})
	}
	if m.references != "" {
		hs = append(hs, map[string]string{"name": "References", "value": m.references})
	}
	return hs
}

// fillBody gives a full payload its body, as Gmail does: base64url data,
// text in UTF-8, an attachment described by its id and size only.
func (m *gmailMessage) fillBody(payload map[string]any) {
	encode := func(s string) string { return base64.URLEncoding.EncodeToString([]byte(s)) }
	part := func(id, mime, text string) map[string]any {
		return map[string]any{
			"partId": id, "mimeType": mime, "filename": "",
			"headers": []map[string]string{{"name": "Content-Type", "value": mime + "; charset=\"UTF-8\""}},
			"body":    map[string]any{"size": len(text), "data": encode(text)},
		}
	}
	text, mime := m.text, "text/plain"
	if m.html != "" {
		text, mime = m.html, "text/html"
	}
	if m.attachment == "" {
		payload["body"] = map[string]any{"size": len(text), "data": encode(text)}
		return
	}
	payload["body"] = map[string]any{"size": 0}
	payload["parts"] = []map[string]any{
		part("0", mime, text),
		{
			"partId": "1", "mimeType": "application/pdf", "filename": m.attachment,
			"headers": []map[string]string{
				{"name": "Content-Type", "value": "application/pdf; name=\"" + m.attachment + "\""},
				{"name": "Content-Disposition", "value": "attachment; filename=\"" + m.attachment + "\""},
			},
			"body": map[string]any{"attachmentId": "att-" + m.id, "size": 52113},
		},
	}
}

func (g *googleFake) send(w http.ResponseWriter, r *http.Request, grant accessGrant) {
	if !slices.Contains(grant.scopes, scopeGmailSend) {
		apiError(w, http.StatusForbidden, "PERMISSION_DENIED", "Request had insufficient authentication scopes.")
		return
	}
	var body struct {
		Raw      string `json:"raw"`
		ThreadID string `json:"threadId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: the body is not JSON")
		return
	}
	raw, err := base64.URLEncoding.DecodeString(body.Raw)
	if err != nil {
		raw, err = base64.RawURLEncoding.DecodeString(body.Raw)
	}
	if err != nil {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: raw is not base64url")
		return
	}
	g.sent = append(g.sent, gmailSend{raw: raw, thread: body.ThreadID, user: grant.user})
	thread := body.ThreadID
	if thread == "" {
		thread = "t-sent-" + strconv.Itoa(len(g.sent))
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": "sent-" + strconv.Itoa(len(g.sent)), "threadId": thread, "labelIds": []string{"SENT"}})
}

// upload answers the multipart upload of messages/send: uploadType=multipart,
// a multipart/related body whose first part is the JSON metadata (threadId)
// and whose second is the message, message/rfc822, as it is.
func (g *googleFake) upload(w http.ResponseWriter, r *http.Request, grant accessGrant) {
	if !slices.Contains(grant.scopes, scopeGmailSend) {
		apiError(w, http.StatusForbidden, "PERMISSION_DENIED", "Request had insufficient authentication scopes.")
		return
	}
	if r.URL.Query().Get("uploadType") != "multipart" {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: uploadType must be multipart")
		return
	}
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/related" {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: the body is not multipart/related")
		return
	}
	parts := multipart.NewReader(r.Body, params["boundary"])
	var meta struct {
		ThreadID string `json:"threadId"`
	}
	first, err := parts.NextPart()
	if err != nil || !strings.HasPrefix(first.Header.Get("Content-Type"), "application/json") || json.NewDecoder(first).Decode(&meta) != nil {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: the first part is not the JSON metadata")
		return
	}
	second, err := parts.NextPart()
	if err != nil || !strings.HasPrefix(second.Header.Get("Content-Type"), "message/rfc822") {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: the second part is not message/rfc822")
		return
	}
	raw, err := io.ReadAll(second)
	if err != nil {
		apiError(w, http.StatusBadRequest, "INVALID_ARGUMENT", "fake Gmail: the message cannot be read")
		return
	}
	g.sent = append(g.sent, gmailSend{raw: raw, thread: meta.ThreadID, user: grant.user, upload: true})
	thread := meta.ThreadID
	if thread == "" {
		thread = "t-sent-" + strconv.Itoa(len(g.sent))
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": "sent-" + strconv.Itoa(len(g.sent)), "threadId": thread, "labelIds": []string{"SENT"}})
}

// Reading what Google received.

func (g *googleFake) snapshot() googleSeen {
	g.browsing.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	return googleSeen{
		consents:  slices.Clone(g.consents),
		exchanges: slices.Clone(g.exchanges),
		renewals:  g.renewals,
		changes:   slices.Clone(g.changes),
		fetched:   slices.Clone(g.fetched),
		sent:      slices.Clone(g.sent),
		opened:    slices.Clone(g.opened),
		stray:     g.stray,
	}
}

type googleSeen struct {
	consents  []url.Values
	exchanges []exchange
	renewals  int
	changes   []string
	fetched   []string
	sent      []gmailSend
	opened    []string
	stray     *int
}
