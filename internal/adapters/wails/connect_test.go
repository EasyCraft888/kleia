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

func (f *fakeConnector) ConnectAccount(ctx context.Context, _, _ string, config json.RawMessage, secrets ports.Secrets) ([]module.Identity, error) {
	f.calls++
	f.config = config
	f.secret, _ = secrets.Get(ctx, "module/mail/accounts/home/clientsecret")
	return f.identities, f.err
}

type connectCatalog struct {
	manifests
	connector module.AccountConnector
	tester    module.AccountTester
}

func (c connectCatalog) Connector(string) module.AccountConnector { return c.connector }
func (c connectCatalog) Tester(string) module.AccountTester       { return c.tester }

func identity(address, refresh string) module.Identity {
	a, _ := json.Marshal(address)
	return module.Identity{Address: address, Config: map[string]json.RawMessage{"address": a}, Secrets: map[string]string{"refreshtoken": refresh}}
}

func cfg(fields map[string]string) json.RawMessage {
	b, _ := json.Marshal(fields)
	return b
}

func TestConnectThenSave(t *testing.T) {
	ctx := context.Background()
	conn := &fakeConnector{identities: []module.Identity{identity("alice@gmail.test", "rt-1")}}
	svc, store, secrets, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: conn})

	view, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", cfg(map[string]string{"clientId": "c1", "clientsecret": "s1"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Identities) != 1 || view.Identities[0].Address != "alice@gmail.test" || view.Identities[0].Config["address"] != "alice@gmail.test" {
		t.Fatalf("view %+v", view)
	}
	if out, _ := json.Marshal(view); strings.Contains(string(out), "rt-1") {
		t.Errorf("a secret reaches the interface: %s", out)
	}
	if conn.secret != "s1" || strings.Contains(string(conn.config), "s1") || len(secrets) != 0 {
		t.Errorf("connector got %s, secret %q; keychain %v", conn.config, conn.secret, secrets)
	}
	if err := svc.AddAccount(ctx, "mail", "home", "oauth", cfg(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "alice@gmail.test"})); err != nil {
		t.Fatal(err)
	}
	if secrets["module/mail/accounts/home/refreshtoken"] != "rt-1" || secrets["module/mail/accounts/home/clientsecret"] != "s1" {
		t.Errorf("keychain %v", secrets)
	}
	if got := string(store.Current().Modules["mail"].Accounts["home"].Config); strings.Contains(got, "rt-1") || strings.Contains(got, "s1") {
		t.Errorf("config.yaml holds a secret: %s", got)
	}

	// Saved unchanged, without a new sign-in: accepted, the token kept.
	if err := svc.UpdateAccount(ctx, "mail", "home", cfg(map[string]string{"clientId": "c1", "address": "alice@gmail.test"})); err != nil {
		t.Errorf("unchanged: %v", err)
	}
	// Another client without a sign-in: refused, nothing written.
	before := string(store.Current().Modules["mail"].Accounts["home"].Config)
	err = svc.UpdateAccount(ctx, "mail", "home", cfg(map[string]string{"clientId": "c2", "address": "alice@gmail.test"}))
	if code(err) != errcode.SettingsSignInRequired {
		t.Errorf("changed client: %v", err)
	}
	if after := string(store.Current().Modules["mail"].Accounts["home"].Config); after != before {
		t.Errorf("written: %s", after)
	}
	// A stored account whose token is gone must sign in again.
	delete(secrets, "module/mail/accounts/home/refreshtoken")
	if err := svc.UpdateAccount(ctx, "mail", "home", cfg(map[string]string{"clientId": "c1", "address": "alice@gmail.test"})); code(err) != errcode.SettingsSignInRequired {
		t.Errorf("no stored token: %v", err)
	}
	// Signed in again, then saved: the new token replaces the old one.
	conn.identities = []module.Identity{identity("alice@gmail.test", "rt-2")}
	if _, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", cfg(map[string]string{"clientId": "c2"})); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateAccount(ctx, "mail", "home", cfg(map[string]string{"clientId": "c2", "address": "alice@gmail.test"})); err != nil {
		t.Fatal(err)
	}
	if secrets["module/mail/accounts/home/refreshtoken"] != "rt-2" {
		t.Errorf("keychain %v", secrets)
	}
}

func TestPendingSignInExpiresAndIsDiscarded(t *testing.T) {
	ctx := context.Background()
	conn := &fakeConnector{identities: []module.Identity{identity("alice@gmail.test", "rt-1")}}
	svc, _, secrets, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: conn})
	now := time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)
	wails.SetConnectionClock(svc, func() time.Time { return now })
	typed := cfg(map[string]string{"clientId": "c1", "clientsecret": "s1"})
	saved := cfg(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "alice@gmail.test"})

	if _, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	now = now.Add(wails.ConnectionTTL)
	if err := svc.AddAccount(ctx, "mail", "home", "oauth", saved); code(err) != errcode.SettingsSignInRequired {
		t.Errorf("after 10 minutes: %v", err)
	}
	if _, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	if err := svc.DiscardConnection("mail", "home"); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddAccount(ctx, "mail", "home", "oauth", saved); code(err) != errcode.SettingsSignInRequired || len(secrets) != 0 {
		t.Errorf("discarded: %v, keychain %v", err, secrets)
	}
}

func TestExpiredSignInsAreSweptFromMemory(t *testing.T) {
	ctx := context.Background()
	conn := &fakeConnector{identities: []module.Identity{identity("alice@gmail.test", "rt-1")}}
	svc, _, _, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: conn})
	now := time.Date(2026, 11, 22, 8, 0, 0, 0, time.UTC)
	wails.SetConnectionClock(svc, func() time.Time { return now })
	typed := cfg(map[string]string{"clientId": "c1", "clientsecret": "s1"})

	if _, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	now = now.Add(wails.ConnectionTTL - time.Second)
	if _, err := svc.ConnectAccount(ctx, "mail", "work", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	if n := wails.PendingConnections(svc); n != 2 {
		t.Fatalf("%d pending, want 2", n)
	}
	// The form of "home" never closes: another account's sign-in still
	// drops its secrets once expired.
	now = now.Add(time.Second)
	if _, err := svc.ConnectAccount(ctx, "mail", "other", "oauth", typed); err != nil {
		t.Fatal(err)
	}
	if n := wails.PendingConnections(svc); n != 2 {
		t.Errorf("%d pending after the TTL, want 2 (work, other)", n)
	}
	// Saving any account sweeps as well.
	now = now.Add(wails.ConnectionTTL)
	saved := cfg(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "alice@gmail.test"})
	if err := svc.AddAccount(ctx, "mail", "home", "oauth", saved); code(err) != errcode.SettingsSignInRequired {
		t.Errorf("expired: %v", err)
	}
	if n := wails.PendingConnections(svc); n != 0 {
		t.Errorf("%d pending, want none once all expired", n)
	}
}

func TestSeveralIdentitiesArePickedAtSave(t *testing.T) {
	ctx := context.Background()
	conn := &fakeConnector{identities: []module.Identity{identity("a@gmail.test", "rt-a"), identity("b@gmail.test", "rt-b")}}
	svc, _, secrets, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: conn})
	view, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", cfg(map[string]string{"clientId": "c1", "clientsecret": "s1"}))
	if err != nil || len(view.Identities) != 2 {
		t.Fatalf("view %+v, %v", view, err)
	}
	if err := svc.AddAccount(ctx, "mail", "home", "oauth", cfg(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "b@gmail.test"})); err != nil {
		t.Fatal(err)
	}
	if secrets["module/mail/accounts/home/refreshtoken"] != "rt-b" {
		t.Errorf("keychain %v", secrets)
	}
	if err := svc.AddAccount(ctx, "mail", "other", "oauth", cfg(map[string]string{"clientId": "c1", "address": "c@gmail.test"})); code(err) != errcode.SettingsSignInRequired {
		t.Errorf("another address: %v", err)
	}
}

func TestConnectRefusals(t *testing.T) {
	ctx := context.Background()
	conn := &fakeConnector{err: errcode.New(errcode.EmailSignInDenied, "account", "home")}
	svc, _, _, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: conn})
	typed := cfg(map[string]string{"clientId": "c1", "clientsecret": "s1"})
	if _, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", typed); code(err) != errcode.EmailSignInDenied {
		t.Errorf("denied: %v", err)
	}
	conn.err = context.Canceled
	if _, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", typed); code(err) != errcode.Cancelled {
		t.Errorf("cancelled: %v", err)
	}
	for name, call := range map[string]func() error{
		"unknown module": func() error { _, err := svc.ConnectAccount(ctx, "nope", "home", "oauth", typed); return err },
		"bad id":         func() error { _, err := svc.ConnectAccount(ctx, "mail", "Home!", "oauth", typed); return err },
		"unknown kind":   func() error { _, err := svc.ConnectAccount(ctx, "mail", "home", "nope", typed); return err },
		"no connect": func() error {
			_, err := svc.ConnectAccount(ctx, "mail", "home", "basic", cfg(map[string]string{"username": "u"}))
			return err
		},
		"invalid": func() error {
			_, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", cfg(map[string]string{}))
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
	if conn.calls != 2 {
		t.Errorf("connector called %d times", conn.calls)
	}
}

func TestTestAccountUsesThePendingSecrets(t *testing.T) {
	ctx := context.Background()
	conn := &fakeConnector{identities: []module.Identity{identity("alice@gmail.test", "rt-1")}}
	tester := &tokenTester{}
	svc, _, _, _ := newSettingsWith(t, connectCatalog{manifests: manifests{oauthModule}, connector: conn, tester: tester})
	if _, err := svc.ConnectAccount(ctx, "mail", "home", "oauth", cfg(map[string]string{"clientId": "c1", "clientsecret": "s1"})); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TestAccount(ctx, "mail", "home", "oauth", cfg(map[string]string{"clientId": "c1", "clientsecret": "s1", "address": "alice@gmail.test"})); err != nil {
		t.Fatal(err)
	}
	if tester.token != "rt-1" {
		t.Errorf("tested with %q", tester.token)
	}
}

type tokenTester struct{ token string }

func (f *tokenTester) TestAccount(ctx context.Context, _, _ string, _ json.RawMessage, secrets ports.Secrets) ([]module.AccountCheck, error) {
	var err error
	f.token, err = secrets.Get(ctx, "module/mail/accounts/home/refreshtoken")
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

func (c kindCatalog) KindAvailable(string) func(string) bool {
	return func(kind string) bool { return kind != "app" || c.available }
}

func TestAConnectStepMayFillSeveralRequiredFields(t *testing.T) {
	ctx := context.Background()
	app, _ := json.Marshal("A-1")
	addr, _ := json.Marshal("alice@icloud.test")
	conn := &fakeConnector{identities: []module.Identity{{
		Address: "alice@icloud.test", Config: map[string]json.RawMessage{"appAccount": app, "address": addr},
	}}}
	svc, _, _, _ := newSettingsWith(t, kindCatalog{connectCatalog: connectCatalog{manifests: manifests{appModule}, connector: conn}})
	if _, err := svc.ConnectAccount(ctx, "mail", "mac", "app", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("nothing typed: %v", err)
	}
	if err := svc.AddAccount(ctx, "mail", "mac", "app", cfg(map[string]string{"appAccount": "A-1", "address": "alice@icloud.test"})); err != nil {
		t.Fatal(err)
	}
	// A required field the step does not fill is still required.
	_, err := svc.ConnectAccount(ctx, "mail", "home", "basic", json.RawMessage(`{}`))
	if err == nil {
		t.Error("a kind without a connect step connected")
	}
}

func TestTheKindsTellWhetherTheyAreAvailable(t *testing.T) {
	cat := kindCatalog{connectCatalog: connectCatalog{manifests: manifests{appModule}}}
	svc, _, _, _ := newSettingsWith(t, cat)
	kinds := noErr(svc.Modules(context.Background()))[0].AccountKinds
	if kinds["app"].Available || !kinds["basic"].Available {
		t.Errorf("kinds %+v", kinds)
	}
	if out, _ := json.Marshal(kinds["app"]); !strings.Contains(string(out), `"available":false`) {
		t.Errorf("view %s", out)
	}
	cat.available = true
	svc, _, _, _ = newSettingsWith(t, cat)
	if !noErr(svc.Modules(context.Background()))[0].AccountKinds["app"].Available {
		t.Error("an available kind is not")
	}
	plain, _, _, _ := newSettingsWith(t, connectCatalog{manifests: manifests{appModule}})
	if !noErr(plain.Modules(context.Background()))[0].AccountKinds["app"].Available {
		t.Error("a catalogue without availability hides a kind")
	}
}
