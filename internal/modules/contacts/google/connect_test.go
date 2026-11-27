package google

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/oauth"
)

// authServer is Google's authorization server on loopback: it grants the
// scopes asked, or those of granted, and hands out the access token the
// fake API takes.
type authServer struct {
	*httptest.Server
	granted string // the scopes granted; "" grants those asked
	deny    bool
	asked   url.Values
}

func newAuth(t *testing.T) *authServer {
	t.Helper()
	a := &authServer{}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth" {
			a.asked = r.URL.Query()
			back := url.Values{"state": {a.asked.Get("state")}}
			if a.deny {
				back.Set("error", "access_denied")
			} else {
				back.Set("code", "c1")
			}
			http.Redirect(w, r, a.asked.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
			return
		}
		scope := a.granted
		if scope == "" {
			scope = a.asked.Get("scope")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "tok", "token_type": "Bearer", "expires_in": 3600, "refresh_token": "rt-contacts", "scope": scope,
		})
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *authServer) provider(client string) oauth.Provider {
	p := oauth.Google(oauth.Client{ID: client, Secret: "s"}, Scopes...)
	p.AuthURL, p.TokenURL = a.URL+"/auth", a.URL+"/token"
	return p
}

func follow(raw string) error {
	go func() {
		resp, err := http.Get(raw) //nolint:noctx // the test's browser
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
	}()
	return nil
}

func request(address string) contacts.ConnectRequest {
	return contacts.ConnectRequest{AccountID: "perso", Kind: contacts.KindGoogle, Mail: contacts.Identity{
		MailAccount: "perso", Kind: contacts.KindGoogle, Address: address,
	}}
}

func TestConnectAsksTheContactsScopesOnlyWithTheLoginHint(t *testing.T) {
	a, f := newAuth(t), newAPI(t)
	ids, err := Connect(a.provider("kleia"), follow, f.opts()...)(context.Background(), request("Alice@gmail.test"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0].Address != "Alice@gmail.test" || ids[0].Secrets["refreshtoken"] != "rt-contacts" ||
		string(ids[0].Config["address"]) != `"Alice@gmail.test"` {
		t.Errorf("identities %+v", ids)
	}
	if a.asked.Get("login_hint") != "Alice@gmail.test" || a.asked.Get("scope") != strings.Join(Scopes, " ") ||
		a.asked.Get("include_granted_scopes") != "" || a.asked.Get("access_type") != "offline" {
		t.Errorf("consent page %v", a.asked)
	}
}

func TestConnectRefusals(t *testing.T) {
	a, f := newAuth(t), newAPI(t)
	if _, err := Connect(a.provider("kleia"), follow, f.opts()...)(context.Background(), request("carol@gmail.test")); !errors.Is(err, contacts.ErrAccountMismatch) {
		t.Errorf("another address: %v", err)
	}
	a.granted = ScopeEmail
	if _, err := Connect(a.provider("kleia"), follow, f.opts()...)(context.Background(), request("alice@gmail.test")); !errors.Is(err, contacts.ErrScopeMissing) {
		t.Errorf("no contacts scope: %v", err)
	}
	a.granted, a.deny = "", true
	if _, err := Connect(a.provider("kleia"), follow, f.opts()...)(context.Background(), request("alice@gmail.test")); !errors.Is(err, contacts.ErrSignInDenied) {
		t.Errorf("denied: %v", err)
	}
	if _, err := Connect(a.provider(""), follow, f.opts()...)(context.Background(), request("alice@gmail.test")); !errors.Is(err, contacts.ErrNoClient) {
		t.Errorf("no client: %v", err)
	}
}

func TestConnectFailuresOfTheUserInfoAreNeverAContactCode(t *testing.T) {
	for _, c := range []struct {
		status int
		file   string
		want   error
	}{
		{http.StatusNotFound, "error_404.json", contacts.ErrUnreachable},
		{http.StatusForbidden, "error_403_forbidden.json", contacts.ErrUnreachable},
		{http.StatusForbidden, "error_403_scope.json", contacts.ErrScopeMissing},
		{http.StatusUnauthorized, "", contacts.ErrAuthFailed},
	} {
		a, f := newAuth(t), newAPI(t)
		f.status, f.file = c.status, c.file
		_, err := Connect(a.provider("kleia"), follow, f.opts()...)(context.Background(), request("alice@gmail.test"))
		if !errors.Is(err, c.want) || errors.Is(err, contacts.ErrContactNotFound) || errors.Is(err, contacts.ErrReadOnly) {
			t.Errorf("%d %s: %v", c.status, c.file, err)
		}
	}
}
