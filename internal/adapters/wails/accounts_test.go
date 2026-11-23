package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

const mailKind = `{"type":"object","required":["username"],"properties":{
	"username":{"type":"string","minLength":1},
	"password":{"type":"string","format":"password"}},"additionalProperties":false}`

var mailModule = module.Manifest{
	ID: "mail", ConfigSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
	AccountKinds: map[string]json.RawMessage{"basic": json.RawMessage(mailKind)},
}

// fakeTester records what it was asked to test.
type fakeTester struct {
	secrets  ports.Secrets
	config   json.RawMessage
	password string
	err      error
}

func (f *fakeTester) TestAccount(ctx context.Context, _, _ string, config json.RawMessage, secrets ports.Secrets) ([]module.AccountCheck, error) {
	f.secrets, f.config = secrets, config
	f.password, _ = secrets.Get(ctx, "module/mail/accounts/work/password")
	if f.err != nil {
		return nil, f.err
	}
	return []module.AccountCheck{
		{Side: module.SideRead},
		{Side: module.SideSend, Err: errcode.New(errcode.EmailAuthFailed, "account", "work")},
	}, nil
}

type testedCatalog struct {
	manifests
	tester module.AccountTester
}

func (c testedCatalog) Tester(id string) module.AccountTester {
	if id == "mail" && c.tester != nil {
		return c.tester
	}
	return nil
}

func TestAccountsLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, store, secrets, applied := newSettingsWith(t, manifests{mailModule})

	if err := svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a","password":"p1"}`)); err != nil {
		t.Fatal(err)
	}
	acc := store.Current().Modules["mail"].Accounts["work"]
	if len(acc.Stamp) != 16 || strings.Contains(string(acc.Config), "p1") || secrets["module/mail/accounts/work/password"] != "p1" {
		t.Fatalf("account %+v, keychain %v", acc, secrets)
	}
	if store.Current().Modules["mail"].Enabled {
		t.Error("adding an account switched the module on")
	}
	if len(*applied) != 1 {
		t.Errorf("applied %d times", len(*applied))
	}

	pages := noErr(svc.Modules(ctx))
	if len(pages) != 1 || len(pages[0].Accounts) != 1 || pages[0].AccountKinds["basic"].Schema == nil {
		t.Fatalf("pages %+v", pages)
	}
	if v := pages[0].Accounts[0]; v.ID != "work" || v.Kind != "basic" || !v.Secrets["/password"] || strings.Contains(string(v.Config), "p1") {
		t.Errorf("account view %+v", v)
	}

	// Edited without a password: the stored one and the stamp are kept.
	if err := svc.UpdateAccount(ctx, "mail", "work", json.RawMessage(`{"username":"b","password":""}`)); err != nil {
		t.Fatal(err)
	}
	again := store.Current().Modules["mail"].Accounts["work"]
	if again.Stamp != acc.Stamp || !strings.Contains(string(again.Config), `"b"`) || secrets["module/mail/accounts/work/password"] != "p1" {
		t.Fatalf("after update %+v, keychain %v", again, secrets)
	}

	if err := svc.DeleteAccount(ctx, "mail", "work"); err != nil {
		t.Fatal(err)
	}
	if _, left := store.Current().Modules["mail"].Accounts["work"]; left || len(secrets) != 0 {
		t.Fatalf("after delete: %+v, keychain %v", store.Current().Modules["mail"], secrets)
	}
	// Deleting an absent account succeeds and writes nothing.
	n := len(*applied)
	if err := svc.DeleteAccount(ctx, "mail", "work"); err != nil || len(*applied) != n {
		t.Fatalf("absent account: %v, applied %d", err, len(*applied)-n)
	}
	// Re-added under the same name: a new stamp.
	if err := svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); err != nil {
		t.Fatal(err)
	}
	if s := store.Current().Modules["mail"].Accounts["work"].Stamp; s == acc.Stamp || len(s) != 16 {
		t.Errorf("stamp %q after re-adding, was %q", s, acc.Stamp)
	}
	if secrets["module/mail/accounts/work/password"] != "" {
		t.Error("a password was stored for an account added without one")
	}
}

func TestAccountRefusals(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _ := newSettingsWith(t, manifests{mailModule})
	cases := []struct {
		name string
		err  error
		want errcode.Code
	}{
		{"unknown module", svc.AddAccount(ctx, "nope", "work", "basic", nil), errcode.SettingsUnknownModule},
		{"invalid id", svc.AddAccount(ctx, "mail", "Work", "basic", nil), errcode.SettingsAccountIDInvalid},
		{"empty id", svc.AddAccount(ctx, "mail", "", "basic", nil), errcode.SettingsAccountIDInvalid},
		{"long id", svc.AddAccount(ctx, "mail", strings.Repeat("a", 33), "basic", nil), errcode.SettingsAccountIDTooLong},
		{"unknown kind", svc.AddAccount(ctx, "mail", "work", "pigeon", nil), errcode.SettingsUnknownAccountKind},
		{"invalid config", svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":""}`)), errcode.SettingsInvalidConfig},
		{"unreadable config", svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`[`)), errcode.SettingsInvalidConfig},
		{"unknown account", svc.UpdateAccount(ctx, "mail", "work", json.RawMessage(`{"username":"a"}`)), errcode.SettingsUnknownAccount},
		{"update unknown module", svc.UpdateAccount(ctx, "nope", "work", nil), errcode.SettingsUnknownModule},
		{"delete unknown module", svc.DeleteAccount(ctx, "nope", "work"), errcode.SettingsUnknownModule},
	}
	for _, c := range cases {
		if code(c.err) != c.want {
			t.Errorf("%s: %v, want %s", c.name, c.err, c.want)
		}
	}
	if err := svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); err != nil {
		t.Fatal(err)
	}
	err := svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`))
	if c, _ := errcode.As(err); c == nil || c.Code != errcode.SettingsAccountExists || c.Params["id"] != "work" {
		t.Errorf("existing id: %v", err)
	}
	if c, _ := errcode.As(svc.AddAccount(ctx, "mail", strings.Repeat("a", 33), "basic", nil)); c.Params["max"] != "32" {
		t.Errorf("too long: %v", c)
	}
}

func TestAccountsWithoutKeychain(t *testing.T) {
	ctx := context.Background()
	svc, store, _, _ := newSettingsWith(t, manifests{mailModule})
	if err := svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); err != nil {
		t.Fatal(err)
	}
	bare := wails.NewSettingsService(store, nil, nil, testedCatalog{manifests: manifests{mailModule}, tester: &fakeTester{}})
	if err := bare.AddAccount(ctx, "mail", "home", "basic", json.RawMessage(`{"username":"a","password":"p"}`)); code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("add: %v", err)
	}
	if err := bare.DeleteAccount(ctx, "mail", "work"); code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("delete: %v", err)
	}
	if _, kept := store.Current().Modules["mail"].Accounts["work"]; !kept {
		t.Error("the account was removed")
	}
	if v := noErr(bare.Modules(ctx)); len(v[0].Accounts) != 1 || v[0].Accounts[0].Secrets["/password"] {
		t.Errorf("views without keychain %+v", v)
	}
}

func TestTestAccount(t *testing.T) {
	ctx := context.Background()
	tester := &fakeTester{}
	_, store, secrets, applied := newSettingsWith(t, nil)
	svc := wails.NewSettingsService(store, secrets, func(s ports.Settings) { *applied = append(*applied, s) },
		testedCatalog{manifests: manifests{mailModule}, tester: tester})

	// Typed, before saving: the typed password, nothing stored.
	view, err := svc.TestAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a","password":"typed"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Checks) != 2 || !view.Checks[0].OK || view.Checks[1].OK || view.Checks[1].Error.Code != errcode.EmailAuthFailed {
		t.Fatalf("view %+v", view)
	}
	if tester.password != "typed" || strings.Contains(string(tester.config), "typed") || len(secrets) != 0 || len(*applied) != 0 {
		t.Fatalf("password %q, config %s, keychain %v, applied %d", tester.password, tester.config, secrets, len(*applied))
	}
	// A secret of an unsaved account is never read from the keychain: with
	// no password typed, the test is refused before any connection.
	secrets["module/mail/accounts/work/password"] = "leftover"
	secrets["other/secret"] = "other"
	tester.password = ""
	_, err = svc.TestAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidConfig || len(coded.Fields) != 1 ||
		coded.Fields[0].InstancePath != "/password" || coded.Fields[0].Keyword != "required" || tester.password != "" {
		t.Fatalf("unsaved account without a password: %v, tester read %q", err, tester.password)
	}
	if v, err := tester.secrets.Get(ctx, "other/secret"); err != nil || v != "other" {
		t.Errorf("other secrets are delegated: %q, %v", v, err)
	}
	// A saved account uses its stored password when none is typed.
	if err := svc.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a","password":"stored"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TestAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); err != nil || tester.password != "stored" {
		t.Fatalf("saved account: %q, %v", tester.password, err)
	}

	cases := []struct {
		name string
		svc  *wails.SettingsService
		id   string
		kind string
		cfg  string
		want errcode.Code
	}{
		{"unsupported", wails.NewSettingsService(store, secrets, nil, manifests{mailModule}), "work", "basic", `{"username":"a"}`, errcode.SettingsAccountTestUnsupported},
		{"unknown module", svc, "work", "basic", `{}`, errcode.SettingsUnknownModule},
		{"invalid id", svc, "Work", "basic", `{"username":"a"}`, errcode.SettingsAccountIDInvalid},
		{"unknown kind", svc, "work", "pigeon", `{"username":"a"}`, errcode.SettingsUnknownAccountKind},
		{"invalid config", svc, "work", "basic", `{"username":""}`, errcode.SettingsInvalidConfig},
	}
	for _, c := range cases {
		module := "mail"
		if c.name == "unknown module" {
			module = "nope"
		}
		_, err := c.svc.TestAccount(ctx, module, c.id, c.kind, json.RawMessage(c.cfg))
		if code(err) != c.want {
			t.Errorf("%s: %v, want %s", c.name, err, c.want)
		}
	}
	tester.err = errors.New("boom")
	if _, err := svc.TestAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); code(err) != errcode.Internal {
		t.Errorf("tester failure: %v", err)
	}
	if _, err := wails.NewSettingsService(store, secrets, nil, nil).TestAccount(ctx, "mail", "work", "basic", nil); code(err) != errcode.SettingsUnknownModule {
		t.Errorf("no catalogue: %v", err)
	}
}

// TestAccountViewHidesHandWrittenSecrets: a password written by hand in
// config.yaml never reaches the webview.
func TestAccountViewHidesHandWrittenSecrets(t *testing.T) {
	ctx := context.Background()
	svc, store, _, _ := newSettingsWith(t, manifests{mailModule})
	s := store.Current()
	s.Modules = map[string]ports.ModuleConfig{"mail": {Accounts: map[string]ports.AccountConfig{
		"work": {Kind: "basic", Config: json.RawMessage(`{"username":"a","password":"hand-written"}`)},
	}}}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	v := noErr(svc.Modules(ctx))[0].Accounts[0]
	if strings.Contains(string(v.Config), "hand-written") || !strings.Contains(string(v.Config), `"username":"a"`) {
		t.Errorf("account config sent to the webview: %s", v.Config)
	}
}
