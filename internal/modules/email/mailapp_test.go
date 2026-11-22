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

func TestAppleMailKind(t *testing.T) {
	man := email.Module{}.Manifest()
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(man.AccountKinds[email.KindAppleMail], &schema); err != nil {
		t.Fatal(err)
	}
	if len(schema.Properties) != 2 || strings.Join(schema.Required, ",") != "appAccount,address" {
		t.Errorf("schema %+v", schema)
	}
	if fields := module.AccountConnectFields(man, email.KindAppleMail); strings.Join(fields, ",") != "address,appAccount" {
		t.Errorf("connect fields %q", fields)
	}
	if secrets := module.AccountSecrets(man, email.KindAppleMail); len(secrets) != 0 {
		t.Errorf("secrets %q", secrets)
	}
	var (
		mu  sync.Mutex
		got []email.Account
	)
	tst := email.NewAccountTester(email.Deps{Check: map[string]email.CheckFunc{
		email.KindAppleMail: func(_ context.Context, _ string, acc email.Account, _ ports.Secrets) error {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, acc)
			return nil
		},
	}})
	cfg := json.RawMessage(`{"appAccount":"5D1C2B7E","address":"alice@icloud.test"}`)
	tst.TestAccount(context.Background(), "mac", email.KindAppleMail, cfg, nil) //nolint:errcheck // the account is what is checked
	if len(got) != 2 || got[0].App == nil || got[0].App.AccountID != "5D1C2B7E" || got[0].Address != "alice@icloud.test" || got[0].OAuth != nil {
		t.Errorf("sides %+v", got)
	}
}

// TestOutlookClassicTakesTheLongStoreIDsOutlookGives: a classic Outlook
// account is stored by a StoreID, hexadecimal and up to 4096 digits (that
// of a data file holds its path, that of an Exchange mailbox its DN); its
// form is apple_mail's.
func TestOutlookClassicTakesTheLongStoreIDsOutlookGives(t *testing.T) {
	man := email.Module{}.Manifest()
	account := func(id string) json.RawMessage {
		return json.RawMessage(`{"appAccount":"` + id + `","address":"alice@corp.test"}`)
	}
	for _, id := range []string{"0000000038A1BB10", strings.Repeat("0a", 300), strings.Repeat("B1", 2000), strings.Repeat("F", 4096)} {
		if fields, err := module.ValidateAccount(man, email.KindOutlookClassic, account(id)); err != nil || fields != nil {
			t.Errorf("a StoreID of %d digits: %v, %v", len(id), fields, err)
		}
	}
	for _, id := range []string{"", strings.Repeat("F", 4097), "00AB' OR 1=1", strings.Repeat("G", 600)} {
		if fields, err := module.ValidateAccount(man, email.KindOutlookClassic, account(id)); err != nil || len(fields) == 0 {
			t.Errorf("a StoreID %.20q of %d chars was accepted: %v", id, len(id), err)
		}
	}
	if fields, err := module.ValidateAccount(man, email.KindAppleMail, account(strings.Repeat("0a", 300))); err != nil || len(fields) == 0 {
		t.Errorf("an Apple Mail id over 512 was accepted: %v", err)
	}
	if fields := module.AccountConnectFields(man, email.KindOutlookClassic); strings.Join(fields, ",") != "address,appAccount" {
		t.Errorf("connect fields %q", fields)
	}
}

// appWorld is a world whose accounts are of a mail app kind, available as
// installed says.
func appWorld(installed *bool) (*world, email.Deps) {
	w := newWorld(map[string]*fakeBox{"mac": {summaries: []email.Summary{summary("a", 1)}}})
	d := w.deps()
	d.Settings = func() ports.Settings {
		s := w.settings()
		a := s.Modules[email.ID].Accounts["mac"]
		a.Kind = email.KindAppleMail
		a.Config = json.RawMessage(`{"appAccount":"5D1C2B7E","address":"alice@icloud.test"}`)
		s.Modules[email.ID].Accounts["mac"] = a
		return s
	}
	d.Open = map[string]func(email.Account) (email.Mailbox, error){email.KindAppleMail: func(acc email.Account) (email.Mailbox, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.opened = append(w.opened, acc)
		return w.boxes["mac"], nil
	}}
	d.OpenSender = map[string]func(email.Account) (email.Sender, error){email.KindAppleMail: func(email.Account) (email.Sender, error) {
		return nil, errors.New("opened")
	}}
	d.Available = map[string]func() bool{email.KindAppleMail: func() bool { return *installed }}
	return w, d
}

func TestAnAccountOfAKindNotAvailableFailsWithItsCode(t *testing.T) {
	installed := false
	w, d := appWorld(&installed)
	in := email.NewInbox(d)
	page, err := in.List(context.Background(), email.InboxQuery{})
	if err != nil || len(page.Errors) != 1 || !errors.Is(page.Errors[0].Err, email.ErrAppUnavailable) {
		t.Errorf("page %+v, %v", page, err)
	}
	if len(w.opened) != 0 {
		t.Error("the mailbox of an app not available was opened")
	}
	for _, h := range email.Tools(d) {
		if h.Spec().Name != email.ToolSend {
			continue
		}
		_, err := h.Run(context.Background(), json.RawMessage(`{"account":"mac","to":["bob@example.test"],"subject":"x","body":"y"}`))
		if err == nil || !strings.Contains(err.Error(), email.ErrAppUnavailable.Error()) {
			t.Errorf("send: %v", err)
		}
	}
	if email.KindAvailable(d)(email.KindAppleMail) || !email.KindAvailable(d)(email.KindIMAPSMTP) {
		t.Error("availability")
	}
	installed = true
	if page, _ := in.List(context.Background(), email.InboxQuery{}); len(page.Errors) != 0 || len(page.Messages) != 1 {
		t.Errorf("installed: %+v", page)
	}
	if !email.KindAvailable(email.Deps{})(email.KindAppleMail) {
		t.Error("a kind without a hook is not available")
	}
}
