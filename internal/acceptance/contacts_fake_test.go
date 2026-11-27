package acceptance_test

import (
	"fmt"
	"net/http"
	"slices"
)

// Scopes of the contacts, as the providers name them (E28-2).
const (
	scopeContacts      = "https://www.googleapis.com/auth/contacts"
	scopeUserInfoEmail = "https://www.googleapis.com/auth/userinfo.email"
	scopeContactsRW    = "Contacts.ReadWrite"
)

// Endpoints of the contacts, as the adapters are given them.

func (f *calendarFake) peopleAPI() string { return f.api.URL + "/v1" }
func (f *calendarFake) userInfo() string  { return f.api.URL + "/v1/userinfo" }

// serveContacts is the People API, Google's user info and Graph's
// contacts, on the API server of the calendar fake (calendar_fake_test.go,
// whose lock is held): each takes the access tokens of a grant that holds
// the scope it needs, and remembers the refresh token each came from. It
// tells whether it answered.
func (f *calendarFake) serveContacts(w http.ResponseWriter, r *http.Request, grant calendarGrant, refresh string) bool {
	need := func(provider, scope string) bool {
		if grant.provider != provider || !slices.Contains(grant.scopes, scope) {
			apiError(w, http.StatusForbidden, "insufficientPermissions", "insufficient scopes")
			return false
		}
		f.contactsUsed[provider] = append(f.contactsUsed[provider], refresh)
		return true
	}
	switch r.URL.Path {
	case "/v1/userinfo":
		if need(providerGoogle, scopeUserInfoEmail) {
			writeJSON(w, http.StatusOK, map[string]any{"sub": "1", "email": grant.user, "email_verified": true})
		}
	case "/v1/people/me/connections":
		if need(providerGoogle, scopeContacts) {
			var people []map[string]any
			for i, n := range f.people[grant.user] {
				people = append(people, map[string]any{
					"resourceName": fmt.Sprintf("people/c%d", i), "etag": fmt.Sprintf("%%etag-%d", i),
					"names": []map[string]any{{"metadata": map[string]any{"primary": true}, "displayName": n}},
				})
			}
			writeJSON(w, http.StatusOK, map[string]any{"connections": people, "totalItems": len(people)})
		}
	case "/v1.0/me/contactFolders":
		if need(providerMicrosoft, scopeContactsRW) {
			writeJSON(w, http.StatusOK, map[string]any{"value": []any{}})
		}
	case "/v1.0/me/contacts":
		if need(providerMicrosoft, scopeContactsRW) {
			var value []map[string]any
			for i, n := range f.people[grant.user] {
				value = append(value, map[string]any{
					"@odata.etag": fmt.Sprintf(`W/"ck-%d"`, i), "id": fmt.Sprintf("AAkALg-%d", i), "changeKey": fmt.Sprintf("ck-%d", i),
					"displayName": n,
				})
			}
			writeJSON(w, http.StatusOK, map[string]any{"value": value})
		}
	default:
		return false
	}
	return true
}
