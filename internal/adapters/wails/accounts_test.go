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

func (fake *fakeTester) TestAccount(ctx context.Context, _, _ string, config json.RawMessage, secrets ports.Secrets) ([]module.AccountCheck, error) {
	fake.secrets, fake.config = secrets, config
	fake.password, _ = secrets.Get(ctx, "module/mail/accounts/work/password")
	if fake.err != nil {
		return nil, fake.err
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

func (catalog testedCatalog) Tester(id string) module.AccountTester {
	if id == "mail" && catalog.tester != nil {
		return catalog.tester
	}
	return nil
}

func TestAccountsLifecycle(t *testing.T) {
	ctx := context.Background()
	service, store, secrets, applied := newSettingsWith(t, manifests{mailModule})

	if err := service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a","password":"p1"}`)); err != nil {
		t.Fatal(err)
	}
	account := store.Current().Modules["mail"].Accounts["work"]
	if len(account.Stamp) != 16 || strings.Contains(string(account.Config), "p1") || secrets["module/mail/accounts/work/password"] != "p1" {
		t.Fatalf("account %+v, keychain %v", account, secrets)
	}
	if store.Current().Modules["mail"].Enabled {
		t.Error("adding an account switched the module on")
	}
	if len(*applied) != 1 {
		t.Errorf("applied %d times", len(*applied))
	}

	pages := service.Modules(ctx)
	if len(pages) != 1 || len(pages[0].Accounts) != 1 || pages[0].AccountKinds["basic"].Schema == nil {
		t.Fatalf("pages %+v", pages)
	}
	if view := pages[0].Accounts[0]; view.ID != "work" || view.Kind != "basic" || !view.Secrets["/password"] || strings.Contains(string(view.Config), "p1") {
		t.Errorf("account view %+v", view)
	}

	// Edited without a password: the stored one and the stamp are kept.
	if err := service.UpdateAccount(ctx, "mail", "work", json.RawMessage(`{"username":"b","password":""}`)); err != nil {
		t.Fatal(err)
	}
	again := store.Current().Modules["mail"].Accounts["work"]
	if again.Stamp != account.Stamp || !strings.Contains(string(again.Config), `"b"`) || secrets["module/mail/accounts/work/password"] != "p1" {
		t.Fatalf("after update %+v, keychain %v", again, secrets)
	}

	if err := service.DeleteAccount(ctx, "mail", "work"); err != nil {
		t.Fatal(err)
	}
	if _, left := store.Current().Modules["mail"].Accounts["work"]; left || len(secrets) != 0 {
		t.Fatalf("after delete: %+v, keychain %v", store.Current().Modules["mail"], secrets)
	}
	// Deleting an absent account succeeds and writes nothing.
	count := len(*applied)
	if err := service.DeleteAccount(ctx, "mail", "work"); err != nil || len(*applied) != count {
		t.Fatalf("absent account: %v, applied %d", err, len(*applied)-count)
	}
	// Re-added under the same name: a new stamp.
	if err := service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); err != nil {
		t.Fatal(err)
	}
	if stamp := store.Current().Modules["mail"].Accounts["work"].Stamp; stamp == account.Stamp || len(stamp) != 16 {
		t.Errorf("stamp %q after re-adding, was %q", stamp, account.Stamp)
	}
	if secrets["module/mail/accounts/work/password"] != "" {
		t.Error("a password was stored for an account added without one")
	}
}

func TestAccountRefusals(t *testing.T) {
	ctx := context.Background()
	service, _, _, _ := newSettingsWith(t, manifests{mailModule})
	cases := []struct {
		name string
		err  error
		want errcode.Code
	}{
		{"unknown module", service.AddAccount(ctx, "nope", "work", "basic", nil), errcode.SettingsUnknownModule},
		{"invalid id", service.AddAccount(ctx, "mail", "Work", "basic", nil), errcode.SettingsAccountIDInvalid},
		{"empty id", service.AddAccount(ctx, "mail", "", "basic", nil), errcode.SettingsAccountIDInvalid},
		{"long id", service.AddAccount(ctx, "mail", strings.Repeat("a", 33), "basic", nil), errcode.SettingsAccountIDTooLong},
		{"unknown kind", service.AddAccount(ctx, "mail", "work", "pigeon", nil), errcode.SettingsUnknownAccountKind},
		{"invalid config", service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":""}`)), errcode.SettingsInvalidConfig},
		{"unreadable config", service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`[`)), errcode.SettingsInvalidConfig},
		{"unknown account", service.UpdateAccount(ctx, "mail", "work", json.RawMessage(`{"username":"a"}`)), errcode.SettingsUnknownAccount},
		{"update unknown module", service.UpdateAccount(ctx, "nope", "work", nil), errcode.SettingsUnknownModule},
		{"delete unknown module", service.DeleteAccount(ctx, "nope", "work"), errcode.SettingsUnknownModule},
	}
	for _, testCase := range cases {
		if code(testCase.err) != testCase.want {
			t.Errorf("%s: %v, want %s", testCase.name, testCase.err, testCase.want)
		}
	}
	if err := service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); err != nil {
		t.Fatal(err)
	}
	err := service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`))
	if coded, _ := errcode.As(err); coded == nil || coded.Code != errcode.SettingsAccountExists || coded.Params["id"] != "work" {
		t.Errorf("existing id: %v", err)
	}
	if coded, _ := errcode.As(service.AddAccount(ctx, "mail", strings.Repeat("a", 33), "basic", nil)); coded.Params["max"] != "32" {
		t.Errorf("too long: %v", coded)
	}
}

func TestAccountsWithoutKeychain(t *testing.T) {
	ctx := context.Background()
	service, store, _, _ := newSettingsWith(t, manifests{mailModule})
	if err := service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); err != nil {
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
	if view := bare.Modules(ctx); len(view[0].Accounts) != 1 || view[0].Accounts[0].Secrets["/password"] {
		t.Errorf("views without keychain %+v", view)
	}
}

func TestTestAccount(t *testing.T) {
	ctx := context.Background()
	tester := &fakeTester{}
	_, store, secrets, applied := newSettingsWith(t, nil)
	service := wails.NewSettingsService(store, secrets, func(settings ports.Settings) { *applied = append(*applied, settings) },
		testedCatalog{manifests: manifests{mailModule}, tester: tester})

	// Typed, before saving: the typed password, nothing stored.
	view, err := service.TestAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a","password":"typed"}`))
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
	_, err = service.TestAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidConfig || len(coded.Fields) != 1 ||
		coded.Fields[0].InstancePath != "/password" || coded.Fields[0].Keyword != "required" || tester.password != "" {
		t.Fatalf("unsaved account without a password: %v, tester read %q", err, tester.password)
	}
	if value, err := tester.secrets.Get(ctx, "other/secret"); err != nil || value != "other" {
		t.Errorf("other secrets are delegated: %q, %v", value, err)
	}
	// A saved account uses its stored password when none is typed.
	if err := service.AddAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a","password":"stored"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.TestAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); err != nil || tester.password != "stored" {
		t.Fatalf("saved account: %q, %v", tester.password, err)
	}

	cases := []struct {
		name    string
		service *wails.SettingsService
		id      string
		kind    string
		config  string
		want    errcode.Code
	}{
		{"unsupported", wails.NewSettingsService(store, secrets, nil, manifests{mailModule}), "work", "basic", `{"username":"a"}`, errcode.SettingsAccountTestUnsupported},
		{"unknown module", service, "work", "basic", `{}`, errcode.SettingsUnknownModule},
		{"invalid id", service, "Work", "basic", `{"username":"a"}`, errcode.SettingsAccountIDInvalid},
		{"unknown kind", service, "work", "pigeon", `{"username":"a"}`, errcode.SettingsUnknownAccountKind},
		{"invalid config", service, "work", "basic", `{"username":""}`, errcode.SettingsInvalidConfig},
	}
	for _, testCase := range cases {
		module := "mail"
		if testCase.name == "unknown module" {
			module = "nope"
		}
		_, err := testCase.service.TestAccount(ctx, module, testCase.id, testCase.kind, json.RawMessage(testCase.config))
		if code(err) != testCase.want {
			t.Errorf("%s: %v, want %s", testCase.name, err, testCase.want)
		}
	}
	tester.err = errors.New("boom")
	if _, err := service.TestAccount(ctx, "mail", "work", "basic", json.RawMessage(`{"username":"a"}`)); code(err) != errcode.Internal {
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
	service, store, _, _ := newSettingsWith(t, manifests{mailModule})
	settings := store.Current()
	settings.Modules = map[string]ports.ModuleConfig{"mail": {Accounts: map[string]ports.AccountConfig{
		"work": {Kind: "basic", Config: json.RawMessage(`{"username":"a","password":"hand-written"}`)},
	}}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	view := service.Modules(ctx)[0].Accounts[0]
	if strings.Contains(string(view.Config), "hand-written") || !strings.Contains(string(view.Config), `"username":"a"`) {
		t.Errorf("account config sent to the webview: %s", view.Config)
	}
}
