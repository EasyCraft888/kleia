package graph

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

// authServer is the Microsoft identity platform on loopback.
type authServer struct {
	*httptest.Server
	granted string
	asked   url.Values
	path    string
	client  string
}

func newAuth(t *testing.T) *authServer {
	t.Helper()
	a := &authServer{}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/authorize") {
			a.asked, a.path = r.URL.Query(), r.URL.Path
			back := url.Values{"state": {a.asked.Get("state")}, "code": {"c1"}}
			http.Redirect(w, r, a.asked.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
			return
		}
		_ = r.ParseForm()
		a.client = r.PostForm.Get("client_id")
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

func (a *authServer) provider(tenant string) oauth.Provider {
	p := oauth.Microsoft(tenant, Scopes...)
	p.AuthURL = a.URL + strings.TrimPrefix(p.AuthURL, oauth.MicrosoftLogin)
	p.TokenURL = a.URL + strings.TrimPrefix(p.TokenURL, oauth.MicrosoftLogin)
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

func request(address, tenant string) contacts.ConnectRequest {
	return contacts.ConnectRequest{AccountID: "work", Kind: contacts.KindMicrosoft, Mail: contacts.Identity{
		MailAccount: "work", Kind: contacts.KindMicrosoft, Address: address, ClientID: "app-1", Tenant: tenant,
	}}
}

func TestConnectAsksTheContactsOnlyOnTheOutlookAppAndTenant(t *testing.T) {
	a, f := newAuth(t), newAPI(t)
	ids, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", "contoso.test"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0].Secrets["refreshtoken"] != "rt-contacts" || string(ids[0].Config["clientId"]) != `"app-1"` ||
		string(ids[0].Config["tenant"]) != `"contoso.test"` || string(ids[0].Config["address"]) != `"alice@contoso.test"` {
		t.Errorf("identities %+v", ids)
	}
	if a.asked.Get("login_hint") != "alice@contoso.test" || a.asked.Get("scope") != "offline_access User.Read Contacts.ReadWrite" ||
		a.path != "/contoso.test/oauth2/v2.0/authorize" || a.client != "app-1" {
		t.Errorf("consent page %s %v, client %s", a.path, a.asked, a.client)
	}
	ids, err = Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", ""))
	if _, set := ids[0].Config["tenant"]; err != nil || set {
		t.Errorf("no tenant: %+v, %v", ids, err)
	}
}

func TestConnectRefusals(t *testing.T) {
	a, f := newAuth(t), newAPI(t)
	if _, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("carol@contoso.test", "")); !errors.Is(err, contacts.ErrAccountMismatch) {
		t.Errorf("another address: %v", err)
	}
	a.granted = "offline_access User.Read Mail.Read"
	if _, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", "")); !errors.Is(err, contacts.ErrScopeMissing) {
		t.Errorf("no contacts scope: %v", err)
	}
	r := request("alice@contoso.test", "")
	r.Mail.ClientID = ""
	if _, err := Connect(a.provider, follow, f.opts()...)(context.Background(), r); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("no client: %v", err)
	}
}

func TestConnectReadsTheAddressAsTheOutlookSignIn(t *testing.T) {
	a, f := newAuth(t), newAPI(t)
	f.status, f.file = http.StatusOK, "me_display_mail.json"
	if _, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", "")); err != nil {
		t.Errorf("a mail that is no address: %v", err)
	}
}

func TestConnectFailuresOfMeAreNeverAContactCode(t *testing.T) {
	for _, c := range []struct {
		status int
		file   string
		want   error
	}{
		{http.StatusNotFound, "error_404.json", contacts.ErrUnreachable},
		{http.StatusForbidden, "error_403_forbidden.json", contacts.ErrUnreachable},
		{http.StatusBadRequest, "", contacts.ErrUnreachable},
		{http.StatusUnauthorized, "", contacts.ErrAuthFailed},
	} {
		a, f := newAuth(t), newAPI(t)
		f.status, f.file = c.status, c.file
		_, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", ""))
		if !errors.Is(err, c.want) || errors.Is(err, contacts.ErrContactNotFound) || errors.Is(err, contacts.ErrReadOnly) ||
			errors.Is(err, contacts.ErrInvalidContact) {
			t.Errorf("%d: %v", c.status, err)
		}
	}
}
