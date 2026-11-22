package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/mailapp"
	"github.com/easycraft/kleia/internal/modules/email/mailapp/mailapptest"
	"github.com/easycraft/kleia/internal/modules/email/oauth"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func switchedEmail(on bool) ports.Settings {
	return ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {Enabled: on, Config: json.RawMessage(`{}`)}}}
}

// TestModuleToolsFollowTheSwitch: switching the email module off removes
// its tools at once, switching it on brings them back, once.
func TestModuleToolsFollowTheSwitch(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	built := 0
	m := &moduleTools{
		wrap: env.Core.Wrap, tools: tools, modules: []module.Module{email.Module{}},
		handlers: map[string]func() []command.Handler{email.ID: func() []command.Handler {
			built++
			return email.Tools(email.Deps{})
		}},
	}
	has := func() bool { return slices.Contains(tools.Names(), email.ToolList) }

	if err := m.sync(switchedEmail(false)); err != nil || has() {
		t.Fatalf("off at startup: tools %v, err %v", tools.Names(), err)
	}
	if err := m.sync(switchedEmail(true)); err != nil || !has() {
		t.Fatalf("switched on: tools %v, err %v", tools.Names(), err)
	}
	// Another change of the settings: no duplicate registration.
	if err := m.sync(switchedEmail(true)); err != nil || built != 1 {
		t.Fatalf("saved again: built %d times, err %v", built, err)
	}
	if err := m.sync(switchedEmail(false)); err != nil || has() {
		t.Fatalf("switched off: tools %v, err %v", tools.Names(), err)
	}
	if err := m.sync(switchedEmail(true)); err != nil || !has() || built != 2 {
		t.Fatalf("on again: tools %v, built %d, err %v", tools.Names(), built, err)
	}
}

func TestModuleToolsRegistrationFailure(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	m := &moduleTools{
		wrap: env.Core.Wrap, tools: tools, modules: []module.Module{email.Module{}},
		handlers: map[string]func() []command.Handler{email.ID: func() []command.Handler {
			h := commandtest.NewHandler(email.ToolList)
			return []command.Handler{h, h} // the same name twice
		}},
	}
	if err := m.sync(switchedEmail(true)); err == nil {
		t.Fatal("a duplicate tool was registered")
	}
	if len(tools.Names()) != 0 {
		t.Errorf("tools left: %v", tools.Names())
	}
}

func TestCatalogue(t *testing.T) {
	tester := email.NewAccountTester(email.Deps{})
	c := catalogue{modules: []module.Module{email.Module{}}, testers: map[string]module.AccountTester{email.ID: tester}}
	if got := c.Manifests(); len(got) != 1 || got[0].ID != email.ID {
		t.Errorf("manifests %+v", got)
	}
	if c.Tester(email.ID) != tester || c.Tester("notes") != nil {
		t.Error("testers by module")
	}
}

func TestCheckIMAPSMTPRefusesAnInvalidAccount(t *testing.T) {
	for _, side := range []string{module.SideRead, module.SideSend} {
		if err := checkIMAPSMTP(context.Background(), side, email.Account{}, nil); err == nil {
			t.Errorf("%s: an empty account was checked", side)
		}
	}
}

// emptyKeychain holds no secret.
type emptyKeychain struct{}

func (emptyKeychain) Get(context.Context, ports.SecretRef) (string, error) {
	return "", ports.ErrSecretNotFound
}

func TestCheckGmail(t *testing.T) {
	cache := oauth.NewCache()
	signedOut := email.Account{Address: "a@gmail.test", OAuth: &email.OAuthAccount{
		ClientID: "c", RefreshToken: "module/email/accounts/a/refreshtoken",
	}}
	for _, side := range []string{module.SideRead, module.SideSend} {
		// No refresh token stored: refused before reaching Google.
		if err := checkGmail(context.Background(), side, signedOut, cache, oauth.ReadOnly(emptyKeychain{})); !errors.Is(err, email.ErrAuthFailed) {
			t.Errorf("%s: %v", side, err)
		}
		if err := checkGmail(context.Background(), side, email.Account{}, cache, oauth.ReadOnly(emptyKeychain{})); !errors.Is(err, email.ErrInvalidAccount) {
			t.Errorf("%s: not an OAuth account: %v", side, err)
		}
	}
	d := mailDeps(nil, nil, cache, func(string) error { return nil })
	for _, kind := range []string{email.KindIMAPSMTP, email.KindGmail} {
		if d.Open[kind] == nil || d.OpenSender[kind] == nil || d.Check[kind] == nil {
			t.Errorf("%s is not wired", kind)
		}
	}
	if d.Connect[email.KindGmail] == nil {
		t.Error("no sign-in for gmail")
	}
	if _, err := d.Open[email.KindGmail](email.Account{}); err == nil {
		t.Error("a gmail mailbox without OAuth")
	}
	if _, err := d.OpenSender[email.KindGmail](email.Account{}); err == nil {
		t.Error("a gmail sender without OAuth")
	}
}

func TestCheckOutlook(t *testing.T) {
	cache := oauth.NewCache()
	signedOut := email.Account{Address: "a@contoso.test", OAuth: &email.OAuthAccount{
		ClientID: "c", Tenant: "common", RefreshToken: "module/email/accounts/a/refreshtoken",
	}}
	for _, side := range []string{module.SideRead, module.SideSend} {
		// No refresh token stored: refused before reaching Microsoft.
		if err := checkOutlook(context.Background(), side, signedOut, cache, oauth.ReadOnly(emptyKeychain{})); !errors.Is(err, email.ErrAuthFailed) {
			t.Errorf("%s: %v", side, err)
		}
		if err := checkOutlook(context.Background(), side, email.Account{}, cache, oauth.ReadOnly(emptyKeychain{})); !errors.Is(err, email.ErrInvalidAccount) {
			t.Errorf("%s: not an OAuth account: %v", side, err)
		}
	}
	d := mailDeps(nil, nil, cache, func(string) error { return nil })
	if d.Open[email.KindOutlook] == nil || d.OpenSender[email.KindOutlook] == nil || d.Check[email.KindOutlook] == nil || d.Connect[email.KindOutlook] == nil {
		t.Error("outlook is not wired")
	}
	if _, err := d.Open[email.KindOutlook](email.Account{}); err == nil {
		t.Error("an outlook mailbox without OAuth")
	}
	if _, err := d.OpenSender[email.KindOutlook](email.Account{}); err == nil {
		t.Error("an outlook sender without OAuth")
	}
	if err := d.Check[email.KindOutlook](context.Background(), module.SideRead, email.Account{}, emptyKeychain{}); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("check without OAuth: %v", err)
	}
}

func TestMailAppsAreWiredOnTheBridgeAndTheDetection(t *testing.T) {
	d := mailDeps(nil, nil, oauth.NewCache(), func(string) error { return nil })
	if d.Open[email.KindAppleMail] == nil || d.Available[email.KindAppleMail] == nil {
		t.Fatal("apple_mail is not wired")
	}
	b, err := mailapptest.FromDir("../../internal/modules/email/mailapp/testdata")
	if err != nil {
		t.Fatal(err)
	}
	if d.Open[email.KindOutlookClassic] == nil || d.Available[email.KindOutlookClassic] == nil || d.Connect[email.KindOutlookClassic] == nil {
		t.Fatal("outlook_classic is not wired")
	}
	installed := false
	withMailApps(&d, map[string]mailapp.Bridge{email.KindAppleMail: b, email.KindOutlookClassic: b},
		func() map[string]bool { return map[string]bool{email.KindAppleMail: installed} })
	if email.KindAvailable(d)(email.KindOutlookClassic) {
		t.Error("classic Outlook is available where it is not detected")
	}
	pc := email.Account{Address: "alice@corp.test", App: &email.AppAccount{AccountID: "0000000038A1BB1005E5101AA1BB08002B2A56C2"}}
	if mb, err := d.Open[email.KindOutlookClassic](pc); err != nil || mb == nil {
		t.Errorf("open outlook_classic: %v", err)
	}
	if ids, err := d.Connect[email.KindOutlookClassic](context.Background(), "pc", email.Account{}, nil); err != nil || len(ids) != 1 {
		t.Errorf("connect outlook_classic %+v, %v", ids, err)
	}
	if runs := b.Runs(); len(runs) != 1 || runs[0].Script != mailapp.OutlookAccounts {
		t.Errorf("runs %+v", runs)
	}
	b, _ = mailapptest.FromDir("../../internal/modules/email/mailapp/testdata")
	withMailApps(&d, map[string]mailapp.Bridge{email.KindAppleMail: b, email.KindOutlookClassic: b},
		func() map[string]bool { return map[string]bool{email.KindAppleMail: installed} })
	if email.KindAvailable(d)(email.KindAppleMail) {
		t.Error("available where it is not installed")
	}
	installed = true
	if !email.KindAvailable(d)(email.KindAppleMail) || len(b.Runs()) != 0 {
		t.Errorf("the detection ran %d scripts", len(b.Runs()))
	}
	acc := email.Account{Address: "alice@icloud.test", App: &email.AppAccount{AccountID: "5D1C2B7E-0F4A-4C9E-9B1D-3A8E6F2C4D10"}}
	for _, side := range []string{module.SideRead, module.SideSend} {
		if err := d.Check[email.KindAppleMail](context.Background(), side, acc, nil); err != nil {
			t.Errorf("%s: %v", side, err)
		}
		if err := d.Check[email.KindAppleMail](context.Background(), side, email.Account{}, nil); !errors.Is(err, email.ErrInvalidAccount) {
			t.Errorf("%s without an app account: %v", side, err)
		}
	}
	if _, err := d.Open[email.KindAppleMail](acc); err != nil {
		t.Error(err)
	}
	if _, err := d.OpenSender[email.KindAppleMail](acc); err != nil {
		t.Error(err)
	}
	if ids, err := d.Connect[email.KindAppleMail](context.Background(), "mac", email.Account{}, nil); err != nil || len(ids) != 2 {
		t.Errorf("connect %+v, %v", ids, err)
	}
	if (catalogue{available: map[string]func(string) bool{email.ID: email.KindAvailable(d)}}).KindAvailable(email.ID) == nil {
		t.Error("the catalogue tells no availability")
	}
}
