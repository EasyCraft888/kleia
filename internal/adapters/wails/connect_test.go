package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

const oauthKind = `{"type":"object","required":["clientId","address"],"properties":{
	"clientId":{"type":"string","minLength":1},
	"clientsecret":{"type":"string","format":"password"},
	"refreshtoken":{"type":"string","format":"password"},
	"address":{"type":"string","format":"email"}},"additionalProperties":false}`

var oauthModule = module.Manifest{
	ID: "mail", ConfigSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
	AccountKinds: map[string]json.RawMessage{"oauth": json.RawMessage(oauthKind), "basic": json.RawMessage(mailKind)},
	AccountUISchemas: map[string]json.RawMessage{"oauth": json.RawMessage(
		`{"ui:order":["clientId"],"address":{"ui:widget":"connect"},"refreshtoken":{"ui:widget":"hidden"}}`)},
}

// fakeConnector reports the identities it is given, once per call.
type fakeConnector struct {
	identities []module.Identity
	err        error
	config     json.RawMessage
	secret     string
	calls      int
}

func (fake *fakeConnector) ConnectAccount(ctx context.Context, _, _ string, config json.RawMessage, secrets ports.Secrets) ([]module.Identity, error) {
	fake.calls++
	fake.config = config
	fake.secret, _ = secrets.Get(ctx, "module/mail/accounts/home/clientsecret")
	return fake.identities, fake.err
}

type connectCatalog struct {
	manifests
	connector module.AccountConnector
	tester    module.AccountTester
}

func (catalog connectCatalog) Connector(string) module.AccountConnector { return catalog.connector }
func (catalog connectCatalog) Tester(string) module.AccountTester       { return catalog.tester }

func identity(address, refresh string) module.Identity {
	encodedAddress, _ := json.Marshal(address)
	return module.Identity{Address: address, Config: map[string]json.RawMessage{"address": encodedAddress}, Secrets: map[string]string{"refreshtoken": refresh}}
}

func configJSON(fields map[string]string) json.RawMessage {
	encoded, _ := json.Marshal(fields)
	return encoded
}

func TestConnectThenSave(t *testing.T) {
	ctx := context.Background()
	connector := &fakeConnector{identities: []module.Identity{identity("alice@gmail.test", "rt-1")}}
	service, store, secrets, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: connector})

	view, err := service.ConnectAccount(ctx, "mail", "home", "oauth", configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Identities) != 1 || view.Identities[0].Address != "alice@gmail.test" || view.Identities[0].Config["address"] != "alice@gmail.test" {
		t.Fatalf("view %+v", view)
	}
	if out, _ := json.Marshal(view); strings.Contains(string(out), "rt-1") {
		t.Errorf("a secret reaches the interface: %s", out)
	}
	if connector.secret != "s1" || strings.Contains(string(connector.config), "s1") || len(secrets) != 0 {
		t.Errorf("connector got %s, secret %q; keychain %v", connector.config, connector.secret, secrets)
	}
	if err := service.AddAccount(ctx, "mail", "home", "oauth", configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "alice@gmail.test"})); err != nil {
		t.Fatal(err)
	}
	if secrets["module/mail/accounts/home/refreshtoken"] != "rt-1" || secrets["module/mail/accounts/home/clientsecret"] != "s1" {
		t.Errorf("keychain %v", secrets)
	}
	if got := string(store.Current().Modules["mail"].Accounts["home"].Config); strings.Contains(got, "rt-1") || strings.Contains(got, "s1") {
		t.Errorf("config.yaml holds a secret: %s", got)
	}

	// Saved unchanged, without a new sign-in: accepted, the token kept.
	if err := service.UpdateAccount(ctx, "mail", "home", configJSON(map[string]string{"clientId": "c1", "address": "alice@gmail.test"})); err != nil {
		t.Errorf("unchanged: %v", err)
	}
	// Another client without a sign-in: refused, nothing written.
	before := string(store.Current().Modules["mail"].Accounts["home"].Config)
	err = service.UpdateAccount(ctx, "mail", "home", configJSON(map[string]string{"clientId": "c2", "address": "alice@gmail.test"}))
	if code(err) != errcode.SettingsSignInRequired {
		t.Errorf("changed client: %v", err)
	}
	if after := string(store.Current().Modules["mail"].Accounts["home"].Config); after != before {
		t.Errorf("written: %s", after)
	}
	// A stored account whose token is gone must sign in again.
	delete(secrets, "module/mail/accounts/home/refreshtoken")
	if err := service.UpdateAccount(ctx, "mail", "home", configJSON(map[string]string{"clientId": "c1", "address": "alice@gmail.test"})); code(err) != errcode.SettingsSignInRequired {
		t.Errorf("no stored token: %v", err)
	}
	// Signed in again, then saved: the new token replaces the old one.
	connector.identities = []module.Identity{identity("alice@gmail.test", "rt-2")}
	if _, err := service.ConnectAccount(ctx, "mail", "home", "oauth", configJSON(map[string]string{"clientId": "c2"})); err != nil {
		t.Fatal(err)
	}
	if err := service.UpdateAccount(ctx, "mail", "home", configJSON(map[string]string{"clientId": "c2", "address": "alice@gmail.test"})); err != nil {
		t.Fatal(err)
	}
	if secrets["module/mail/accounts/home/refreshtoken"] != "rt-2" {
		t.Errorf("keychain %v", secrets)
	}
}

func TestPendingSignInExpiresAndIsDiscarded(t *testing.T) {
	ctx := context.Background()
	connector := &fakeConnector{identities: []module.Identity{identity("alice@gmail.test", "rt-1")}}
	service, _, secrets, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: connector})
	now := time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)
	wails.SetConnectionClock(service, func() time.Time { return now })
	typed := configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1"})
	saved := configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "alice@gmail.test"})

	if _, err := service.ConnectAccount(ctx, "mail", "home", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	now = now.Add(wails.ConnectionTTL)
	if err := service.AddAccount(ctx, "mail", "home", "oauth", saved); code(err) != errcode.SettingsSignInRequired {
		t.Errorf("after 10 minutes: %v", err)
	}
	if _, err := service.ConnectAccount(ctx, "mail", "home", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	service.DiscardConnection("mail", "home")
	if err := service.AddAccount(ctx, "mail", "home", "oauth", saved); code(err) != errcode.SettingsSignInRequired || len(secrets) != 0 {
		t.Errorf("discarded: %v, keychain %v", err, secrets)
	}
}

func TestExpiredSignInsAreSweptFromMemory(t *testing.T) {
	ctx := context.Background()
	connector := &fakeConnector{identities: []module.Identity{identity("alice@gmail.test", "rt-1")}}
	service, _, _, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: connector})
	now := time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)
	wails.SetConnectionClock(service, func() time.Time { return now })
	typed := configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1"})

	if _, err := service.ConnectAccount(ctx, "mail", "home", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	now = now.Add(wails.ConnectionTTL - time.Second)
	if _, err := service.ConnectAccount(ctx, "mail", "work", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	if count := wails.PendingConnections(service); count != 2 {
		t.Fatalf("%d pending, want 2", count)
	}
	// The form of "home" never closes: another account's sign-in still
	// drops its secrets once expired.
	now = now.Add(time.Second)
	if _, err := service.ConnectAccount(ctx, "mail", "other", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	if count := wails.PendingConnections(service); count != 2 {
		t.Errorf("%d pending after the TTL, want 2 (work, other)", count)
	}
	// Saving any account sweeps as well.
	now = now.Add(wails.ConnectionTTL)
	saved := configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "alice@gmail.test"})
	if err := service.AddAccount(ctx, "mail", "home", "oauth", saved); code(err) != errcode.SettingsSignInRequired {
		t.Errorf("expired: %v", err)
	}
	if count := wails.PendingConnections(service); count != 0 {
		t.Errorf("%d pending, want none once all expired", count)
	}
}

func TestSeveralIdentitiesArePickedAtSave(t *testing.T) {
	ctx := context.Background()
	connector := &fakeConnector{identities: []module.Identity{identity("a@gmail.test", "rt-a"), identity("b@gmail.test", "rt-b")}}
	service, _, secrets, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: connector})
	view, err := service.ConnectAccount(ctx, "mail", "home", "oauth", configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1"}))
	if err != nil || len(view.Identities) != 2 {
		t.Fatalf("view %+v, %v", view, err)
	}
	if err := service.AddAccount(ctx, "mail", "home", "oauth", configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "b@gmail.test"})); err != nil {
		t.Fatal(err)
	}
	if secrets["module/mail/accounts/home/refreshtoken"] != "rt-b" {
		t.Errorf("keychain %v", secrets)
	}
	if err := service.AddAccount(ctx, "mail", "other", "oauth", configJSON(map[string]string{"clientId": "c1", "address": "c@gmail.test"})); code(err) != errcode.SettingsSignInRequired {
		t.Errorf("another address: %v", err)
	}
}

func TestConnectRefusals(t *testing.T) {
	ctx := context.Background()
	connector := &fakeConnector{err: errcode.New(errcode.EmailSignInDenied, "account", "home")}
	service, _, _, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: connector})
	typed := configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1"})
	if _, err := service.ConnectAccount(ctx, "mail", "home", "oauth", typed); code(err) != errcode.EmailSignInDenied {
		t.Errorf("denied: %v", err)
	}
	connector.err = context.Canceled
	if _, err := service.ConnectAccount(ctx, "mail", "home", "oauth", typed); code(err) != errcode.Cancelled {
		t.Errorf("cancelled: %v", err)
	}
	for name, call := range map[string]func() error{
		"unknown module": func() error { _, err := service.ConnectAccount(ctx, "nope", "home", "oauth", typed); return err },
		"bad id":         func() error { _, err := service.ConnectAccount(ctx, "mail", "Home!", "oauth", typed); return err },
		"unknown kind":   func() error { _, err := service.ConnectAccount(ctx, "mail", "home", "nope", typed); return err },
		"no connect": func() error {
			_, err := service.ConnectAccount(ctx, "mail", "home", "basic", configJSON(map[string]string{"username": "u"}))
			return err
		},
		"invalid": func() error {
			_, err := service.ConnectAccount(ctx, "mail", "home", "oauth", configJSON(map[string]string{}))
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// No connector in the catalogue.
	bare, _, _, _ := newSettingsWith(t, manifests{oauthModule})
	if _, err := bare.ConnectAccount(ctx, "mail", "home", "oauth", typed); code(err) != errcode.Internal {
		t.Errorf("no connector: %v", err)
	}
	if connector.calls != 2 {
		t.Errorf("connector called %d times", connector.calls)
	}
}

func TestTestAccountUsesThePendingSecrets(t *testing.T) {
	ctx := context.Background()
	connector := &fakeConnector{identities: []module.Identity{identity("alice@gmail.test", "rt-1")}}
	tester := &tokenTester{}
	service, _, _, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: connector, tester: tester})
	if _, err := service.ConnectAccount(ctx, "mail", "home", "oauth", configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1"})); err != nil {
		t.Fatal(err)
	}
	if _, err := service.TestAccount(ctx, "mail", "home", "oauth", configJSON(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "alice@gmail.test"})); err != nil {
		t.Fatal(err)
	}
	if tester.token != "rt-1" {
		t.Errorf("tested with %q", tester.token)
	}
}

type tokenTester struct{ token string }

func (fake *tokenTester) TestAccount(ctx context.Context, _, _ string, _ json.RawMessage, secrets ports.Secrets) ([]module.AccountCheck, error) {
	var err error
	fake.token, err = secrets.Get(ctx, "module/mail/accounts/home/refreshtoken")
	if err != nil {
		return nil, errors.New("no token")
	}
	return nil, nil
}

const appKind = `{"type":"object","required":["appAccount","address"],"properties":{
	"appAccount":{"type":"string","minLength":1},
	"address":{"type":"string","format":"email"}},"additionalProperties":false}`

var appModule = module.Manifest{
	ID: "mail", ConfigSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
	AccountKinds: map[string]json.RawMessage{"app": json.RawMessage(appKind), "basic": json.RawMessage(mailKind)},
	AccountUISchemas: map[string]json.RawMessage{"app": json.RawMessage(
		`{"address":{"ui:widget":"connect"},"appAccount":{"ui:widget":"hidden"}}`)},
}

// kindCatalog is a connectCatalog whose "app" kind is available as set.
type kindCatalog struct {
	connectCatalog
	available bool
}

func (catalog kindCatalog) KindAvailable(string) func(string) bool {
	return func(kind string) bool { return kind != "app" || catalog.available }
}

func TestAConnectStepMayFillSeveralRequiredFields(t *testing.T) {
	ctx := context.Background()
	app, _ := json.Marshal("A-1")
	address, _ := json.Marshal("alice@icloud.test")
	connector := &fakeConnector{identities: []module.Identity{{
		Address: "alice@icloud.test", Config: map[string]json.RawMessage{"appAccount": app, "address": address},
	}}}
	service, _, _, _ := newSettingsWith(t, kindCatalog{connectCatalog: connectCatalog{manifests: manifests{appModule}, connector: connector}})
	if _, err := service.ConnectAccount(ctx, "mail", "mac", "app", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("nothing typed: %v", err)
	}
	if err := service.AddAccount(ctx, "mail", "mac", "app", configJSON(map[string]string{"appAccount": "A-1", "address": "alice@icloud.test"})); err != nil {
		t.Fatal(err)
	}
	// A required field the step does not fill is still required.
	_, err := service.ConnectAccount(ctx, "mail", "home", "basic", json.RawMessage(`{}`))
	if err == nil {
		t.Error("a kind without a connect step connected")
	}
}

func TestTheKindsTellWhetherTheyAreAvailable(t *testing.T) {
	catalog := kindCatalog{connectCatalog: connectCatalog{manifests: manifests{appModule}}}
	service, _, _, _ := newSettingsWith(t, catalog)
	kinds := service.Modules(context.Background())[0].AccountKinds
	if kinds["app"].Available || !kinds["basic"].Available {
		t.Errorf("kinds %+v", kinds)
	}
	if out, _ := json.Marshal(kinds["app"]); !strings.Contains(string(out), `"available":false`) {
		t.Errorf("view %s", out)
	}
	catalog.available = true
	service, _, _, _ = newSettingsWith(t, catalog)
	if !service.Modules(context.Background())[0].AccountKinds["app"].Available {
		t.Error("an available kind is not")
	}
	plain, _, _, _ := newSettingsWith(t, connectCatalog{manifests: manifests{appModule}})
	if !plain.Modules(context.Background())[0].AccountKinds["app"].Available {
		t.Error("a catalogue without availability hides a kind")
	}
}
