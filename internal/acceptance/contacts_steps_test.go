package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/google"
	"github.com/easycraft/kleia/internal/modules/contacts/graph"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/oauth/restapi"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of Settings › Contacts (E28-2, ADR 0081): wails.ContactsService on
// wails.SettingsService, as the section calls them, in the world of the
// calendar scenarios (calendar_steps_test.go): the same config.yaml, the
// same keychain, the same Google and Microsoft faked on loopback, and the
// same email accounts. The contacts module is wired as cmd/assistant wires
// it (contactsSeam).

// contactsState is the contacts part of a calendar world.
type contactsState struct {
	deps    contacts.Deps
	service *wails.ContactsService
	err     error                       // what turning the contacts on or off was refused with
	views   []wails.ContactsAccountView // Settings › Contacts as last opened
	listed  []contacts.Contact          // the contacts Kleia listed
	dav     contactsDAVState            // CardDAV and .vcf (E28-4)
}

// contactsSeam wires the contacts module as cmd/assistant's contactsDeps
// does, on the fake: the same scopes and parameters, only the endpoints
// and the adapters' base URLs are the fake's.
func (w *calendarWorld) contactsSeam() contacts.Deps {
	googleAuth := oauth.Google(oauth.Client{ID: kleiaGoogleClient[0], Secret: kleiaGoogleClient[1]}, google.Scopes...)
	googleAuth.AuthURL, googleAuth.TokenURL = w.fake.googleAuthURL(), w.fake.googleTokenURL()
	microsoft := func(tenant string) oauth.Provider {
		p := oauth.Microsoft(tenant, graph.Scopes...)
		p.AuthURL = w.fake.loginBase() + strings.TrimPrefix(p.AuthURL, oauth.MicrosoftLogin)
		p.TokenURL = w.fake.loginBase() + strings.TrimPrefix(p.TokenURL, oauth.MicrosoftLogin)
		return p
	}
	googleOpts := []google.Option{google.WithBaseURL(w.fake.peopleAPI()), google.WithUserInfoURL(w.fake.userInfo())}
	graphOpts := []graph.Option{graph.WithBaseURL(w.fake.graphAPI())}
	source := func(p oauth.Provider, acc contacts.Account) (restapi.Tokens, error) {
		if acc.OAuth == nil {
			return nil, contacts.ErrInvalidAccount
		}
		src, err := w.tokens.Source(p, oauth.Account{ClientID: acc.OAuth.ClientID, RefreshToken: acc.OAuth.RefreshToken}, w.keychain)
		if err != nil {
			return nil, contacts.FromOAuth(err)
		}
		return src, nil
	}
	return contacts.Deps{
		Settings: w.store.Current,
		Open: map[string]func(contacts.Account) (contacts.ContactBook, error){
			contacts.KindGoogle: func(acc contacts.Account) (contacts.ContactBook, error) {
				src, err := source(googleAuth, acc)
				if err != nil {
					return nil, err
				}
				return google.New(acc, src, googleOpts...)
			},
			contacts.KindMicrosoft: func(acc contacts.Account) (contacts.ContactBook, error) {
				src, err := source(microsoft(acc.OAuth.Tenant), acc)
				if err != nil {
					return nil, err
				}
				return graph.New(acc, src, graphOpts...)
			},
		},
		Connect: map[string]contacts.ConnectFunc{
			contacts.KindGoogle:    google.Connect(googleAuth, w.fake.open, googleOpts...),
			contacts.KindMicrosoft: graph.Connect(microsoft, w.fake.open, graphOpts...),
		},
		// As cmd/assistant's contactsCandidates: the gmail and outlook
		// accounts of the email settings.
		Connected: func() []contacts.Identity {
			var out []contacts.Identity
			for _, a := range email.OAuthAccounts(w.store.Current()) {
				kind := contacts.KindGoogle
				if a.Kind == email.KindOutlook {
					kind = contacts.KindMicrosoft
				}
				out = append(out, contacts.Identity{MailAccount: a.ID, Kind: kind, Address: a.Address, ClientID: a.ClientID, Tenant: a.Tenant})
			}
			return out
		},
	}
}

// startContacts wires the contacts module and Settings › Contacts, once
// the calendar world has started.
func (w *calendarWorld) startContacts() {
	w.people.deps = w.withCardDAV(w.contactsSeam())
	w.people.service = wails.NewContactsService(w.settings, w.people.deps.Connected, contacts.NewDirectory(w.people.deps))
}

func (w *calendarWorld) turnContactsOn(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), signInTimeout)
	defer cancel()
	w.people.err = w.people.service.TurnOn(ctx, id)
}

func (w *calendarWorld) contactsView(id string) (wails.ContactsAccountView, error) {
	w.people.views = w.people.service.Accounts(context.Background())
	for _, v := range w.people.views {
		if v.MailAccount == id {
			return v, nil
		}
	}
	return wails.ContactsAccountView{}, fmt.Errorf("Settings › Contacts does not list %q: %+v", id, w.people.views)
}

// savedContacts is the contacts module's accounts, reread from config.yaml.
func (w *calendarWorld) savedContacts() (map[string]ports.AccountConfig, error) {
	s, err := reloadSettings(w.store.Path())
	if err != nil {
		return nil, err
	}
	return s.Modules[contacts.ID].Accounts, nil
}

func (w *calendarWorld) contactsSecrets() []string {
	var out []string
	for ref, v := range w.keychain.snapshot() {
		if strings.HasPrefix(string(ref), "module/contacts/") {
			out = append(out, v)
		}
	}
	return out
}

func initContacts(sc *godog.ScenarioContext, world func() *calendarWorld) {
	initContactsDAV(sc, world)
	// Scenery.
	step(sc, `^the user unticks the contacts in Google's consent page$`, func() {
		w := world()
		w.fake.set(func() { w.fake.granted[providerGoogle] = []string{scopeUserInfoEmail} })
	})
	step(sc, `^the Outlook app was not given the Contacts permission$`, func() {
		w := world()
		w.fake.set(func() { w.fake.granted[providerMicrosoft] = []string{"offline_access", "User.Read"} })
	})
	step(sc, `^the configuration file holds a contacts account "([^"]+)" of kind "([^"]+)"$`, func(id, kind string) error {
		w := world()
		s := w.store.Current()
		s.Modules[contacts.ID] = ports.ModuleConfig{Accounts: map[string]ports.AccountConfig{id: {Kind: kind, Config: []byte(`{}`)}}}
		return w.store.Save(s)
	})
	step(sc, `^the (Google|Microsoft) contacts of "([^"]+)" hold "([^"]+)" and "([^"]+)"$`, func(_, user, a, b string) {
		w := world()
		w.fake.set(func() { w.fake.people[user] = append(w.fake.people[user], a, b) })
	})

	// Actions.
	step(sc, `^the user turns on, in Settings › Contacts, the contacts of "([^"]+)"$`, func(id string) { world().turnContactsOn(id) })
	step(sc, `^the user turned on, in Settings › Contacts, the contacts of "([^"]+)"$`, func(id string) error {
		w := world()
		w.turnContactsOn(id)
		if w.people.err != nil {
			return fmt.Errorf("turning the contacts of %q on was refused: %s", id, described(w.people.err))
		}
		return nil
	})
	step(sc, `^the user turns off, in Settings › Contacts, the contacts of "([^"]+)"$`, func(id string) {
		w := world()
		w.people.err = w.people.service.TurnOff(context.Background(), id)
	})
	step(sc, `^the user opens Settings › Contacts$`, func() {
		w := world()
		w.people.views = w.people.service.Accounts(context.Background())
	})
	step(sc, `^Kleia lists the contacts of "([^"]+)" matching "([^"]+)"$`, func(id, text string) error {
		w := world()
		for _, acc := range contacts.Accounts(w.store.Current()) {
			if acc.ID != id {
				continue
			}
			book, err := w.people.deps.OpenBook(acc)
			if err != nil {
				return fmt.Errorf("open the contacts %q: %w", id, err)
			}
			page, err := book.List(context.Background(), contacts.Query{Text: text})
			if err != nil {
				return fmt.Errorf("list the contacts of %q: %w", id, err)
			}
			w.people.listed = page.Contacts
			return nil
		}
		return fmt.Errorf("no enabled contacts account %q", id)
	})

	// Settings › Contacts.
	step(sc, `^the contacts of "([^"]+)" are (on|off) in Settings › Contacts$`, func(id, state string) error {
		v, err := world().contactsView(id)
		if err != nil {
			return err
		}
		if v.On != (state == "on") || v.Error != nil {
			return fmt.Errorf("Settings › Contacts shows %+v, expected %s", v, state)
		}
		return nil
	})
	step(sc, `^the contacts of "([^"]+)" are off in Settings › Contacts with the code "([^"]+)"$`, func(id, code string) error {
		v, err := world().contactsView(id)
		if err != nil {
			return err
		}
		if v.On || v.Error == nil || string(v.Error.Code) != code || v.Error.Params["account"] != id {
			return fmt.Errorf("Settings › Contacts shows %+v, expected off with %s", v, code)
		}
		return nil
	})
	step(sc, `^Settings › Contacts lists the contacts:$`, func(table *godog.Table) error {
		w := world()
		rows, err := tableRows(table)
		if err != nil {
			return err
		}
		if len(rows) != len(w.people.views) {
			return fmt.Errorf("Settings › Contacts lists %+v", w.people.views)
		}
		for i, r := range rows {
			v := w.people.views[i]
			if v.MailAccount != r["account"] || v.Address != r["address"] || v.Kind != r["kind"] || v.On != (r["on"] == "on") {
				return fmt.Errorf("row %d: %+v, expected %v", i, v, r)
			}
		}
		return nil
	})
	step(sc, `^turning the contacts on is refused with the code "([^"]+)" naming the account "([^"]+)"$`, func(code, id string) error {
		err := world().people.err
		coded, ok := errcode.As(err)
		if !ok || string(coded.Code) != code || coded.Params["account"] != id {
			return fmt.Errorf("refused with %s, expected %s naming %q", described(err), code, id)
		}
		return nil
	})

	// The configuration file and the keychain.
	step(sc, `^the configuration file holds the contacts account "([^"]+)" of kind "([^"]+)" for "([^"]+)", and no secret$`,
		func(id, kind, address string) error {
			return world().expectModuleAccount(contacts.ID, id, kind, map[string]string{"mailAccount": id, "address": address})
		})
	step(sc, `^the configuration file holds the contacts account "([^"]+)" of kind "([^"]+)" for "([^"]+)" on the app "([^"]+)" of the tenant "([^"]+)", and no secret$`,
		func(id, kind, address, app, tenant string) error {
			return world().expectModuleAccount(contacts.ID, id, kind, map[string]string{"mailAccount": id, "address": address, "clientId": app, "tenant": tenant})
		})
	step(sc, `^the configuration file holds no contacts account$`, func() error {
		accounts, err := world().savedContacts()
		if err != nil {
			return err
		}
		if len(accounts) != 0 {
			return fmt.Errorf("config.yaml holds the contacts accounts %v", slices.Collect(maps.Keys(accounts)))
		}
		return nil
	})
	step(sc, `^the system keychain holds the contacts' own refresh token for "([^"]+)" under "([^"]+)"$`, func(user, ref string) error {
		w := world()
		got, ok := w.keychain.snapshot()[ports.SecretRef(ref)]
		if !ok {
			return fmt.Errorf("the keychain holds nothing under %s", ref)
		}
		grant, known := w.fake.grantOf(got)
		if !known || grant.user != user {
			return fmt.Errorf("the keychain holds under %s a token of %+v, not a grant of %q", ref, grant, user)
		}
		for _, s := range grant.scopes {
			if strings.Contains(strings.ToLower(s), "mail.") || strings.Contains(strings.ToLower(s), "calendar") {
				return fmt.Errorf("the contacts' grant holds the scope %s: %v", s, grant.scopes)
			}
		}
		for _, mail := range w.mailSecrets() {
			if mail == got {
				return errors.New("the contacts hold the mail's refresh token")
			}
		}
		return nil
	})
	step(sc, `^the configuration file and the system keychain hold nothing of the contacts$`, func() error {
		w := world()
		accounts, err := w.savedContacts()
		if err != nil {
			return err
		}
		if len(accounts) != 0 {
			return fmt.Errorf("config.yaml holds the contacts accounts %v", slices.Collect(maps.Keys(accounts)))
		}
		if secrets := w.contactsSecrets(); len(secrets) != 0 {
			return fmt.Errorf("the keychain holds %d contacts secrets", len(secrets))
		}
		return nil
	})

	// The contacts.
	step(sc, `^the contacts listed are "([^"]+)"$`, func(names string) error {
		var got []string
		for _, c := range world().people.listed {
			got = append(got, contacts.Name(c))
		}
		return sameValue("contacts", strings.Join(got, ", "), names)
	})
	step(sc, `^the (Google|Microsoft) contacts API was only called with access tokens of the contacts' own refresh token$`, func(provider string) error {
		w := world()
		w.fake.mu.Lock()
		used := slices.Clone(w.fake.contactsUsed[provider])
		w.fake.mu.Unlock()
		own := w.contactsSecrets()
		if len(used) == 0 {
			return fmt.Errorf("the %s contacts API was never called", provider)
		}
		for _, r := range used {
			if !slices.Contains(own, r) {
				return fmt.Errorf("the %s contacts API was called with a token of another refresh token", provider)
			}
		}
		return nil
	})
}
