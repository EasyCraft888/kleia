package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

func TestConnectorSignsAnOutlookAccountInWithNoSecret(t *testing.T) {
	var got []email.Account
	c := email.NewAccountConnector(email.Deps{Connect: map[string]email.ConnectFunc{
		email.KindOutlook: func(_ context.Context, _ string, acc email.Account, _ ports.Secrets) ([]module.Identity, error) {
			got = append(got, acc)
			return []module.Identity{{Address: "alice@contoso.test"}}, nil
		},
	}})
	for _, cfg := range []string{`{"clientId":"kleia-entra"}`, `{"clientId":"kleia-entra","tenant":"contoso.onmicrosoft.com"}`} {
		if ids, err := c.ConnectAccount(context.Background(), "office", email.KindOutlook, json.RawMessage(cfg), typedSecrets{}); err != nil || len(ids) != 1 {
			t.Fatalf("%s: %+v, %v", cfg, ids, err)
		}
	}
	if o := got[0].OAuth; o == nil || o.ClientID != "kleia-entra" || o.Tenant != "common" || o.ClientSecret != "" ||
		o.RefreshToken != "module/email/accounts/office/refreshtoken" {
		t.Errorf("account %+v", got[0].OAuth)
	}
	if got[1].OAuth.Tenant != "contoso.onmicrosoft.com" {
		t.Errorf("tenant %q", got[1].OAuth.Tenant)
	}
}

func TestAnOutlookTenantIsANameNeverAPath(t *testing.T) {
	c := email.NewAccountConnector(email.Deps{Connect: map[string]email.ConnectFunc{
		email.KindOutlook: func(context.Context, string, email.Account, ports.Secrets) ([]module.Identity, error) {
			return []module.Identity{{Address: "alice@contoso.test"}}, nil
		},
	}})
	for _, tenant := range []string{".", "..", "-common", "a/b"} {
		cfg, _ := json.Marshal(map[string]string{"clientId": "kleia-entra", "tenant": tenant})
		if _, err := c.ConnectAccount(context.Background(), "office", email.KindOutlook, cfg, typedSecrets{}); err == nil {
			t.Errorf("tenant %q accepted", tenant)
		}
	}
}

func TestOutlookKind(t *testing.T) {
	man := email.Module{}.Manifest()
	var schema struct {
		Properties map[string]struct {
			Default any    `json:"default"`
			Format  string `json:"format"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(man.AccountKinds[email.KindOutlook], &schema); err != nil {
		t.Fatal(err)
	}
	if _, ok := schema.Properties["clientsecret"]; ok || schema.Properties["tenant"].Default != "common" ||
		schema.Properties["refreshtoken"].Format != "password" {
		t.Errorf("schema %+v", schema)
	}
	if fields := module.AccountConnectFields(man, email.KindOutlook); len(fields) == 0 {
		t.Error("outlook has no connect step")
	}
	cfg := json.RawMessage(`{"clientId":"kleia-entra","address":"alice@contoso.test"}`)
	var (
		mu    sync.Mutex
		sides []email.Account
	)
	tst := email.NewAccountTester(email.Deps{Check: map[string]email.CheckFunc{
		email.KindOutlook: func(_ context.Context, _ string, acc email.Account, _ ports.Secrets) error {
			mu.Lock()
			defer mu.Unlock()
			sides = append(sides, acc)
			return nil
		},
	}})
	if checks, err := tst.TestAccount(context.Background(), "office", email.KindOutlook, cfg, nil); err != nil || len(checks) != 2 {
		t.Fatalf("checks %+v, %v", checks, err)
	}
	if len(sides) != 2 || sides[0].Address != "alice@contoso.test" || sides[0].OAuth == nil || sides[0].OAuth.Tenant != "common" {
		t.Errorf("sides %+v", sides)
	}
}

// limitedBox is a mailbox whose unread-only search scans a full window of
// its 100 most recent matches.
type limitedBox struct{ *fakeBox }

func (b limitedBox) SearchLimited(ctx context.Context, q email.SearchQuery) ([]email.Summary, int, error) {
	found, err := b.Search(ctx, q)
	if q.UnseenOnly {
		return found, 100, err
	}
	return found, 0, err
}

func limitedWorld() *world {
	return newWorld(map[string]*fakeBox{
		"office": {summaries: []email.Summary{summary("a", 1)}},
		"work":   {summaries: []email.Summary{summary("b", 2)}},
	})
}

func limitedDeps(w *world) email.Deps {
	d := w.deps()
	d.Open = map[string]func(email.Account) (email.Mailbox, error){email.KindIMAPSMTP: func(acc email.Account) (email.Mailbox, error) {
		mb, err := w.open(acc)
		if err != nil || !strings.HasPrefix(acc.Host, "office.") {
			return mb, err
		}
		return limitedBox{mb.(*fakeBox)}, nil
	}}
	return d
}

func TestALimitedSearchIsReported(t *testing.T) {
	w := limitedWorld()
	in := email.NewInbox(limitedDeps(w))
	page, err := in.Search(context.Background(), "", email.SearchQuery{UnseenOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Limits) != 1 || page.Limits[0] != (email.SearchLimit{Account: "office", SearchedRecent: 100}) {
		t.Errorf("limits %+v", page.Limits)
	}
	if page, _ := in.Search(context.Background(), "", email.SearchQuery{Text: "x"}); len(page.Limits) != 0 {
		t.Errorf("a text search is limited: %+v", page.Limits)
	}
	if page, _ := in.List(context.Background(), email.InboxQuery{}); len(page.Limits) != 0 {
		t.Errorf("a listing is limited: %+v", page.Limits)
	}
	w.boxes["office"].err = email.ErrUnreachable
	if page, _ := in.Search(context.Background(), "", email.SearchQuery{UnseenOnly: true}); len(page.Limits) != 0 || len(page.Errors) != 1 {
		t.Errorf("a failing account is limited: %+v", page)
	}
}

func TestTheSearchToolTellsItsLimits(t *testing.T) {
	w := limitedWorld()
	for _, h := range email.Tools(limitedDeps(w)) {
		if h.Spec().Name != email.ToolSearch {
			continue
		}
		if d := h.Spec().Description; !strings.Contains(d, `"limits": [{account, searchedRecent}]`) || !strings.Contains(d, "window was full") {
			t.Errorf("description %q", h.Spec().Description)
		}
		out, err := h.Run(context.Background(), json.RawMessage(`{"unread": true}`))
		if err != nil {
			t.Fatal(err)
		}
		var res struct {
			Limits []map[string]any `json:"limits"`
		}
		if err := json.Unmarshal([]byte(out.Text), &res); err != nil {
			t.Fatal(err)
		}
		if len(res.Limits) != 1 || res.Limits[0]["account"] != "office" || res.Limits[0]["searchedRecent"] != float64(100) {
			t.Errorf("limits %s", out.Text)
		}
		out, err = h.Run(context.Background(), json.RawMessage(`{"text": "a"}`))
		if err != nil || strings.Contains(out.Text, "limits") {
			t.Errorf("no limit: %s, %v", out.Text, err)
		}
		return
	}
	t.Fatal(errors.New("no search tool"))
}
