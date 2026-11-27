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

	"github.com/easycraft/kleia/internal/modules/calendar"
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
			"access_token": "tok", "token_type": "Bearer", "expires_in": 3600, "refresh_token": "rt-calendar", "scope": scope,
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

func request(address, tenant string) calendar.ConnectRequest {
	return calendar.ConnectRequest{AccountID: "work", Kind: calendar.KindMicrosoft, Mail: calendar.Identity{
		MailAccount: "work", Kind: calendar.KindMicrosoft, Address: address, ClientID: "app-1", Tenant: tenant,
	}}
}

func TestConnectAsksTheCalendarOnlyOnTheOutlookAppAndTenant(t *testing.T) {
	a, f := newAuth(t), newGraph(t)
	ids, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", "contoso.test"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0].Secrets["refreshtoken"] != "rt-calendar" || string(ids[0].Config["clientId"]) != `"app-1"` ||
		string(ids[0].Config["tenant"]) != `"contoso.test"` || string(ids[0].Config["address"]) != `"alice@contoso.test"` {
		t.Errorf("identities %+v", ids)
	}
	if a.asked.Get("login_hint") != "alice@contoso.test" || a.asked.Get("scope") != "offline_access User.Read Calendars.ReadWrite" ||
		a.path != "/contoso.test/oauth2/v2.0/authorize" || a.client != "app-1" {
		t.Errorf("consent page %s %v, client %s", a.path, a.asked, a.client)
	}
	ids, err = Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", ""))
	if _, set := ids[0].Config["tenant"]; err != nil || set {
		t.Errorf("no tenant: %+v, %v", ids, err)
	}
}

func TestConnectRefusals(t *testing.T) {
	a, f := newAuth(t), newGraph(t)
	if _, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("carol@contoso.test", "")); !errors.Is(err, calendar.ErrAccountMismatch) {
		t.Errorf("another address: %v", err)
	}
	a.granted = "offline_access User.Read Mail.Read"
	if _, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", "")); !errors.Is(err, calendar.ErrScopeMissing) {
		t.Errorf("no calendar scope: %v", err)
	}
	r := request("alice@contoso.test", "")
	r.Mail.ClientID = ""
	if _, err := Connect(a.provider, follow, f.opts()...)(context.Background(), r); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("no client: %v", err)
	}
}

func TestConnectReadsTheAddressAsTheOutlookSignIn(t *testing.T) {
	a, f := newAuth(t), newGraph(t)
	f.status, f.file = http.StatusOK, "me_display_mail.json"
	if _, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", "")); err != nil {
		t.Errorf("a mail that is no address: %v", err)
	}
}

func TestConnectFailuresOfMeAreNeverAnEventCode(t *testing.T) {
	for _, c := range []struct {
		status int
		file   string
		want   error
	}{
		{http.StatusNotFound, "error_404.json", calendar.ErrUnreachable},
		{http.StatusForbidden, "error_403_readonly.json", calendar.ErrUnreachable},
		{http.StatusBadRequest, "", calendar.ErrUnreachable},
		{http.StatusUnauthorized, "", calendar.ErrAuthFailed},
	} {
		a, f := newAuth(t), newGraph(t)
		f.status, f.file = c.status, c.file
		_, err := Connect(a.provider, follow, f.opts()...)(context.Background(), request("alice@contoso.test", ""))
		if !errors.Is(err, c.want) || errors.Is(err, calendar.ErrEventNotFound) || errors.Is(err, calendar.ErrReadOnly) ||
			errors.Is(err, calendar.ErrInvalidEvent) {
			t.Errorf("%d: %v", c.status, err)
		}
	}
}
