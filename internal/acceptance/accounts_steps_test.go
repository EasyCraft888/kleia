package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/cucumber/godog"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	imapadapter "github.com/easycraft/kleia/internal/modules/email/imap"
	smtpadapter "github.com/easycraft/kleia/internal/modules/email/smtp"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the email accounts in the settings (E10-6): adding, editing,
// removing and testing accounts through wails.SettingsService, as the
// settings screen calls it.
//
// The settings are saved by the real yamlconfig store on a temporary
// config.yaml; secrets go to an in-memory keychain that can be told to fail.
// The accounts point at one fake IMAP server (imapmemserver) and one fake
// SMTP server (go-smtp), both on loopback TLS. What the inbox and the tools
// see is read through wails.EmailService and the email.read tool, built on
// the store's current settings, exactly as cmd/assistant builds them: no
// restart between a change and what they show.

// accountKeychain is the system keychain: in memory, and it can refuse to
// store or to delete.
type accountKeychain struct {
	mu         sync.Mutex
	values     map[ports.SecretRef]string
	failSet    bool
	failDelete bool
}

var errKeychainLocked = errors.New("keychain: locked")

func (k *accountKeychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if v, ok := k.values[ref]; ok {
		return v, nil
	}
	return "", fmt.Errorf("secret %q absent", ref)
}

func (k *accountKeychain) Set(_ context.Context, ref ports.SecretRef, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failSet {
		return errKeychainLocked
	}
	k.values[ref] = v
	return nil
}

func (k *accountKeychain) Delete(_ context.Context, ref ports.SecretRef) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.failDelete {
		return errKeychainLocked
	}
	delete(k.values, ref)
	return nil
}

func (k *accountKeychain) snapshot() map[ports.SecretRef]string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return maps.Clone(k.values)
}

// accountsCatalog is the catalogue of built-in modules the settings are
// given: the email module, as cmd/assistant lists it, its connection test
// wired with the real IMAP and SMTP adapters trusting testCertificate().
type accountsCatalog struct{ w *accountsWorld }

func (accountsCatalog) Manifests() []module.Manifest {
	return []module.Manifest{email.Module{}.Manifest()}
}

func (c accountsCatalog) Tester(moduleID string) module.AccountTester {
	if moduleID != email.ID {
		return nil
	}
	// The world's kinds (gmail, E10-7) bring their own connection test.
	d, err := c.w.deps()
	if err != nil {
		return nil
	}
	checks := maps.Clone(d.Check)
	if checks == nil {
		checks = map[string]email.CheckFunc{}
	}
	maps.Copy(checks, map[string]email.CheckFunc{
		email.KindIMAPSMTP: func(ctx context.Context, side string, acc email.Account, secrets ports.Secrets) error {
			tc, err := testCertificate()
			if err != nil {
				return err
			}
			if side == module.SideRead {
				mb, err := imapadapter.New(acc, secrets, imapadapter.WithRootCAs(tc.cert.Leaf))
				if err != nil {
					return fmt.Errorf("new IMAP mailbox: %w", err)
				}
				return mb.Check(ctx)
			}
			s, err := smtpadapter.New(acc, secrets, smtpadapter.WithRootCAs(tc.cert.Leaf))
			if err != nil {
				return fmt.Errorf("new SMTP sender: %w", err)
			}
			return s.Check(ctx)
		},
	})
	return email.NewAccountTester(email.Deps{Check: checks})
}

type accountsWorld struct {
	dir      string
	store    *yamlconfig.Store
	keychain *accountKeychain
	service  *wails.SettingsService

	imap  *emailWorld // the fake IMAP server, one user per mailbox
	smtp  *smtpServer // the fake SMTP server, the same users
	users map[string]*imapmemserver.User

	// What the action changed, and what it left.
	before struct {
		file     []byte
		keychain map[ports.SecretRef]string
	}
	err     error           // what the settings refused with
	tested  json.RawMessage // what the connection test returned, as JSON
	earlier *panelPage      // the inbox as the user opened it before the action

	google    func() *googleFake // Google, faked on loopback (E10-7)
	cache     any                // Kleia's token cache, kept for the scenario (E10-7)
	connected json.RawMessage    // what the sign-in returned, as JSON (E10-7)
	// cancelSignIn cancels the pending sign-in, as closing the form does (E10-7).
	cancelSignIn context.CancelFunc
	page         *panelPage // the inbox as the user opened it last (E10-7)

	microsoft func() *microsoftFake // Microsoft, faked on loopback (E10-8)

	mail    func() *appleMailFake // Apple Mail, behind the fake automation bridge (E10-9)
	mailApp mailAppPage           // the email module page as last opened (E10-9)
}

func initAccounts(sc *godog.ScenarioContext, google func() *googleFake, microsoft func() *microsoftFake, mail func() *appleMailFake) {
	var w *accountsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		dir, err := os.MkdirTemp("", "kleia-accounts")
		w = &accountsWorld{
			dir:      dir,
			keychain: &accountKeychain{values: map[ports.SecretRef]string{}},
			users:    map[string]*imapmemserver.User{},
			google:   google,

			microsoft: microsoft,

			mail: mail,
		}
		return ctx, err
	})
	initConnect(sc, func() *accountsWorld { return w })
	initConnectOutlook(sc, func() *accountsWorld { return w })
	initConnectMail(sc, func() *accountsWorld { return w })
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		closeErr := errors.Join(w.imap.close(), w.smtp.close())
		_ = os.RemoveAll(w.dir)
		return ctx, closeErr
	})

	// Scenery.
	step(sc, `^the email module is switched on in the settings$`, func() error { return w.switchOn() })
	step(sc, `^a mail server on loopback TLS, for IMAP and SMTP, with the users:$`, func(table *godog.Table) error {
		return w.startServers(table)
	})
	step(sc, `^the inbox of "([^"]+)" holds the message "([^"]+)"$`, func(username, subject string) error {
		user, ok := w.users[username]
		if !ok {
			return fmt.Errorf("no mail server user %q", username)
		}
		return appendTo(user, rawMessage("Bob <bob@work.test>", subject, referenceDate, "Hello Alice.", false), false, referenceDate)
	})
	step(sc, `^the system keychain refuses to store secrets$`, func() { w.keychain.failSet = true })
	step(sc, `^the system keychain refuses to delete secrets$`, func() { w.keychain.failDelete = true })

	// Actions, and the same actions as scenery.
	added := func(id, username, password string) error {
		w.add(id, username, password)
		if w.err != nil {
			return fmt.Errorf("adding %q was refused: %s", id, described(w.err))
		}
		return nil
	}
	step(sc, `^the user added from the settings the account "([^"]+)" for "([^"]+)" with the password "([^"]+)"$`, added)
	step(sc, `^the user adds from the settings the account "([^"]*)" for "([^"]+)" with the password "([^"]+)"$`, func(id, username, password string) {
		w.add(id, username, password)
	})
	step(sc, `^the user adds from the settings the accounts:$`, func(table *godog.Table) error {
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := added(r["name"], r["username"], r["password"]); err != nil {
				return err
			}
		}
		return nil
	})
	step(sc, `^the user edits the account "([^"]+)" from the settings, setting its address to "([^"]+)" and leaving the password empty$`, func(id, address string) error {
		return w.edit(id, address)
	})
	step(sc, `^the user removes the account "([^"]+)" from the settings$`, func(id string) {
		w.remove(id)
	})
	step(sc, `^the user removed the account "([^"]+)" from the settings$`, func(id string) error {
		w.remove(id)
		if w.err != nil {
			return fmt.Errorf("removing %q was refused: %s", id, described(w.err))
		}
		return nil
	})
	step(sc, `^the user tests, before saving, the account "([^"]+)" for "([^"]+)" with the password "([^"]+)"$`, func(id, username, password string) error {
		return w.test(id, username, password)
	})
	step(sc, `^the user opened the inbox$`, func(ctx context.Context) error {
		page, err := w.openInbox(ctx)
		if err != nil {
			return err
		}
		w.earlier = &page
		return nil
	})

	// The configuration file.
	step(sc, `^the configuration file lists the email accounts "([^"]+)" and "([^"]+)" of kind "([^"]+)"$`, func(a, b, kind string) error {
		return w.expectAccounts([]string{a, b}, kind)
	})
	step(sc, `^the configuration file lists the email account "([^"]+)" only$`, func(id string) error {
		return w.expectAccounts([]string{id}, email.KindIMAPSMTP)
	})
	step(sc, `^the configuration file has no email account "([^"]+)"$`, func(id string) error {
		accounts, err := w.savedAccounts()
		if err != nil {
			return err
		}
		if _, found := accounts[id]; found {
			return fmt.Errorf("config.yaml holds the account %q", id)
		}
		return nil
	})
	step(sc, `^the configuration file holds neither "([^"]+)" nor "([^"]+)"$`, func(a, b string) error {
		data, err := os.ReadFile(w.store.Path())
		if err != nil {
			return fmt.Errorf("read config.yaml: %w", err)
		}
		for _, secret := range []string{a, b} {
			if bytes.Contains(data, []byte(secret)) {
				return fmt.Errorf("config.yaml holds %q:\n%s", secret, data)
			}
		}
		return nil
	})
	step(sc, `^the configuration file gives the email account "([^"]+)" the address "([^"]+)" and the kind "([^"]+)"$`, func(id, address, kind string) error {
		return w.expectAddress(id, address, kind)
	})
	step(sc, `^the configuration file and the system keychain are as they were before$`, func() error { return w.expectUnchanged() })

	// The keychain.
	step(sc, `^the system keychain holds "([^"]+)" under "([^"]+)"$`, func(value, ref string) error {
		got, err := w.keychain.Get(context.Background(), ports.SecretRef(ref))
		if err != nil || got != value {
			return fmt.Errorf("the keychain holds %q under %s (%w), expected %q", got, ref, err, value)
		}
		return nil
	})
	step(sc, `^the system keychain holds nothing under "([^"]+)"$`, func(prefix string) error {
		for ref := range w.keychain.snapshot() {
			if strings.HasPrefix(string(ref), prefix) {
				return fmt.Errorf("the keychain still holds %s", ref)
			}
		}
		return nil
	})

	// Refusals.
	step(sc, `^the settings refuse the account with the code "([^"]+)"$`, func(code string) error {
		_, err := w.refusal(code)
		return err
	})
	step(sc, `^the settings refuse the account with the code "([^"]+)" naming the id "([^"]+)"$`, func(code, id string) error {
		got, err := w.refusal(code)
		if err != nil {
			return err
		}
		if got.Params["id"] != id {
			return fmt.Errorf("the refusal names the id %q, expected %q: %s", got.Params["id"], id, described(got))
		}
		return nil
	})

	// The inbox and the tools.
	step(sc, `^the inbox, opened (?:without a restart|again), lists "([^"]+)" from the account "([^"]+)"$`, func(ctx context.Context, subject, id string) error {
		_, err := w.listedNow(ctx, subject, id)
		return err
	})
	step(sc, `^the inbox, opened again, lists "([^"]+)" from the account "([^"]+)" under a new reference$`, func(ctx context.Context, subject, id string) error {
		ref, err := w.listedNow(ctx, subject, id)
		if err != nil {
			return err
		}
		old, err := w.earlierRef(subject)
		if err != nil {
			return err
		}
		if ref == old {
			return fmt.Errorf("the new account lists %q under its old reference %q", subject, old)
		}
		return nil
	})
	step(sc, `^"([^"]+)" still opens from the earlier listing$`, func(ctx context.Context, subject string) error {
		ref, err := w.earlierRef(subject)
		if err != nil {
			return err
		}
		panel, err := w.panel()
		if err != nil {
			return err
		}
		if _, err := panel.Get(ctx, ref); err != nil {
			return fmt.Errorf("opening %q (%s) was refused: %s", subject, ref, described(err))
		}
		return nil
	})
	step(sc, `^opening "([^"]+)" from the earlier listing is refused with "([^"]+)" naming the account "([^"]+)"$`, func(ctx context.Context, subject, code, id string) error {
		ref, err := w.earlierRef(subject)
		if err != nil {
			return err
		}
		panel, err := w.panel()
		if err != nil {
			return err
		}
		_, err = panel.Get(ctx, ref)
		if err == nil {
			return fmt.Errorf("%q (%s) still opens", subject, ref)
		}
		var got panelError
		if err := json.Unmarshal(wails.MarshalError(err), &got); err != nil {
			return fmt.Errorf("error payload: %w", err)
		}
		if got.Code != code || got.Params["account"] != id {
			return fmt.Errorf("refused with %+v, expected %s naming the account %q", got, code, id)
		}
		return nil
	})
	step(sc, `^the tool "([^"]+)", given the earlier reference of "([^"]+)", fails with "([^"]+)"$`, func(ctx context.Context, tool, subject, code string) error {
		return w.expectToolCode(ctx, tool, subject, code)
	})

	// The connection test.
	step(sc, `^the test reports the side "([^"]+)" as succeeded$`, func(side string) error {
		check, err := w.check(side)
		if err != nil {
			return err
		}
		if !check.OK || check.Error != nil {
			return fmt.Errorf("the side %q failed: %+v", side, check)
		}
		return nil
	})
	step(sc, `^the test reports the side "([^"]+)" as failed with "([^"]+)" naming the account "([^"]+)"$`, func(side, code, id string) error {
		check, err := w.check(side)
		if err != nil {
			return err
		}
		if check.OK || check.Error == nil || check.Error.Code != code || check.Error.Params["account"] != id {
			return fmt.Errorf("the side %q reports %+v, expected a failure %s naming %q", side, check, code, id)
		}
		return nil
	})
	step(sc, `^the SMTP server authenticated "([^"]+)" and received no MAIL FROM$`, func(username string) error {
		w.smtp.mu.Lock()
		defer w.smtp.mu.Unlock()
		if !slices.Contains(w.smtp.authed, username) {
			return fmt.Errorf("the SMTP server authenticated %q, not %q", w.smtp.authed, username)
		}
		if w.smtp.mailFrom != 0 || len(w.smtp.received) != 0 {
			return fmt.Errorf("the SMTP server received %d MAIL FROM and %d messages", w.smtp.mailFrom, len(w.smtp.received))
		}
		return nil
	})
}

// Scenery.

func (w *accountsWorld) switchOn() error {
	w.store = yamlconfig.New(filepath.Join(w.dir, "config.yaml"))
	if _, err := w.store.Load(context.Background()); err != nil {
		return fmt.Errorf("load config.yaml: %w", err)
	}
	s := w.store.Current()
	if s.Modules == nil {
		s.Modules = map[string]ports.ModuleConfig{}
	}
	s.Modules[email.ID] = ports.ModuleConfig{Enabled: true, Config: json.RawMessage(`{}`)}
	if err := w.store.Save(s); err != nil {
		return fmt.Errorf("save config.yaml: %w", err)
	}
	w.service = wails.NewSettingsService(w.store, w.keychain, nil, accountsCatalog{w})
	return nil
}

func (w *accountsWorld) startServers(table *godog.Table) error {
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	w.imap = &emailWorld{mem: imapmemserver.New(), secrets: fakeSecrets{}}
	if err := w.imap.start(implicitTLS); err != nil {
		return err
	}
	if w.smtp, err = startSMTPServer(); err != nil {
		return err
	}
	for _, r := range rows {
		user := imapmemserver.NewUser(r["username"], r["password"])
		if err := user.Create(emailInbox, nil); err != nil {
			return fmt.Errorf("inbox of %s: %w", r["username"], err)
		}
		w.imap.mem.AddUser(user)
		w.users[r["username"]] = user
		w.smtp.addUser(r["username"], r["password"])
	}
	return nil
}

// form is the account form as the user fills it: the server details of the
// fake servers, the username as the address, and the password typed.
func (w *accountsWorld) form(username, address, password string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"username": username,
		"password": password,
		"address":  address,
		"imap":     map[string]any{"host": "127.0.0.1", "port": w.imap.account.Port, "security": "tls"},
		"smtp":     map[string]any{"host": "127.0.0.1", "port": w.smtp.port, "security": "tls"},
	})
	return raw
}

// Actions.

// remember notes the configuration file and the keychain before an action.
func (w *accountsWorld) remember() {
	data, err := os.ReadFile(w.store.Path())
	if err != nil {
		data = nil
	}
	w.before.file = data
	w.before.keychain = w.keychain.snapshot()
}

func (w *accountsWorld) add(id, username, password string) {
	w.remember()
	_, w.err = settingsCall(w.service, "AddAccount",
		context.Background(), email.ID, id, email.KindIMAPSMTP, w.form(username, username, password))
}

func (w *accountsWorld) edit(id, address string) error {
	saved, err := w.savedAccounts()
	if err != nil {
		return err
	}
	acc, ok := saved[id]
	if !ok {
		return fmt.Errorf("no account %q to edit", id)
	}
	var cfg map[string]any
	if err := json.Unmarshal(acc.Config, &cfg); err != nil {
		return fmt.Errorf("account %q: %w", id, err)
	}
	cfg["address"] = address
	cfg["password"] = "" // the form sends the password field empty: keep the stored one
	raw, _ := json.Marshal(cfg)
	w.remember()
	_, w.err = settingsCall(w.service, "UpdateAccount", context.Background(), email.ID, id, json.RawMessage(raw))
	if w.err != nil {
		return fmt.Errorf("editing %q was refused: %s", id, described(w.err))
	}
	return nil
}

func (w *accountsWorld) remove(id string) {
	w.remember()
	_, w.err = settingsCall(w.service, "DeleteAccount", context.Background(), email.ID, id)
}

func (w *accountsWorld) test(id, username, password string) error {
	return w.testAccount(id, email.KindIMAPSMTP, w.form(username, username, password))
}

// testAccount runs the settings' connection test of an account of a kind,
// as typed in its form.
func (w *accountsWorld) testAccount(id, kind string, cfg json.RawMessage) error {
	w.remember()
	out, err := settingsCall(w.service, "TestAccount", context.Background(), email.ID, id, kind, cfg)
	if err != nil {
		return fmt.Errorf("the connection test was refused: %s", described(err))
	}
	if len(out) != 1 {
		return fmt.Errorf("TestAccount returned %d values besides its error, expected the test view", len(out))
	}
	raw, err := json.Marshal(out[0])
	if err != nil {
		return fmt.Errorf("the test view is not JSON: %w", err)
	}
	w.tested = raw
	return nil
}

// settingsCall calls a method of wails.SettingsService by name, its error
// last, if it returns anything. The account methods are E10-6's (AddAccount,
// UpdateAccount, DeleteAccount, TestAccount) and E10-7's (ConnectAccount,
// DiscardConnection): reaching them by name lets these steps compile before
// they exist, and fail on their absence. An argument whose
// type differs from the parameter's (config as json.RawMessage, map or any)
// goes through JSON, as Wails sends it.
func settingsCall(svc *wails.SettingsService, name string, args ...any) ([]any, error) {
	m := reflect.ValueOf(svc).MethodByName(name)
	if !m.IsValid() {
		return nil, fmt.Errorf("wails.SettingsService has no method %s", name)
	}
	t := m.Type()
	if t.NumIn() != len(args) || (t.NumOut() != 0 && t.Out(t.NumOut()-1) != reflect.TypeFor[error]()) {
		return nil, fmt.Errorf("wails.SettingsService.%s is %s, the scenarios call it with %d arguments and expect an error last", name, t, len(args))
	}
	in := make([]reflect.Value, len(args))
	for i, a := range args {
		v := reflect.ValueOf(a)
		if v.Type().AssignableTo(t.In(i)) {
			in[i] = v
			continue
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return nil, fmt.Errorf("%s argument %d: %w", name, i, err)
		}
		p := reflect.New(t.In(i))
		if err := json.Unmarshal(raw, p.Interface()); err != nil {
			return nil, fmt.Errorf("%s argument %d as %s: %w", name, i, t.In(i), err)
		}
		in[i] = p.Elem()
	}
	res := m.Call(in)
	if len(res) == 0 {
		return nil, nil
	}
	out := make([]any, 0, len(res)-1)
	for _, r := range res[:len(res)-1] {
		out = append(out, r.Interface())
	}
	if e, _ := res[len(res)-1].Interface().(error); e != nil {
		return out, e
	}
	return out, nil
}

// described is an error as the interface receives it, and its Go text: a
// missing method or an uncoded error crosses as "internal" alone.
func described(err error) string {
	return fmt.Sprintf("%s (%v)", wails.MarshalError(err), err)
}

// The configuration file, reread from disk.

func (w *accountsWorld) savedAccounts() (map[string]ports.AccountConfig, error) {
	s, err := yamlconfig.New(w.store.Path()).Load(context.Background())
	if err != nil {
		return nil, fmt.Errorf("reload config.yaml: %w", err)
	}
	return s.Modules[email.ID].Accounts, nil
}

func (w *accountsWorld) expectAccounts(ids []string, kind string) error {
	accounts, err := w.savedAccounts()
	if err != nil {
		return err
	}
	got := slices.Sorted(maps.Keys(accounts))
	if !slices.Equal(got, slices.Sorted(slices.Values(ids))) {
		return fmt.Errorf("config.yaml lists the email accounts %q, expected %q", got, ids)
	}
	for id, a := range accounts {
		if a.Kind != kind {
			return fmt.Errorf("the account %q is of kind %q, expected %q", id, a.Kind, kind)
		}
	}
	return nil
}

func (w *accountsWorld) expectAddress(id, address, kind string) error {
	accounts, err := w.savedAccounts()
	if err != nil {
		return err
	}
	a, ok := accounts[id]
	if !ok {
		return fmt.Errorf("config.yaml has no account %q", id)
	}
	var cfg struct {
		Address string `json:"address"`
	}
	if err := json.Unmarshal(a.Config, &cfg); err != nil {
		return fmt.Errorf("account %q: %w", id, err)
	}
	if cfg.Address != address || a.Kind != kind {
		return fmt.Errorf("the account %q has the address %q and the kind %q, expected %q and %q", id, cfg.Address, a.Kind, address, kind)
	}
	return nil
}

func (w *accountsWorld) expectUnchanged() error {
	data, err := os.ReadFile(w.store.Path())
	if err != nil {
		data = nil
	}
	if !bytes.Equal(data, w.before.file) {
		return fmt.Errorf("config.yaml changed:\nbefore:\n%s\nafter:\n%s", w.before.file, data)
	}
	if now := w.keychain.snapshot(); !maps.Equal(now, w.before.keychain) {
		return fmt.Errorf("the keychain changed: %d entries before, %d after", len(w.before.keychain), len(now))
	}
	return nil
}

func (w *accountsWorld) refusal(code string) (*errcode.Error, error) {
	if w.err == nil {
		return nil, errors.New("the settings accepted the account")
	}
	got := wails.Classify(w.err)
	if got == nil || string(got.Code) != code {
		return nil, fmt.Errorf("refused with %s, expected %s", wails.MarshalError(w.err), code)
	}
	return got, nil
}

// The inbox and the tools, built on the current settings.

// deps are the email module's dependencies; the gmail kind is wired when
// the scenario set Google up (E10-7), the outlook kind when it set
// Microsoft up (E10-8), the apple_mail or outlook_classic kind when it set
// Apple Mail (E10-9) or classic Outlook (E10-12) up.
func (w *accountsWorld) deps() (email.Deps, error) {
	d := email.Deps{
		Settings: w.store.Current,
		Open: map[string]func(email.Account) (email.Mailbox, error){
			email.KindIMAPSMTP: func(acc email.Account) (email.Mailbox, error) {
				tc, err := testCertificate()
				if err != nil {
					return nil, err
				}
				mb, err := imapadapter.New(acc, w.keychain, imapadapter.WithRootCAs(tc.cert.Leaf))
				if err != nil {
					return nil, fmt.Errorf("new IMAP mailbox: %w", err)
				}
				return mb, nil
			},
		},
	}
	if g := w.google(); g.started() {
		client, err := g.apiClient()
		if err != nil {
			return d, err
		}
		kleia, secret := g.kleiaClient()
		if d, err = withGmail(d, gmailRig{
			authURL: g.authURL(), tokenURL: g.tokenURL(), apiBase: g.apiBase(), client: client,
			store: w.keychain, open: g.open, cache: &w.cache,
			builtinClient: kleia, builtinSecret: secret,
		}); err != nil {
			return d, err
		}
	}
	if ms := w.microsoft(); ms.started() {
		client, err := ms.graphClient()
		if err != nil {
			return d, err
		}
		if d, err = withOutlook(d, outlookRig{
			loginBase: ms.loginBase(), graphBase: ms.graphBase(), client: client,
			store: w.keychain, open: ms.open, cache: &w.cache,
		}); err != nil {
			return d, err
		}
	}
	if m := w.mail(); m.started() {
		return withMailApp(d, mailAppRig{mail: m, kind: m.installedKind(), installed: m.isInstalled})
	}
	return d, nil
}

func (w *accountsWorld) panel() (*wails.EmailService, error) {
	d, err := w.deps()
	if err != nil {
		return nil, err
	}
	return wails.NewEmailService(email.NewInbox(d)), nil
}

func (w *accountsWorld) openInbox(ctx context.Context) (panelPage, error) {
	panel, err := w.panel()
	if err != nil {
		return panelPage{}, err
	}
	out, err := panel.List(ctx, inboxPanelLimit)
	if err != nil {
		return panelPage{}, fmt.Errorf("the inbox was refused: %s", described(err))
	}
	var page panelPage
	if err := throughJSON(out, &page); err != nil {
		return panelPage{}, err
	}
	return page, nil
}

// listedNow opens the inbox and returns the reference of the message.
func (w *accountsWorld) listedNow(ctx context.Context, subject, id string) (string, error) {
	page, err := w.openInbox(ctx)
	if err != nil {
		return "", err
	}
	if len(page.Errors) != 0 {
		return "", fmt.Errorf("accounts failed: %+v", page.Errors)
	}
	for _, m := range page.Messages {
		if m.Subject == subject && m.Account == id {
			return m.ID, nil
		}
	}
	return "", fmt.Errorf("the inbox lists no %q from %q: %+v", subject, id, page.Messages)
}

func (w *accountsWorld) earlierRef(subject string) (string, error) {
	if w.earlier == nil {
		return "", errors.New("the user did not open the inbox before")
	}
	for _, m := range w.earlier.Messages {
		if m.Subject == subject {
			return m.ID, nil
		}
	}
	return "", fmt.Errorf("the earlier listing holds no %q: %+v", subject, w.earlier.Messages)
}

func (w *accountsWorld) expectToolCode(ctx context.Context, tool, subject, code string) error {
	ref, err := w.earlierRef(subject)
	if err != nil {
		return err
	}
	d, err := w.deps()
	if err != nil {
		return err
	}
	for _, h := range email.Tools(d) {
		if h.Spec().Name != tool {
			continue
		}
		args, _ := json.Marshal(map[string]string{"id": ref})
		_, err := h.Run(ctx, args)
		if err == nil {
			return fmt.Errorf("%s still reads %q (%s)", tool, subject, ref)
		}
		account, _, _ := strings.Cut(ref, ":")
		account, _, _ = strings.Cut(account, ".")
		got := ""
		if coded := email.ErrorCode(account, err); coded != nil {
			got = string(coded.Code)
		}
		if got != code {
			return fmt.Errorf("%s failed with %w (code %q), expected %s", tool, err, got, code)
		}
		return nil
	}
	return fmt.Errorf("the email module has no tool %q", tool)
}

// The connection test, as the frontend reads it.

type accountCheckView struct {
	Side  string      `json:"side"`
	OK    bool        `json:"ok"`
	Error *panelError `json:"error"`
}

func (w *accountsWorld) check(side string) (accountCheckView, error) {
	if w.tested == nil {
		return accountCheckView{}, errors.New("no connection test was run")
	}
	var view struct {
		Checks []accountCheckView `json:"checks"`
	}
	if err := json.Unmarshal(w.tested, &view); err != nil {
		return accountCheckView{}, fmt.Errorf("the test view %s: %w", w.tested, err)
	}
	var found []accountCheckView
	for _, c := range view.Checks {
		if c.Side == side {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		return accountCheckView{}, fmt.Errorf("%d results for the side %q in %s, expected one", len(found), side, w.tested)
	}
	return found[0], nil
}
