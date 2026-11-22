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
