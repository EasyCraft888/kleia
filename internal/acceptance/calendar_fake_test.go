package acceptance_test

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// calendarFake is Google and Microsoft on loopback, for the calendar
// scenarios (E29-2): one authorization server answering both Google's
// paths and the Microsoft identity platform's, the Calendar API v3 and
// Microsoft Graph, and the system browser the user signs in with. Nothing
// here reaches the network.
//
//   - The consent page answers at once, as the scenario says the user does:
//     signed in to the account of the browser, granting the scopes asked
//     or fewer, or refusing. It keeps what it was asked.
//   - The token endpoint checks the client, the code given once to that
//     redirect URI and the PKCE verifier, and hands out a refresh token of
//     the grant; a refresh token renews an access token of the same grant.
//   - The APIs take the access tokens of a grant that holds the scope they
//     need, and remember which refresh token each came from.
type calendarFake struct {
	mu sync.Mutex

	auth *httptest.Server // both authorization servers
	api  *httptest.Server // the Calendar API and Graph

	// The accounts the browser is signed in to, by provider.
	googleUser, microsoftUser string
	// What the user does on the consent page.
	deny    bool
	granted map[string][]string // provider → the scopes granted; nil grants those asked

	codes   map[string]calendarCode
	refresh map[string]calendarGrant // refresh token → grant
	access  map[string]string        // access token → its refresh token

	consents []calendarConsent
	browser  []error
	browsing sync.WaitGroup
	// events are the events of each user's calendar.
	events map[string][]calendarEvent
	// used are the refresh tokens of the access tokens each API took, by
	// provider.
	used map[string][]string
	// people are the display names of each user's contacts (E28-2,
	// contacts_fake_test.go), and contactsUsed the refresh tokens of the
	// access tokens each contacts API took, by provider.
	people       map[string][]string
	contactsUsed map[string][]string
}

type calendarCode struct {
	provider, client, redirect, challenge, user string
	scopes                                      []string
	used                                        bool
}

type calendarGrant struct {
	provider, client, user string
	scopes                 []string
}

// calendarConsent is a consent page as the browser opened it.
type calendarConsent struct {
	provider string
	path     string
	query    url.Values
}

type calendarEvent struct {
	title      string
	start, end time.Time
}

// Providers of the fake.
const (
	providerGoogle    = "Google"
	providerMicrosoft = "Microsoft"
)

// Scopes of the calendar, as the providers name them.
const (
	scopeCalendarEvents = "https://www.googleapis.com/auth/calendar.events"
	scopeCalendarList   = "https://www.googleapis.com/auth/calendar.calendarlist.readonly"
	scopeCalendarsRW    = "Calendars.ReadWrite"
)

// kleiaGoogleClient is Kleia's own Google client in the calendar scenarios.
var kleiaGoogleClient = [2]string{"kleia-desktop", "client-secret-1"}

func newCalendarFake() *calendarFake {
	f := &calendarFake{
		granted: map[string][]string{}, codes: map[string]calendarCode{}, refresh: map[string]calendarGrant{},
		access: map[string]string{}, events: map[string][]calendarEvent{}, used: map[string][]string{},
		people: map[string][]string{}, contactsUsed: map[string][]string{},
	}
	f.auth = httptest.NewServer(http.HandlerFunc(f.serveAuth))
	f.api = httptest.NewServer(http.HandlerFunc(f.serveAPI))
	return f
}

func (f *calendarFake) close() {
	if f == nil {
		return
	}
	f.browsing.Wait()
	f.auth.Close()
	f.api.Close()
}

// Endpoints, as the providers and the adapters are given them.

func (f *calendarFake) googleAuthURL() string  { return f.auth.URL + "/o/oauth2/v2/auth" }
func (f *calendarFake) googleTokenURL() string { return f.auth.URL + "/token" }
func (f *calendarFake) loginBase() string      { return f.auth.URL }
func (f *calendarFake) googleAPI() string      { return f.api.URL + "/calendar/v3" }
func (f *calendarFake) graphAPI() string       { return f.api.URL + "/v1.0/me" }

func (f *calendarFake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// signedIn hands out a refresh token of a grant made earlier: what the
// keychain holds for an email account saved before.
func (f *calendarFake) signedIn(provider, client, user string, scopes []string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.newRefresh(calendarGrant{provider: provider, client: client, user: user, scopes: scopes})
}

func (f *calendarFake) newRefresh(g calendarGrant) string {
	tok := "1//refresh-" + randomToken()
	f.refresh[tok] = g
	return tok
}

// grantOf is the grant of a refresh token.
func (f *calendarFake) grantOf(refresh string) (calendarGrant, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, ok := f.refresh[refresh]
	return g, ok
}

func (f *calendarFake) seenConsents() []calendarConsent {
	f.browsing.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.consents)
}

func (f *calendarFake) browserErrors() error {
	f.browsing.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.browser) == 0 {
		return nil
	}
	return fmt.Errorf("the browser: %v", f.browser)
}

// open is the system browser: it opens the consent page and follows its
// redirection to Kleia's loopback listener, in the background.
func (f *calendarFake) open(raw string) error {
	f.browsing.Add(1)
	go func() {
		defer f.browsing.Done()
		page, err := fetchPage(raw)
		if err == nil && page.status != http.StatusFound {
			err = fmt.Errorf("the consent page answered %d: %s", page.status, page.body)
		}
		if err == nil {
			var status int
			status, err = statusOf(page.location)
			if err == nil && status != http.StatusOK {
				err = fmt.Errorf("Kleia's loopback listener answered %d", status)
			}
		}
		if err != nil {
			f.mu.Lock()
			f.browser = append(f.browser, err)
			f.mu.Unlock()
		}
	}()
	return nil
}

// The authorization servers.

func (f *calendarFake) serveAuth(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/o/oauth2/v2/auth":
		f.consent(w, r, providerGoogle)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/authorize"):
		f.consent(w, r, providerMicrosoft)
	case r.Method == http.MethodPost && (r.URL.Path == "/token" || strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token")):
		f.token(w, r)
	default:
		http.Error(w, "fake: no such endpoint", http.StatusNotFound)
	}
}

func (f *calendarFake) consent(w http.ResponseWriter, r *http.Request, provider string) {
	q := r.URL.Query()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.consents = append(f.consents, calendarConsent{provider: provider, path: r.URL.Path, query: q})
	redirect := q.Get("redirect_uri")
	if !loopbackRedirect(redirect) || q.Get("code_challenge_method") != "S256" || q.Get("state") == "" {
		http.Error(w, "fake: a loopback redirect, a state and a PKCE challenge are required", http.StatusBadRequest)
		return
	}
	back := url.Values{"state": {q.Get("state")}}
	if f.deny {
		back.Set("error", "access_denied")
	} else {
		scopes := strings.Fields(q.Get("scope"))
		if g, ok := f.granted[provider]; ok {
			scopes = g
		}
		user := f.googleUser
		if provider == providerMicrosoft {
			user = f.microsoftUser
		}
		code := "code-" + randomToken()
		f.codes[code] = calendarCode{
			provider: provider, client: q.Get("client_id"), redirect: redirect,
			challenge: q.Get("code_challenge"), user: user, scopes: scopes,
		}
		back.Set("code", code)
	}
	http.Redirect(w, r, redirect+"?"+back.Encode(), http.StatusFound)
}

func (f *calendarFake) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		tokenError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	client, secret := clientOf(r)
	if client == kleiaGoogleClient[0] && secret != kleiaGoogleClient[1] {
		tokenError(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	var refresh string
	var grant calendarGrant
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		code, ok := f.codes[r.PostForm.Get("code")]
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || code.used || code.client != client || code.redirect != r.PostForm.Get("redirect_uri") ||
			base64.RawURLEncoding.EncodeToString(sum[:]) != code.challenge {
			tokenError(w, http.StatusBadRequest, "invalid_grant")
			return
		}
		code.used = true
		f.codes[r.PostForm.Get("code")] = code
		grant = calendarGrant{provider: code.provider, client: client, user: code.user, scopes: code.scopes}
		refresh = f.newRefresh(grant)
	case "refresh_token":
		g, ok := f.refresh[r.PostForm.Get("refresh_token")]
		if !ok || g.client != client {
			tokenError(w, http.StatusBadRequest, "invalid_grant")
			return
		}
		grant, refresh = g, r.PostForm.Get("refresh_token")
	default:
		tokenError(w, http.StatusBadRequest, "unsupported_grant_type")
		return
	}
	access := "access-" + randomToken()
	f.access[access] = refresh
	body := map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": 3599, "scope": strings.Join(grant.scopes, " ")}
	if r.PostForm.Get("grant_type") == "authorization_code" {
		body["refresh_token"] = refresh
	}
	writeJSON(w, http.StatusOK, body)
}

// The APIs.

func (f *calendarFake) serveAPI(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	refresh, ok := f.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	grant := f.refresh[refresh]
	if !ok {
		apiError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "invalid credentials")
		return
	}
	need := func(provider, scope string) bool {
		if grant.provider != provider || !slices.Contains(grant.scopes, scope) {
			apiError(w, http.StatusForbidden, "insufficientPermissions", "insufficient scopes")
			return false
		}
		f.used[provider] = append(f.used[provider], refresh)
		return true
	}
	path := r.URL.Path
	switch {
	case path == "/calendar/v3/users/me/calendarList/primary":
		if need(providerGoogle, scopeCalendarList) {
			writeJSON(w, http.StatusOK, map[string]any{"id": grant.user, "summary": grant.user, "accessRole": "owner", "primary": true})
		}
	case path == "/calendar/v3/users/me/calendarList":
		if need(providerGoogle, scopeCalendarList) {
			writeJSON(w, http.StatusOK, map[string]any{"items": []map[string]any{{"id": grant.user, "summary": grant.user, "accessRole": "owner", "primary": true}}})
		}
	case strings.HasPrefix(path, "/calendar/v3/calendars/") && strings.HasSuffix(path, "/events"):
		if need(providerGoogle, scopeCalendarEvents) {
			var items []map[string]any
			for i, e := range f.events[grant.user] {
				items = append(items, map[string]any{
					"id": fmt.Sprintf("ev%d", i), "etag": `"1"`, "status": "confirmed", "summary": e.title,
					"start": map[string]string{"dateTime": e.start.Format(time.RFC3339)},
					"end":   map[string]string{"dateTime": e.end.Format(time.RFC3339)},
				})
			}
			writeJSON(w, http.StatusOK, map[string]any{"items": items})
		}
	case path == "/v1.0/me":
		if grant.provider == providerMicrosoft && slices.Contains(grant.scopes, "User.Read") {
			f.used[providerMicrosoft] = append(f.used[providerMicrosoft], refresh)
			writeJSON(w, http.StatusOK, map[string]any{"mail": grant.user, "userPrincipalName": grant.user})
			return
		}
		apiError(w, http.StatusForbidden, "ErrorAccessDenied", "Access is denied.")
	case path == "/v1.0/me/calendars":
		if need(providerMicrosoft, scopeCalendarsRW) {
			writeJSON(w, http.StatusOK, map[string]any{"value": []map[string]any{{"id": "cal-1", "name": "Calendar", "canEdit": true, "isDefaultCalendar": true}}})
		}
	case strings.HasSuffix(path, "/calendarView"):
		if need(providerMicrosoft, scopeCalendarsRW) {
			var value []map[string]any
			for i, e := range f.events[grant.user] {
				value = append(value, map[string]any{
					"id": fmt.Sprintf("AAMk-%d", i), "@odata.etag": `W/"1"`, "subject": e.title, "type": "singleInstance", "showAs": "busy",
					"start": map[string]string{"dateTime": e.start.UTC().Format("2006-01-02T15:04:05.0000000"), "timeZone": "UTC"},
					"end":   map[string]string{"dateTime": e.end.UTC().Format("2006-01-02T15:04:05.0000000"), "timeZone": "UTC"},
				})
			}
			writeJSON(w, http.StatusOK, map[string]any{"value": value})
		}
	default:
		if !f.serveContacts(w, r, grant, refresh) {
			apiError(w, http.StatusNotFound, "NOT_FOUND", "fake: no such endpoint")
		}
	}
}
