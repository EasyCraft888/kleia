package acceptance_test

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// microsoftFake is Microsoft on loopback, for the Outlook scenarios (E10-8):
// the Microsoft identity platform, Microsoft Graph v1.0 and the system
// browser the user signs in with. Nothing here reaches the network.
//
//   - The identity platform is plain HTTP on 127.0.0.1, its v2.0 endpoints
//     under the tenant of the path: /<tenant>/oauth2/v2.0/{authorize,token}.
//     Kleia is a public client (a desktop app registered in the user's own
//     Entra admin center): like Entra, the token endpoint refuses a client
//     secret or Basic authentication from it (AADSTS700025), checks the code
//     given once to that redirect URI and tenant, the PKCE verifier (S256),
//     the refresh token. The registered redirect is http://localhost, any
//     port. A refresh token is handed out only for offline_access, and every
//     renewal hands out a new one, as Microsoft does; the replaced ones keep
//     working, so that only the keychain tells whether the latest was kept.
//   - Graph answers over TLS, with the test certificate, the requests under
//     /v1.0/me that the adapter needs, honouring $select, $top, $orderby and
//     $search (KQL) as Graph does: $search cannot be combined with $orderby
//     or $filter, and its matches come back in relevance order, not by
//     date; a page is 10 messages unless $top says otherwise. Every request
//     is recorded, and those without Prefer: IdType="ImmutableId" apart.
//     Every request that would change a mailbox (PATCH, DELETE, a POST
//     other than sendMail) is recorded and refused, and so is the download
//     of an attachment's content or of a whole MIME message. A request
//     without a valid access token is refused with 401.
//   - The browser follows the consent page's redirection to Kleia's
//     loopback listener, as a real one would after the user's click.
//
// Tokens expired on demand are handed out already expired (expires_in < 0):
// the only way to observe their renewal is Microsoft's count of renewals.
type microsoftFake struct {
	mu sync.Mutex

	login *httptest.Server // the identity platform (plain HTTP)
	graph *httptest.Server // Microsoft Graph (TLS)

	clients  map[string]bool              // the public clients registered
	accounts map[string]*microsoftAccount // by user principal name
	user     string                       // the account the browser is signed in to

	// Tokens.
	codes       map[string]msCode
	refresh     map[string]refreshGrant // refresh token → grant
	access      map[string]accessGrant  // access token → grant
	expired     bool                    // access tokens are issued already expired
	refreshFail string                  // "invalid_grant", "server_error" or "" (renewals succeed)

	// What Microsoft received.
	consents   []msConsent
	exchanges  []msExchange
	renewals   int         // the refresh-token grants that succeeded
	requests   []string    // every Graph request: method and URI
	mutableIDs []string    // Graph requests without Prefer: IdType="ImmutableId"
	changes    []string    // requests that would have changed a mailbox
	fetched    []string    // content downloads: attachments, whole messages
	sent       []graphSend // sendMail

	// The browser.
	opened   []string // the URLs Kleia asked the browser to open
	redirect string   // the redirect URI of the latest consent
	browser  []error  // what went wrong in the browser
	browsing sync.WaitGroup
}

// microsoftAccount is a Microsoft account, its Graph profile and its inbox.
type microsoftAccount struct {
	upn, mail string // userPrincipalName, and the profile's mail ("" for none)
	messages  []*graphMessage
}

// graphMessage is a message of an Outlook inbox.
type graphMessage struct {
	id         string
	from, to   string
	subject    string
	date       time.Time
	unread     bool
	text, html string
	attachment string // the file name of its one attachment, if any
	messageID  string // internetMessageId, angle brackets included
	references string
	inReplyTo  string
}

type msCode struct {
	authCode
	tenant string
}

// msConsent is a consent page request: the tenant of its path, its query.
type msConsent struct {
	tenant string
	query  url.Values
}

// msExchange is a code exchange the token endpoint received.
type msExchange struct {
	tenant, redirect string
	verifierMatch    bool
	secretSent       bool // a client_secret or Basic authentication came with it
}

// graphSend is what sendMail was given.
type graphSend struct {
	raw  []byte // the MIME message, decoded from base64
	mime bool   // false: a JSON message, which loses In-Reply-To and References
	user string
}

// Microsoft scopes, as the scenarios name them and Graph grants them.
const (
	scopeOffline  = "offline_access"
	scopeUserRead = "User.Read"
	scopeMailRead = "Mail.Read"
	scopeMailSend = "Mail.Send"
)

// graphScope is a scope's short name: Graph's resource prefix removed, as a
// token's scope lists it.
func graphScope(s string) string {
	return strings.TrimPrefix(s, "https://graph.microsoft.com/")
}

func newMicrosoftFake() *microsoftFake {
	return &microsoftFake{
		clients:  map[string]bool{},
		accounts: map[string]*microsoftAccount{},
		codes:    map[string]msCode{},
		refresh:  map[string]refreshGrant{},
		access:   map[string]accessGrant{},
	}
}

// start starts the identity platform and Graph, once.
func (m *microsoftFake) start() error {
	if m.login != nil {
		return nil
	}
	tc, err := testCertificate()
	if err != nil {
		return err
	}
	m.login = httptest.NewServer(http.HandlerFunc(m.serveLogin))
	m.graph = httptest.NewUnstartedServer(http.HandlerFunc(m.serveGraph))
	m.graph.TLS = &tls.Config{Certificates: []tls.Certificate{tc.cert}, MinVersion: tls.VersionTLS12}
	m.graph.StartTLS()
	return nil
}

func (m *microsoftFake) close() {
	if m == nil {
		return
	}
	m.browsing.Wait()
	if m.login != nil {
		m.login.Close()
	}
	if m.graph != nil {
		m.graph.Close()
	}
}

// started tells whether the scenario set Microsoft up.
func (m *microsoftFake) started() bool { return m != nil && m.login != nil }

// Endpoints, as the Outlook kind is given them.

// loginBase replaces https://login.microsoftonline.com: the tenant and the
// v2.0 paths follow it.
func (m *microsoftFake) loginBase() string { return m.login.URL }

// graphBase replaces https://graph.microsoft.com/v1.0/me.
func (m *microsoftFake) graphBase() string { return m.graph.URL + "/v1.0/me" }

// graphClient is an HTTP client that trusts Graph's certificate, and
// nothing else.
func (m *microsoftFake) graphClient() (*http.Client, error) {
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

func (m *microsoftFake) knows(client, user string) error {
	if err := m.start(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clients[client] = true
	m.user = user
	m.mailbox(user)
	return nil
}

// mailbox is the account of a user principal name; the caller holds m.mu.
func (m *microsoftFake) mailbox(upn string) *microsoftAccount {
	a, ok := m.accounts[upn]
	if !ok {
		a = &microsoftAccount{upn: upn, mail: upn}
		m.accounts[upn] = a
	}
	return a
}

func (m *microsoftFake) hold(upn string, msg *graphMessage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if msg.text == "" && msg.html == "" {
		msg.text = "Hello Alice."
	}
	if msg.to == "" {
		msg.to = upn
	}
	if msg.messageID == "" {
		msg.messageID = "<" + strings.TrimRight(msg.id, "=") + "@mail.outlook.test>"
	}
	a := m.mailbox(upn)
	a.messages = append(a.messages, msg)
}

// message finds a message of any inbox by its subject.
func (m *microsoftFake) message(subject string) (*graphMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.accounts {
		for _, msg := range a.messages {
			if msg.subject == subject {
				return msg, nil
			}
		}
	}
	return nil, fmt.Errorf("no Outlook inbox holds %q", subject)
}

// signedIn hands out a refresh token for the account, as a consent given
// earlier did: what the keychain holds for an account saved before.
func (m *microsoftFake) signedIn(client, user string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.clients[client] {
		return "", fmt.Errorf("Microsoft knows no client %q", client)
	}
	return m.newRefresh(client, user, []string{scopeUserRead, scopeMailRead, scopeMailSend}), nil
}

// newRefresh issues a refresh token; the caller holds m.mu.
func (m *microsoftFake) newRefresh(client, user string, scopes []string) string {
	for tok, r := range m.refresh {
		if r.user == user {
			r.latest = false
			m.refresh[tok] = r
		}
	}
	tok := "M.C5_BAY.refresh-" + randomToken()
	m.refresh[tok] = refreshGrant{client: client, user: user, scopes: scopes, valid: true, latest: true}
	return tok
}

// latestRefresh is the refresh token Microsoft handed out last for the user.
func (m *microsoftFake) latestRefresh(user string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for tok, r := range m.refresh {
		if r.user == user && r.latest {
			return tok, nil
		}
	}
	return "", fmt.Errorf("Microsoft handed out no refresh token for %q", user)
}

// tokens are every token Microsoft handed out, refresh and access.
func (m *microsoftFake) tokens() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.refresh)+len(m.access))
	for tok := range m.refresh {
		out = append(out, tok)
	}
	for tok := range m.access {
		out = append(out, tok)
	}
	return out
}

// set changes how Microsoft behaves, under its lock.
func (m *microsoftFake) set(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
}

// The browser.

// open is the system browser Kleia is given: it opens the URL, the user
// allows the access on the consent page, and it follows the redirection to
// Kleia's loopback listener. It returns at once, as a real browser does.
func (m *microsoftFake) open(raw string) error {
	m.mu.Lock()
	m.opened = append(m.opened, raw)
	m.mu.Unlock()
	m.browsing.Add(1)
	go func() {
		defer m.browsing.Done()
		if err := m.browse(raw); err != nil {
			m.mu.Lock()
			m.browser = append(m.browser, err)
			m.mu.Unlock()
		}
	}()
	return nil
}

func (m *microsoftFake) browse(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("the browser was asked to open %q: %w", raw, err)
	}
	if u.Scheme+"://"+u.Host != m.loginBase() || !strings.HasSuffix(u.Path, "/oauth2/v2.0/authorize") {
		return fmt.Errorf("the browser was sent to %s, not to Microsoft's consent page under %s", raw, m.loginBase())
	}
	page, err := fetchPage(raw)
	if err != nil {
		return fmt.Errorf("Microsoft's consent page: %w", err)
	}
	if page.status != http.StatusFound {
		return fmt.Errorf("Microsoft's consent page answered %d: %s", page.status, page.body)
	}
	status, err := statusOf(page.location)
	if err != nil {
		return fmt.Errorf("the redirection to Kleia's loopback listener %s: %w", page.location, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("Kleia's loopback listener answered %d to Microsoft's redirection", status)
	}
	return nil
}

// redirectAnswers tells whether the redirect URI of the latest consent still
// answers.
func (m *microsoftFake) redirectAnswers() (bool, error) {
	m.browsing.Wait()
	m.mu.Lock()
	redirect := m.redirect
	m.mu.Unlock()
	if redirect == "" {
		return false, errors.New("Microsoft's consent page was given no redirect URI")
	}
	u, err := url.Parse(redirect)
	if err != nil {
		return false, fmt.Errorf("redirect URI %q: %w", redirect, err)
	}
	d := net.Dialer{Timeout: time.Second}
	conn, err := d.DialContext(context.Background(), "tcp", u.Host)
	if err != nil {
		return false, nil //nolint:nilerr // refused: the listener is closed, which is the answer
	}
	_ = conn.Close()
	return true, nil
}

// browserErrors is what went wrong in the browser, once it is done.
func (m *microsoftFake) browserErrors() error {
	m.browsing.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	return errors.Join(m.browser...)
}

// The identity platform.

func (m *microsoftFake) serveLogin(w http.ResponseWriter, r *http.Request) {
	tenant, endpoint, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch {
	case !ok || tenant == "":
		msError(w, http.StatusNotFound, "invalid_request", "fake Microsoft: no tenant in the path")
	case r.Method == http.MethodGet && endpoint == "oauth2/v2.0/authorize":
		m.consentPage(w, r, tenant)
	case r.Method == http.MethodPost && endpoint == "oauth2/v2.0/token":
		m.token(w, r, tenant)
	default:
		msError(w, http.StatusNotFound, "invalid_request", "fake Microsoft: no such endpoint")
	}
}

// localhostRedirect is the redirect registered for the public client:
// http://localhost, any port, at the root.
func localhostRedirect(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "http" && u.Hostname() == "localhost" && u.Port() != "" && (u.Path == "" || u.Path == "/")
}

func (m *microsoftFake) consentPage(w http.ResponseWriter, r *http.Request, tenant string) {
	q := r.URL.Query()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.consents = append(m.consents, msConsent{tenant: tenant, query: q})
	redirect, state := q.Get("redirect_uri"), q.Get("state")
	m.redirect = redirect
	switch {
	case !m.clients[q.Get("client_id")]:
		msError(w, http.StatusBadRequest, "unauthorized_client", "fake Microsoft: AADSTS700016 unknown application "+q.Get("client_id"))
		return
	case !localhostRedirect(redirect):
		msError(w, http.StatusBadRequest, "invalid_request", "fake Microsoft: AADSTS50011 the redirect URI is not http://localhost: "+redirect)
		return
	case q.Get("response_type") != "code" || state == "":
		msError(w, http.StatusBadRequest, "invalid_request", "fake Microsoft: response_type=code and a state are required")
		return
	case q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "":
		msError(w, http.StatusBadRequest, "invalid_request", "fake Microsoft: a PKCE S256 challenge is required")
		return
	}
	var scopes []string
	for _, s := range strings.Fields(q.Get("scope")) {
		scopes = append(scopes, graphScope(s))
	}
	code := "M.C5_BAY.code-" + randomToken()
	m.codes[code] = msCode{
		authCode: authCode{
			client: q.Get("client_id"), redirect: redirect, challenge: q.Get("code_challenge"), user: m.user, scopes: scopes,
		},
		tenant: tenant,
	}
	back := url.Values{"state": {state}, "code": {code}}
	http.Redirect(w, r, redirect+"?"+back.Encode(), http.StatusFound)
}

func (m *microsoftFake) token(w http.ResponseWriter, r *http.Request, tenant string) {
	if err := r.ParseForm(); err != nil {
		msError(w, http.StatusBadRequest, "invalid_request", "fake Microsoft: unreadable form")
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _, basic := r.BasicAuth()
	secretSent := basic || r.PostForm.Has("client_secret") || r.PostForm.Has("client_assertion")
	client := r.PostForm.Get("client_id")
	if r.PostForm.Get("grant_type") == "authorization_code" {
		m.exchangeCode(w, r, tenant, client, secretSent)
		return
	}
	switch {
	case secretSent:
		msError(w, http.StatusUnauthorized, "invalid_client",
			"fake Microsoft: AADSTS700025 the client is public, so neither client_assertion nor client_secret should be presented")
	case !m.clients[client]:
		msError(w, http.StatusBadRequest, "unauthorized_client", "fake Microsoft: AADSTS700016 unknown application "+client)
	case r.PostForm.Get("grant_type") == "refresh_token":
		m.renew(w, r, client)
	default:
		msError(w, http.StatusBadRequest, "unsupported_grant_type", "fake Microsoft: unsupported grant type")
	}
}

func (m *microsoftFake) exchangeCode(w http.ResponseWriter, r *http.Request, tenant, client string, secretSent bool) {
	code, ok := m.codes[r.PostForm.Get("code")]
	verifier := r.PostForm.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	match := ok && verifier != "" && base64.RawURLEncoding.EncodeToString(sum[:]) == code.challenge
	m.exchanges = append(m.exchanges, msExchange{
		tenant: tenant, redirect: r.PostForm.Get("redirect_uri"), verifierMatch: match, secretSent: secretSent,
	})
	switch {
	case secretSent:
		msError(w, http.StatusUnauthorized, "invalid_client",
			"fake Microsoft: AADSTS700025 the client is public, so neither client_assertion nor client_secret should be presented")
		return
	case !ok || code.used || code.client != client || code.tenant != tenant || code.redirect != r.PostForm.Get("redirect_uri") || !match:
		msError(w, http.StatusBadRequest, "invalid_grant", "fake Microsoft: AADSTS70008 the code is invalid, used, or not for this client, tenant, redirect or verifier")
		return
	}
	code.used = true
	m.codes[r.PostForm.Get("code")] = code
	granted := slices.DeleteFunc(slices.Clone(code.scopes), func(s string) bool { return s == scopeOffline })
	refresh := ""
	if slices.Contains(code.scopes, scopeOffline) {
		refresh = m.newRefresh(client, code.user, granted)
	}
	m.issue(w, code.user, granted, refresh)
}

func (m *microsoftFake) renew(w http.ResponseWriter, r *http.Request, client string) {
	switch m.refreshFail {
	case "invalid_grant":
		msError(w, http.StatusBadRequest, "invalid_grant", "fake Microsoft: AADSTS70000 the refresh token was revoked")
		return
	case "server_error":
		msError(w, http.StatusServiceUnavailable, "temporarily_unavailable", "fake Microsoft: AADSTS90033 unavailable")
		return
	}
	grant, ok := m.refresh[r.PostForm.Get("refresh_token")]
	if !ok || !grant.valid || grant.client != client {
		msError(w, http.StatusBadRequest, "invalid_grant", "fake Microsoft: AADSTS9002313 unknown refresh token")
		return
	}
	m.renewals++
	m.issue(w, grant.user, grant.scopes, m.newRefresh(client, grant.user, grant.scopes))
}

// issue answers a token request with a new access token; the caller holds
// m.mu.
func (m *microsoftFake) issue(w http.ResponseWriter, user string, scopes []string, refresh string) {
	tok := "EwBwA8l6.access-" + randomToken()
	m.access[tok] = accessGrant{user: user, scopes: scopes}
	expires := 3599
	if m.expired {
		expires = -60
	}
	body := map[string]any{
		"access_token": tok, "token_type": "Bearer", "expires_in": expires, "ext_expires_in": expires,
		"scope": strings.Join(scopes, " "),
	}
	if refresh != "" {
		body["refresh_token"] = refresh
	}
	writeJSON(w, http.StatusOK, body)
}

func msError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]any{"error": code, "error_description": description})
}

// Microsoft Graph.

const graphPrefix = "/v1.0/me"

// wellKnownFolders are the well-known names of mail folders Graph accepts in
// a path; only the inbox holds messages here.
var wellKnownFolders = []string{"inbox", "sentitems", "drafts", "archive", "deleteditems", "junkemail"}

func (m *microsoftFake) serveGraph(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	call := r.Method + " " + r.URL.RequestURI()
	m.requests = append(m.requests, call)
	if !prefers(r, `IdType="ImmutableId"`) {
		m.mutableIDs = append(m.mutableIDs, call)
	}
	grant, ok := m.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if !ok {
		graphError(w, http.StatusUnauthorized, "InvalidAuthenticationToken", "Access token is empty or invalid.")
		return
	}
	path, found := strings.CutPrefix(r.URL.Path, graphPrefix)
	if !found {
		graphError(w, http.StatusNotFound, "BadRequest", "fake Graph: only /v1.0/me is served")
		return
	}
	box := m.mailbox(grant.user)
	parts := strings.Split(strings.Trim(path, "/"), "/")
	get := r.Method == http.MethodGet
	switch {
	case get && path == "":
		m.me(w, r, box)
	case r.Method == http.MethodPost && path == "/sendMail":
		m.sendMail(w, r, grant)
	case !get:
		m.changes = append(m.changes, call)
		graphError(w, http.StatusForbidden, "ErrorAccessDenied", "fake Graph: Kleia never changes a mailbox")
	case !slices.Contains(grant.scopes, scopeMailRead):
		graphError(w, http.StatusForbidden, "ErrorAccessDenied", "Access is denied. Check credentials and try again.")
	case path == "/mailFolders":
		// A folder looked up by its display name: none but the well-known.
		writeJSON(w, http.StatusOK, map[string]any{"value": []any{}})
	case len(parts) == 2 && parts[0] == "mailFolders":
		m.folder(w, parts[1])
	case len(parts) == 3 && parts[0] == "mailFolders" && parts[2] == "messages":
		m.list(w, r, box, parts[1])
	case len(parts) == 2 && parts[0] == "messages":
		m.get(w, r, box, parts[1])
	case len(parts) == 3 && parts[0] == "messages" && parts[2] == "attachments":
		m.attachments(w, r, box, parts[1])
	case len(parts) >= 3 && parts[0] == "messages" && (parts[2] == "$value" || parts[2] == "attachments"):
		m.fetched = append(m.fetched, call)
		graphError(w, http.StatusForbidden, "ErrorAccessDenied", "fake Graph: Kleia never downloads a message's content to describe it")
	default:
		graphError(w, http.StatusBadRequest, "BadRequest", "fake Graph: unsupported request "+call)
	}
}

// prefers tells whether the request's Prefer headers carry the preference,
// in one header or several, comma separated.
func prefers(r *http.Request, preference string) bool {
	for _, h := range r.Header.Values("Prefer") {
		for p := range strings.SplitSeq(h, ",") {
			if strings.EqualFold(strings.TrimSpace(p), preference) {
				return true
			}
		}
	}
	return false
}

func graphError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message}})
}

func (m *microsoftFake) me(w http.ResponseWriter, r *http.Request, box *microsoftAccount) {
	var mailValue any
	if box.mail != "" {
		mailValue = box.mail
	}
	writeJSON(w, http.StatusOK, selected(map[string]any{
		"id": "00000000-0000-0000-0000-0000a11ce000", "displayName": "Alice Martin",
		"mail": mailValue, "userPrincipalName": box.upn,
	}, r.URL.Query().Get("$select")))
}

func (m *microsoftFake) folder(w http.ResponseWriter, name string) {
	if !slices.Contains(wellKnownFolders, strings.ToLower(name)) {
		graphError(w, http.StatusNotFound, "ErrorInvalidIdMalformed", "fake Graph: no such folder "+name)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": "AQMkAD-folder-" + strings.ToLower(name) + "="})
}

// list answers mailFolders/<folder>/messages: $search (KQL) or the whole
// folder, cut at $top (10 by default) to the most recent ones; ordered by
// date only when $orderby asks for it, in relevance (here: id) order
// otherwise, as Graph does with $search.
func (m *microsoftFake) list(w http.ResponseWriter, r *http.Request, box *microsoftAccount, folder string) {
	q := r.URL.Query()
	search := q.Get("$search")
	if search != "" && (q.Has("$orderby") || q.Has("$filter")) {
		graphError(w, http.StatusBadRequest, "ErrorInvalidUrlQuery", "fake Graph: $search cannot be combined with $orderby or $filter")
		return
	}
	top := 10
	if q.Has("$top") {
		n, err := strconv.Atoi(q.Get("$top"))
		if err != nil || n < 1 || n > 1000 {
			graphError(w, http.StatusBadRequest, "ErrorInvalidUrlQuery", "fake Graph: invalid $top "+q.Get("$top"))
			return
		}
		top = n
	}
	orderBy := q.Get("$orderby")
	if orderBy != "" && orderBy != "receivedDateTime desc" {
		graphError(w, http.StatusBadRequest, "ErrorInvalidUrlQuery", "fake Graph: unsupported $orderby "+orderBy)
		return
	}
	match := func(*graphMessage) bool { return true }
	if search != "" {
		var err error
		if match, err = kqlQuery(search); err != nil {
			graphError(w, http.StatusBadRequest, "ErrorInvalidUrlQuery", err.Error())
			return
		}
	}
	var found []*graphMessage
	if strings.EqualFold(folder, "inbox") {
		for _, msg := range box.messages {
			if match(msg) {
				found = append(found, msg)
			}
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].date.After(found[j].date) })
	if len(found) > top {
		found = found[:top]
	}
	if orderBy == "" {
		sort.SliceStable(found, func(i, j int) bool { return found[i].id < found[j].id })
	}
	values := make([]map[string]any, 0, len(found))
	for _, msg := range found {
		values = append(values, selected(msg.resource(r), q.Get("$select")))
	}
	writeJSON(w, http.StatusOK, map[string]any{"value": values})
}

// kqlQuery reads a $search value, for the KQL the adapter uses: the whole
// in double quotes, terms separated by spaces (AND implied, or written),
// from:<value>, received>=, >, <=, < or =<YYYY-MM-DD>, and free text, a
// word or a quoted phrase, matched in the sender, the subject and the body.
// Anything else is refused: the fake does not guess.
func kqlQuery(raw string) (func(*graphMessage) bool, error) {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return nil, fmt.Errorf("fake Graph: $search must be in double quotes, got %s", raw)
	}
	inner := strings.ReplaceAll(raw[1:len(raw)-1], `\"`, `"`)
	terms, err := queryTerms(inner)
	if err != nil {
		return nil, fmt.Errorf("fake Graph: $search=%s: %w", raw, err)
	}
	contains := func(s, sub string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(sub)) }
	var preds []func(*graphMessage) bool
	for _, t := range terms {
		text := t.text
		switch {
		case !t.quoted && text == "AND":
			continue
		case !t.quoted && (text == "OR" || text == "NOT"):
			return nil, fmt.Errorf("fake Graph: unsupported KQL operator %s in %s", text, raw)
		case !t.quoted && strings.HasPrefix(strings.ToLower(text), "received"):
			p, err := receivedTerm(text)
			if err != nil {
				return nil, err
			}
			preds = append(preds, p)
		case !t.quoted && strings.Contains(text, ":"):
			prop, value, _ := strings.Cut(text, ":")
			if !strings.EqualFold(prop, "from") {
				return nil, fmt.Errorf("fake Graph: unsupported KQL property %q", prop)
			}
			value = strings.Trim(value, `"`)
			preds = append(preds, func(msg *graphMessage) bool { return contains(msg.from, value) })
		default:
			preds = append(preds, func(msg *graphMessage) bool {
				return contains(msg.subject, text) || contains(msg.text, text) || contains(msg.html, text) || contains(msg.from, text)
			})
		}
	}
	return func(msg *graphMessage) bool {
		for _, p := range preds {
			if !p(msg) {
				return false
			}
		}
		return true
	}, nil
}

// receivedTerm reads received<op><YYYY-MM-DD>, compared with the day the
// message was received, in UTC.
func receivedTerm(term string) (func(*graphMessage) bool, error) {
	rest := term[len("received"):]
	for _, op := range []string{">=", "<=", ">", "<", "=", ":"} {
		value, ok := strings.CutPrefix(rest, op)
		if !ok {
			continue
		}
		day, err := time.Parse(time.DateOnly, strings.Trim(value, `"`))
		if err != nil {
			return nil, fmt.Errorf("fake Graph: received wants YYYY-MM-DD, got %q", value)
		}
		return func(msg *graphMessage) bool {
			d := msg.date.UTC().Truncate(24 * time.Hour)
			switch op {
			case ">=":
				return !d.Before(day)
			case "<=":
				return !d.After(day)
			case ">":
				return d.After(day)
			case "<":
				return d.Before(day)
			}
			return d.Equal(day)
		}, nil
	}
	return nil, fmt.Errorf("fake Graph: unsupported KQL term %q", term)
}

func (m *microsoftFake) find(box *microsoftAccount, id string) *graphMessage {
	for _, msg := range box.messages {
		if msg.id == id {
			return msg
		}
	}
	return nil
}

func (m *microsoftFake) get(w http.ResponseWriter, r *http.Request, box *microsoftAccount, id string) {
	msg := m.find(box, id)
	if msg == nil {
		graphError(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
		return
	}
	writeJSON(w, http.StatusOK, selected(msg.resource(r), r.URL.Query().Get("$select")))
}

// attachments lists a message's attachments. Without a $select that leaves
// contentBytes out, Graph sends their content: that is a download.
func (m *microsoftFake) attachments(w http.ResponseWriter, r *http.Request, box *microsoftAccount, id string) {
	msg := m.find(box, id)
	if msg == nil {
		graphError(w, http.StatusNotFound, "ErrorItemNotFound", "The specified object was not found in the store.")
		return
	}
	sel := r.URL.Query().Get("$select")
	if sel == "" || slices.Contains(strings.Split(sel, ","), "contentBytes") {
		m.fetched = append(m.fetched, r.Method+" "+r.URL.RequestURI())
	}
	values := []map[string]any{}
	if msg.attachment != "" {
		values = append(values, selected(map[string]any{
			"@odata.type": "#microsoft.graph.fileAttachment", "id": "AAMkAD-att-" + msg.id,
			"name": msg.attachment, "contentType": "application/pdf", "size": 52113, "isInline": false,
			"contentBytes": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\n")),
		}, sel))
	}
	writeJSON(w, http.StatusOK, map[string]any{"value": values})
}

// recipient is a Graph recipient of "Name <address>".
func recipient(s string) map[string]any {
	a, err := mail.ParseAddress(s)
	if err != nil {
		a = &mail.Address{Address: s}
	}
	return map[string]any{"emailAddress": map[string]string{"name": a.Name, "address": a.Address}}
}

// resource is the message as Graph holds it. Its body is HTML unless the
// request prefers text: Graph turns a text body into HTML by default.
func (msg *graphMessage) resource(r *http.Request) map[string]any {
	body := map[string]string{"contentType": "html", "content": msg.html}
	switch {
	case prefers(r, `outlook.body-content-type="text"`):
		text := msg.text
		if msg.html != "" {
			text = stripTags(msg.html)
		}
		body = map[string]string{"contentType": "text", "content": text}
	case msg.html == "":
		body["content"] = "<html><head><meta http-equiv=\"Content-Type\" content=\"text/html; charset=utf-8\"></head>" +
			"<body><div>" + msg.text + "</div></body></html>"
	}
	headers := []map[string]string{
		{"name": "From", "value": msg.from},
		{"name": "To", "value": msg.to},
		{"name": "Subject", "value": msg.subject},
		{"name": "Date", "value": msg.date.Format(time.RFC1123Z)},
		{"name": "Message-ID", "value": msg.messageID},
	}
	if msg.inReplyTo != "" {
		headers = append(headers, map[string]string{"name": "In-Reply-To", "value": msg.inReplyTo})
	}
	if msg.references != "" {
		headers = append(headers, map[string]string{"name": "References", "value": msg.references})
	}
	date := msg.date.UTC().Format(time.RFC3339)
	return map[string]any{
		"id": msg.id, "subject": msg.subject, "receivedDateTime": date, "sentDateTime": date,
		"isRead": !msg.unread, "hasAttachments": msg.attachment != "",
		"from": recipient(msg.from), "sender": recipient(msg.from),
		"toRecipients": []any{recipient(msg.to)}, "ccRecipients": []any{},
		"body": body, "bodyPreview": "",
		"internetMessageId":      msg.messageID,
		"internetMessageHeaders": headers,
	}
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, c := range s {
		switch {
		case c == '<':
			in = true
		case c == '>':
			in = false
		case !in:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// selected keeps the properties of $select, and the id; without $select,
// Graph's default set, which leaves internetMessageHeaders out.
func selected(resource map[string]any, sel string) map[string]any {
	out := map[string]any{}
	if sel == "" {
		for k, v := range resource {
			if k != "internetMessageHeaders" {
				out[k] = v
			}
		}
		return out
	}
	for _, k := range strings.Split(sel, ",") {
		if v, ok := resource[strings.TrimSpace(k)]; ok {
			out[strings.TrimSpace(k)] = v
		}
	}
	if id, ok := resource["id"]; ok {
		out["id"] = id
	}
	if t, ok := resource["@odata.type"]; ok {
		out["@odata.type"] = t
	}
	return out
}

// sendMail takes a MIME message in base64, as text/plain, and answers 202
// with no body; a JSON message is recorded as such.
func (m *microsoftFake) sendMail(w http.ResponseWriter, r *http.Request, grant accessGrant) {
	if !slices.Contains(grant.scopes, scopeMailSend) {
		graphError(w, http.StatusForbidden, "ErrorAccessDenied", "Access is denied. Check credentials and try again.")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		graphError(w, http.StatusBadRequest, "BadRequest", "fake Graph: unreadable body")
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch media {
	case "text/plain":
		raw, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(body)), ""))
		if err != nil {
			graphError(w, http.StatusBadRequest, "ErrorMimeContentInvalidBase64String", "Invalid base64 string for MIME content.")
			return
		}
		m.sent = append(m.sent, graphSend{raw: raw, mime: true, user: grant.user})
	case "application/json":
		m.sent = append(m.sent, graphSend{raw: body, user: grant.user})
	default:
		graphError(w, http.StatusUnsupportedMediaType, "BadRequest", "fake Graph: sendMail takes text/plain (MIME) or JSON")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// Reading what Microsoft received.

func (m *microsoftFake) snapshot() microsoftSeen {
	m.browsing.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	return microsoftSeen{
		consents:   slices.Clone(m.consents),
		exchanges:  slices.Clone(m.exchanges),
		renewals:   m.renewals,
		requests:   slices.Clone(m.requests),
		mutableIDs: slices.Clone(m.mutableIDs),
		changes:    slices.Clone(m.changes),
		fetched:    slices.Clone(m.fetched),
		sent:       slices.Clone(m.sent),
		opened:     slices.Clone(m.opened),
	}
}

type microsoftSeen struct {
	consents   []msConsent
	exchanges  []msExchange
	renewals   int
	requests   []string
	mutableIDs []string
	changes    []string
	fetched    []string
	sent       []graphSend
	opened     []string
}
