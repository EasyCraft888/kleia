package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/google"
	"github.com/easycraft/kleia/internal/modules/calendar/graph"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of Settings › Calendar (E29-2, ADR 0080): wails.CalendarService
// on wails.SettingsService, as the section calls them, on the real
// yamlconfig store of a temporary config.yaml and an in-memory keychain.
// The calendar module is wired as cmd/assistant wires it (calendarSeam),
// on Google and Microsoft faked on loopback (calendar_fake_test.go). The
// email accounts are written to the settings as a sign-in saved them, with
// a refresh token of the mail scopes in the keychain.

// calendarWorld is one calendar scenario.
type calendarWorld struct {
	dir      string
	store    *yamlconfig.Store
	keychain *accountKeychain
	fake     *calendarFake
	tokens   *oauth.Cache
	deps     calendar.Deps
	settings *wails.SettingsService
	service  *wails.CalendarService

	// before is the email settings and the keychain's email secrets, as the
	// background left them.
	before struct {
		mail    json.RawMessage
		secrets map[ports.SecretRef]string
	}
	err    error                       // what turning the calendar on or off was refused with
	views  []wails.CalendarAccountView // Settings › Calendar as last opened
	events []calendar.Event            // the events Kleia listed
	dav    davState                    // CalDAV and .ics (E29-4)
	people contactsState               // Settings › Contacts (E28-2)
}

// calendarSeam wires the calendar module as cmd/assistant's calendarDeps
// does, on the fake: the same scopes and parameters, only the endpoints
// and the adapters' base URLs are the fake's.
func (w *calendarWorld) calendarSeam() calendar.Deps {
	googleAuth := oauth.Google(oauth.Client{ID: kleiaGoogleClient[0], Secret: kleiaGoogleClient[1]}, google.Scopes...)
	googleAuth.AuthURL, googleAuth.TokenURL = w.fake.googleAuthURL(), w.fake.googleTokenURL()
	microsoft := func(tenant string) oauth.Provider {
		p := oauth.Microsoft(tenant, graph.Scopes...)
		p.AuthURL = w.fake.loginBase() + strings.TrimPrefix(p.AuthURL, oauth.MicrosoftLogin)
		p.TokenURL = w.fake.loginBase() + strings.TrimPrefix(p.TokenURL, oauth.MicrosoftLogin)
		return p
	}
	googleOpts := []google.Option{google.WithBaseURL(w.fake.googleAPI())}
	graphOpts := []graph.Option{graph.WithBaseURL(w.fake.graphAPI())}
	source := func(p oauth.Provider, acc calendar.Account) (*oauth.Source, error) {
		if acc.OAuth == nil {
			return nil, calendar.ErrInvalidAccount
		}
		src, err := w.tokens.Source(p, oauth.Account{ClientID: acc.OAuth.ClientID, RefreshToken: acc.OAuth.RefreshToken}, w.keychain)
		return src, calendar.FromOAuth(err)
	}
	return calendar.Deps{
		Settings: w.store.Current,
		Open: map[string]func(calendar.Account) (calendar.Calendar, error){
			calendar.KindGoogle: func(acc calendar.Account) (calendar.Calendar, error) {
				src, err := source(googleAuth, acc)
				if err != nil {
					return nil, err
				}
				return google.New(acc, src, googleOpts...)
			},
			calendar.KindMicrosoft: func(acc calendar.Account) (calendar.Calendar, error) {
				src, err := source(microsoft(acc.OAuth.Tenant), acc)
				if err != nil {
					return nil, err
				}
				return graph.New(acc, src, graphOpts...)
			},
		},
		Connect: map[string]calendar.ConnectFunc{
			calendar.KindGoogle:    google.Connect(googleAuth, w.fake.open, googleOpts...),
			calendar.KindMicrosoft: graph.Connect(microsoft, w.fake.open, graphOpts...),
		},
		// As cmd/assistant's calendarCandidates: the gmail and outlook
		// accounts of the email settings.
		Connected: func() []calendar.Identity {
			var out []calendar.Identity
			for _, a := range email.OAuthAccounts(w.store.Current()) {
				kind := calendar.KindGoogle
				if a.Kind == email.KindOutlook {
					kind = calendar.KindMicrosoft
				}
				out = append(out, calendar.Identity{MailAccount: a.ID, Kind: kind, Address: a.Address, ClientID: a.ClientID, Tenant: a.Tenant})
			}
			return out
		},
		Now:  func() time.Time { return referenceDate },
		Zone: func() *time.Location { return time.UTC },
	}
}

// calendarCatalog is the catalogue of the settings: the email and the
// calendar modules, the calendar's connect step.
type calendarCatalog struct{ w *calendarWorld }

func (calendarCatalog) Manifests() []module.Manifest {
	return []module.Manifest{email.Module{}.Manifest(), calendar.Module{}.Manifest(), contacts.Module{}.Manifest()}
}

func (c calendarCatalog) Connector(moduleID string) module.AccountConnector {
	switch moduleID {
	case calendar.ID:
		return calendar.NewAccountConnector(c.w.deps)
	case contacts.ID:
		return contacts.NewAccountConnector(c.w.people.deps)
	}
	return nil
}

func (w *calendarWorld) start() error {
	if w.store != nil {
		return nil
	}
	w.fake = newCalendarFake()
	w.store = yamlconfig.New(filepath.Join(w.dir, "config.yaml"))
	if _, err := w.store.Load(context.Background()); err != nil {
		return fmt.Errorf("load config.yaml: %w", err)
	}
	w.tokens = oauth.NewCache()
	w.deps = w.withDAV(w.calendarSeam())
	w.settings = wails.NewSettingsService(w.store, w.keychain, nil, calendarCatalog{w})
	w.service = wails.NewCalendarService(w.settings, w.deps.Connected, calendar.NewAgenda(w.deps))
	w.startContacts()
	return nil
}

// connectMail writes an email account as its sign-in saved it, with a
// refresh token of the mail scopes in the keychain, and remembers the
// email settings as they now are.
func (w *calendarWorld) connectMail(id, kind, provider string, cfg map[string]string, scopes []string) error {
	if err := w.start(); err != nil {
		return err
	}
	s := w.store.Current()
	if s.Modules == nil {
		s.Modules = map[string]ports.ModuleConfig{}
	}
	m := s.Modules[email.ID]
	m.Enabled = true
	if m.Accounts == nil {
		m.Accounts = map[string]ports.AccountConfig{}
	}
	raw, _ := json.Marshal(cfg)
	m.Accounts[id] = ports.AccountConfig{Kind: kind, Stamp: "00112233445566" + fmt.Sprintf("%02x", len(m.Accounts)), Config: raw}
	s.Modules[email.ID] = m
	if err := w.store.Save(s); err != nil {
		return fmt.Errorf("save config.yaml: %w", err)
	}
	client := kleiaGoogleClient[0]
	if provider == providerMicrosoft {
		client = cfg["clientId"]
	}
	refresh := w.fake.signedIn(provider, client, cfg["address"], scopes)
	if err := w.keychain.Set(context.Background(), module.AccountSecretRef(email.ID, id, "refreshtoken"), refresh); err != nil {
		return err
	}
	return w.remember()
}

// remember keeps the email settings and secrets, as they are now.
func (w *calendarWorld) remember() error {
	mail, err := w.savedMail()
	if err != nil {
		return err
	}
	w.before.mail = mail
	w.before.secrets = w.mailSecrets()
	return nil
}

// savedMail is the email module's settings, reread from config.yaml.
func (w *calendarWorld) savedMail() (json.RawMessage, error) {
	s, err := yamlconfig.New(w.store.Path()).Load(context.Background())
	if err != nil {
		return nil, fmt.Errorf("reload config.yaml: %w", err)
	}
	return json.Marshal(s.Modules[email.ID])
}

// savedCalendar is the calendar module's accounts, reread from config.yaml.
func (w *calendarWorld) savedCalendar() (map[string]ports.AccountConfig, error) {
	s, err := yamlconfig.New(w.store.Path()).Load(context.Background())
	if err != nil {
		return nil, fmt.Errorf("reload config.yaml: %w", err)
	}
	return s.Modules[calendar.ID].Accounts, nil
}

func (w *calendarWorld) mailSecrets() map[ports.SecretRef]string {
	out := map[ports.SecretRef]string{}
	for ref, v := range w.keychain.snapshot() {
		if strings.HasPrefix(string(ref), "module/email/") {
			out[ref] = v
		}
	}
	return out
}

func (w *calendarWorld) turnOn(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), signInTimeout)
	defer cancel()
	w.err = w.service.TurnOn(ctx, id)
}

func (w *calendarWorld) view(id string) (wails.CalendarAccountView, error) {
	w.views = w.service.Accounts(context.Background())
	for _, v := range w.views {
		if v.MailAccount == id {
			return v, nil
		}
	}
	return wails.CalendarAccountView{}, fmt.Errorf("Settings › Calendar does not list %q: %+v", id, w.views)
}

func initCalendar(sc *godog.ScenarioContext) {
	var w *calendarWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		dir, err := os.MkdirTemp("", "kleia-calendar")
		w = &calendarWorld{dir: dir, keychain: &accountKeychain{values: map[ports.SecretRef]string{}}}
		return ctx, err
	})
	initCalendarDAV(sc, func() *calendarWorld { return w })
	initContacts(sc, func() *calendarWorld { return w })
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.dav.server != nil {
			w.dav.server.Close()
		}
		w.fake.close()
		_ = os.RemoveAll(w.dir)
		return ctx, nil
	})

	// Scenery.
	step(sc, `^Google and Microsoft, faked on loopback, know the Google account "([^"]+)" and the Microsoft account "([^"]+)"$`,
		func(googleUser, microsoftUser string) error {
			if err := w.start(); err != nil {
				return err
			}
			w.fake.set(func() { w.fake.googleUser, w.fake.microsoftUser = googleUser, microsoftUser })
			return nil
		})
	step(sc, `^the email settings hold the connected Gmail account "([^"]+)" of "([^"]+)"$`, func(id, address string) error {
		return w.connectMail(id, email.KindGmail, providerGoogle, map[string]string{"address": address},
			[]string{"https://www.googleapis.com/auth/gmail.readonly", "https://www.googleapis.com/auth/gmail.send"})
	})
	step(sc, `^the email settings hold the connected Outlook account "([^"]+)" of "([^"]+)" on the app "([^"]+)" of the tenant "([^"]+)"$`,
		func(id, address, app, tenant string) error {
			return w.connectMail(id, email.KindOutlook, providerMicrosoft,
				map[string]string{"address": address, "clientId": app, "tenant": tenant},
				[]string{"offline_access", "User.Read", "Mail.Read", "Mail.Send"})
		})
	step(sc, `^the user signs in to (Google|Microsoft) as "([^"]+)"$`, func(provider, user string) {
		w.fake.set(func() {
			if provider == providerGoogle {
				w.fake.googleUser = user
			} else {
				w.fake.microsoftUser = user
			}
		})
	})
	step(sc, `^the user unticks the calendar in Google's consent page$`, func() {
		w.fake.set(func() { w.fake.granted[providerGoogle] = []string{scopeCalendarList} })
	})
	step(sc, `^the Outlook app was not given the Calendar permission$`, func() {
		w.fake.set(func() { w.fake.granted[providerMicrosoft] = []string{"offline_access", "User.Read"} })
	})
	step(sc, `^the user refuses the access in the consent page$`, func() { w.fake.set(func() { w.fake.deny = true }) })
	step(sc, `^the configuration file holds a calendar account "([^"]+)" of kind "([^"]+)"$`, func(id, kind string) error {
		s := w.store.Current()
		s.Modules[calendar.ID] = ports.ModuleConfig{Accounts: map[string]ports.AccountConfig{id: {Kind: kind, Config: json.RawMessage(`{}`)}}}
		return w.store.Save(s)
	})
	step(sc, `^the (Google|Microsoft) calendar of "([^"]+)" holds the event "([^"]+)" on (\d{4}-\d\d-\d\d) from (\d\d:\d\d) to (\d\d:\d\d) UTC$`,
		func(_, user, title, day, from, to string) error {
			start, err := time.Parse("2006-01-02 15:04", day+" "+from)
			if err != nil {
				return err
			}
			end, err := time.Parse("2006-01-02 15:04", day+" "+to)
			if err != nil {
				return err
			}
			w.fake.set(func() { w.fake.events[user] = append(w.fake.events[user], calendarEvent{title, start, end}) })
			return nil
		})

	// Actions.
	step(sc, `^the user turns on, in Settings › Calendar, the calendar of "([^"]+)"$`, func(id string) { w.turnOn(id) })
	step(sc, `^the user turned on, in Settings › Calendar, the calendar of "([^"]+)"$`, func(id string) error {
		w.turnOn(id)
		if w.err != nil {
			return fmt.Errorf("turning the calendar of %q on was refused: %s", id, described(w.err))
		}
		return nil
	})
	step(sc, `^the user turns off, in Settings › Calendar, the calendar of "([^"]+)"$`, func(id string) {
		w.err = w.service.TurnOff(context.Background(), id)
	})
	step(sc, `^the user opens Settings › Calendar$`, func() { w.views = w.service.Accounts(context.Background()) })
	step(sc, `^Kleia lists the events of the calendar "([^"]+)" from (\d{4}-\d\d-\d\d) to (\d{4}-\d\d-\d\d)$`, func(id, from, to string) error {
		start, err := time.Parse("2006-01-02", from)
		if err != nil {
			return err
		}
		end, err := time.Parse("2006-01-02", to)
		if err != nil {
			return err
		}
		for _, acc := range calendar.Accounts(w.store.Current()) {
			if acc.ID != id {
				continue
			}
			cal, err := w.deps.Open[acc.Kind](acc)
			if err != nil {
				return fmt.Errorf("open the calendar %q: %w", id, err)
			}
			w.events, err = cal.Events(context.Background(), calendar.Query{From: start, To: end})
			if err != nil {
				return fmt.Errorf("list the events of %q: %w", id, err)
			}
			return nil
		}
		return fmt.Errorf("no enabled calendar account %q", id)
	})

	// Settings › Calendar.
	step(sc, `^the calendar of "([^"]+)" is (on|off) in Settings › Calendar$`, func(id, state string) error {
		v, err := w.view(id)
		if err != nil {
			return err
		}
		if v.On != (state == "on") || v.Error != nil {
			return fmt.Errorf("Settings › Calendar shows %+v, expected %s", v, state)
		}
		return nil
	})
	step(sc, `^the calendar of "([^"]+)" is off in Settings › Calendar with the code "([^"]+)"$`, func(id, code string) error {
		v, err := w.view(id)
		if err != nil {
			return err
		}
		if v.On || v.Error == nil || string(v.Error.Code) != code || v.Error.Params["account"] != id {
			return fmt.Errorf("Settings › Calendar shows %+v, expected off with %s", v, code)
		}
		return nil
	})
	step(sc, `^Settings › Calendar lists the calendars:$`, func(table *godog.Table) error {
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		if len(rows) != len(w.views) {
			return fmt.Errorf("Settings › Calendar lists %+v", w.views)
		}
		for i, r := range rows {
			v := w.views[i]
			if v.MailAccount != r["account"] || v.Address != r["address"] || v.Kind != r["kind"] || v.On != (r["on"] == "on") {
				return fmt.Errorf("row %d: %+v, expected %v", i, v, r)
			}
		}
		return nil
	})
	step(sc, `^turning the calendar on is refused with the code "([^"]+)" naming the account "([^"]+)"$`, func(code, id string) error {
		coded, ok := errcode.As(w.err)
		if !ok || string(coded.Code) != code || coded.Params["account"] != id {
			return fmt.Errorf("refused with %s, expected %s naming %q", described(w.err), code, id)
		}
		return nil
	})

	// The browser.
	step(sc, `^the browser was opened once, on Google's consent page for Kleia's client, asking only "([^"]+)" and "([^"]+)" for the login hint "([^"]+)"$`,
		func(a, b, hint string) error {
			return w.expectConsent(providerGoogle, "/o/oauth2/v2/auth", kleiaGoogleClient[0], []string{
				"https://www.googleapis.com/auth/" + a, "https://www.googleapis.com/auth/" + b,
			}, hint)
		})
	step(sc, `^the browser was opened once, on Microsoft's consent page of the tenant "([^"]+)" for the app "([^"]+)", asking only "([^"]+)", "([^"]+)" and "([^"]+)" for the login hint "([^"]+)"$`,
		func(tenant, app, a, b, c, hint string) error {
			return w.expectConsent(providerMicrosoft, "/"+tenant+"/oauth2/v2.0/authorize", app, []string{a, b, c}, hint)
		})
	step(sc, `^the browser was never opened$`, func() error {
		if seen := w.fake.seenConsents(); len(seen) != 0 {
			return fmt.Errorf("the browser was opened on %+v", seen)
		}
		return nil
	})

	// The configuration file and the keychain.
	step(sc, `^the configuration file holds the calendar account "([^"]+)" of kind "([^"]+)" for "([^"]+)", and no secret$`,
		func(id, kind, address string) error {
			return w.expectCalendarAccount(id, kind, map[string]string{"mailAccount": id, "address": address})
		})
	step(sc, `^the configuration file holds the calendar account "([^"]+)" of kind "([^"]+)" for "([^"]+)" on the app "([^"]+)" of the tenant "([^"]+)", and no secret$`,
		func(id, kind, address, app, tenant string) error {
			return w.expectCalendarAccount(id, kind, map[string]string{"mailAccount": id, "address": address, "clientId": app, "tenant": tenant})
		})
	step(sc, `^the configuration file holds no calendar account$`, func() error {
		accounts, err := w.savedCalendar()
		if err != nil {
			return err
		}
		if len(accounts) != 0 {
			return fmt.Errorf("config.yaml holds the calendar accounts %v", slices.Collect(maps.Keys(accounts)))
		}
		return nil
	})
	step(sc, `^the system keychain holds the calendar's own refresh token for "([^"]+)" under "([^"]+)"$`, func(user, ref string) error {
		got, ok := w.keychain.snapshot()[ports.SecretRef(ref)]
		if !ok {
			return fmt.Errorf("the keychain holds nothing under %s", ref)
		}
		grant, known := w.fake.grantOf(got)
		if !known || grant.user != user {
			return fmt.Errorf("the keychain holds under %s a token of %+v, not a grant of %q", ref, grant, user)
		}
		for _, s := range grant.scopes {
			if strings.Contains(strings.ToLower(s), "mail") {
				return fmt.Errorf("the calendar's grant holds the mail scope %s: %v", s, grant.scopes)
			}
		}
		for _, mail := range w.mailSecrets() {
			if mail == got {
				return errors.New("the calendar holds the mail's refresh token")
			}
		}
		return nil
	})
	step(sc, `^the configuration file and the system keychain hold nothing of the calendar$`, func() error {
		accounts, err := w.savedCalendar()
		if err != nil {
			return err
		}
		if len(accounts) != 0 {
			return fmt.Errorf("config.yaml holds the calendar accounts %v", slices.Collect(maps.Keys(accounts)))
		}
		for ref := range w.keychain.snapshot() {
			if strings.HasPrefix(string(ref), "module/calendar/") {
				return fmt.Errorf("the keychain holds %s", ref)
			}
		}
		return nil
	})
	step(sc, `^the email account "([^"]+)" and its refresh token are as they were before$`, func(id string) error {
		mail, err := w.savedMail()
		if err != nil {
			return err
		}
		if string(mail) != string(w.before.mail) {
			return fmt.Errorf("the email settings changed:\n%s\nwere\n%s", mail, w.before.mail)
		}
		ref := module.AccountSecretRef(email.ID, id, "refreshtoken")
		if got := w.mailSecrets(); !maps.Equal(got, w.before.secrets) || got[ref] == "" {
			return fmt.Errorf("the email secrets changed: %v, were %v", got, w.before.secrets)
		}
		return w.fake.browserErrors()
	})

	// The events.
	step(sc, `^the events listed are "([^"]+)"$`, func(titles string) error {
		var got []string
		for _, e := range w.events {
			got = append(got, e.Title)
		}
		return sameValue("events", strings.Join(got, ", "), titles)
	})
	step(sc, `^the (Google|Microsoft) calendar API was only called with access tokens of the calendar's own refresh token$`, func(provider string) error {
		w.fake.mu.Lock()
		used := slices.Clone(w.fake.used[provider])
		w.fake.mu.Unlock()
		var own []string
		for ref, v := range w.keychain.snapshot() {
			if strings.HasPrefix(string(ref), "module/calendar/") {
				own = append(own, v)
			}
		}
		if len(used) == 0 {
			return fmt.Errorf("the %s API was never called", provider)
		}
		for _, r := range used {
			if !slices.Contains(own, r) {
				return fmt.Errorf("the %s API was called with a token of another refresh token", provider)
			}
		}
		return nil
	})
}

// expectConsent checks the one consent page the browser opened.
func (w *calendarWorld) expectConsent(provider, path, client string, scopes []string, hint string) error {
	seen := w.fake.seenConsents()
	if len(seen) != 1 {
		return fmt.Errorf("the browser opened %d consent pages: %+v", len(seen), seen)
	}
	c := seen[0]
	q := c.query
	switch {
	case c.provider != provider || c.path != path:
		return fmt.Errorf("the browser opened %s %s, expected %s %s", c.provider, c.path, provider, path)
	case q.Get("client_id") != client:
		return fmt.Errorf("the consent page names the client %q, expected %q", q.Get("client_id"), client)
	case q.Get("scope") != strings.Join(scopes, " "):
		return fmt.Errorf("the consent page asks %q, expected only %q", q.Get("scope"), strings.Join(scopes, " "))
	case q.Get("login_hint") != hint:
		return fmt.Errorf("the consent page hints %q, expected %q", q.Get("login_hint"), hint)
	case q.Get("include_granted_scopes") != "":
		return errors.New("the consent page asks to include the scopes granted before")
	}
	return w.fake.browserErrors()
}

// expectCalendarAccount checks a calendar account of config.yaml: its kind,
// a stamp, its configuration exactly, and no secret.
func (w *calendarWorld) expectCalendarAccount(id, kind string, want map[string]string) error {
	return w.expectModuleAccount(calendar.ID, id, kind, want)
}

// reloadSettings is config.yaml, reread.
func reloadSettings(path string) (ports.Settings, error) {
	s, err := yamlconfig.New(path).Load(context.Background())
	if err != nil {
		return ports.Settings{}, fmt.Errorf("reload config.yaml: %w", err)
	}
	return s, nil
}

// expectModuleAccount checks an account of a module in config.yaml: its
// kind, a stamp, its configuration exactly, and no secret.
func (w *calendarWorld) expectModuleAccount(moduleID, id, kind string, want map[string]string) error {
	s, err := reloadSettings(w.store.Path())
	if err != nil {
		return err
	}
	acc, ok := s.Modules[moduleID].Accounts[id]
	if !ok {
		return fmt.Errorf("config.yaml holds no %s account %q", moduleID, id)
	}
	var got map[string]string
	if err := json.Unmarshal(acc.Config, &got); err != nil {
		return fmt.Errorf("the account's config %s: %w", acc.Config, err)
	}
	if acc.Kind != kind || acc.Stamp == "" || !maps.Equal(got, want) {
		return fmt.Errorf("config.yaml holds %s %q (stamp %q) %v, expected %s %v", id, acc.Kind, acc.Stamp, got, kind, want)
	}
	data, err := os.ReadFile(w.store.Path())
	if err != nil {
		return fmt.Errorf("read config.yaml: %w", err)
	}
	for _, v := range w.keychain.snapshot() {
		if strings.Contains(string(data), v) {
			return errors.New("config.yaml holds a secret of the keychain")
		}
	}
	return nil
}
