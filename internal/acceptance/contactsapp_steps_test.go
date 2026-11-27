package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp/contactsapptest"
	"github.com/easycraft/kleia/internal/modules/module"
)

// Steps of the contacts apps installed on the computer (E28-3, ADR 0081 §
// Installed apps): the contacts module wired as cmd/assistant wires it
// (contactsapp.Wire), on the fake app of contactsapptest behind the
// automation bridge in place of osascript or PowerShell, and the
// installation the scenario says in place of contactsapp.Detect. The
// connect step is the module's (contacts.AccountConnector, as the settings
// call it); an account is saved as the settings save what it filled in.
// The contacts are read through the port, as the tools do; a refusal
// carries the code contacts.ErrorCode gives it.

// contactsAppStore is the StoreID of the Outlook account of the scenarios.
const contactsAppStore = "00AB12CD"

// contactsAppStamp is the stamp of the accounts the scenarios save.
const contactsAppStamp = "0011223344556677"

// contactsAppWorld is one scenario.
type contactsAppWorld struct {
	app       *contactsapptest.App
	kind      string
	installed bool
	deps      contacts.Deps
	accounts  map[string]contacts.Account
	ids       []module.Identity
	err       error
	listed    []contacts.Contact
}

func contactsAppKind(app string) string {
	if app == "Contacts" {
		return contacts.KindAppleContacts
	}
	return contacts.KindOutlookClassic
}

func (w *contactsAppWorld) install(app string, installed bool) {
	w.kind = contactsAppKind(app)
	w.app = contactsapptest.New(w.kind)
	w.installed = installed
	w.deps = contacts.Deps{}
	for kind, b := range map[string]contactsapp.Bridge{contacts.KindAppleContacts: w.app, contacts.KindOutlookClassic: w.app} {
		contactsapp.Wire(&w.deps, kind, b, func() bool { return w.installed && kind == w.kind })
	}
}

// account is the account the app's groups and people belong to: the
// Outlook account of the scenarios, none for Contacts.
func (w *contactsAppWorld) account() string {
	if w.kind == contacts.KindOutlookClassic {
		return contactsAppStore
	}
	return ""
}

func (w *contactsAppWorld) connect(app, id string) {
	c := contacts.NewAccountConnector(w.deps)
	w.ids, w.err = c.ConnectAccount(context.Background(), id, contactsAppKind(app), json.RawMessage(`{}`), nil)
}

// save saves the account as the settings do: what the connect step filled
// in, validated against its kind.
func (w *contactsAppWorld) save(app, id string, cfg map[string]json.RawMessage) error {
	raw, _ := json.Marshal(cfg)
	kind := contactsAppKind(app)
	if fields, err := module.ValidateAccount(contacts.Module{}.Manifest(), kind, raw); err != nil || len(fields) > 0 {
		return fmt.Errorf("the account %s does not validate: %v: %w", raw, fields, err)
	}
	acc, err := contacts.DecodeAccount(id, contactsAppStamp, kind, raw)
	if err != nil {
		return err
	}
	w.accounts[id] = acc
	return nil
}

func (w *contactsAppWorld) book(id string) (contacts.ContactBook, error) {
	acc, ok := w.accounts[id]
	if !ok {
		return nil, fmt.Errorf("no saved account %q", id)
	}
	return w.deps.OpenBook(acc)
}

// list lists the contacts of an account; a refusal is kept.
func (w *contactsAppWorld) list(id string, q contacts.Query) {
	w.listed, w.err = nil, nil
	book, err := w.book(id)
	if err == nil {
		var page contacts.Page
		page, err = book.List(context.Background(), q)
		w.listed = page.Contacts
	}
	w.refused(id, err)
}

// refused keeps err with the code that crosses to the interface.
func (w *contactsAppWorld) refused(id string, err error) {
	w.err = err
	if coded := contacts.ErrorCode(id, err); coded != nil {
		w.err = coded
	}
}

func (w *contactsAppWorld) checkCode(code, id string) error {
	coded, ok := errcode.As(w.err)
	if !ok || string(coded.Code) != code || coded.Params["account"] != id {
		return fmt.Errorf("refused with %w, expected %s naming %q", w.err, code, id)
	}
	return nil
}

func (w *contactsAppWorld) listedNames() string {
	var got []string
	for _, c := range w.listed {
		got = append(got, contacts.Name(c))
	}
	return strings.Join(got, ", ")
}

// contactRow is a contact as the tables of the scenarios show it.
func contactRow(c contacts.Contact) string {
	var emails, phones []string
	for _, e := range c.Emails {
		emails = append(emails, e.Address+" "+string(e.Label))
	}
	for _, p := range c.Phones {
		phones = append(phones, p.Number+" "+string(p.Label))
	}
	return strings.Join([]string{
		contacts.Name(c), c.Organization, strings.Join(emails, "; "), strings.Join(phones, "; "), c.Birthday, strings.Join(c.Groups, " "),
	}, " | ")
}

func initContactsApps(sc *godog.ScenarioContext) {
	var w *contactsAppWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &contactsAppWorld{accounts: map[string]contacts.Account{}}
		return ctx, nil
	})

	// The apps.
	step(sc, `^(Contacts|classic Outlook) is installed on this (?:Mac|Windows computer)(?: with the account "([^"]+)" and| with) the (?:groups|contact folders):$`,
		func(app, address string, table *godog.Table) error {
			w.install(app, true)
			if w.kind == contacts.KindOutlookClassic {
				w.app.AddAccount(contactsapptest.Account{ID: contactsAppStore, Name: "Work", Address: address})
			}
			for _, row := range table.Rows[1:] {
				w.app.AddGroup(contactsapptest.Group{Account: w.account(), ID: row.Cells[0].Value, Name: row.Cells[1].Value})
			}
			return nil
		})
	step(sc, `^Contacts is not installed on this Mac$`, func() { w.install("Contacts", false) })
	step(sc, `^macOS refuses Kleia the control of Contacts$`, func() { w.app.Deny() })
	step(sc, `^the user denies Kleia the contacts in Outlook's programmatic-access warning$`, func() { w.app.Deny() })
	step(sc, `^classic Outlook also holds a contacts account without an address$`, func() {
		w.app.AddAccount(contactsapptest.Account{ID: "00EF", Name: "Archive"})
	})
	step(sc, `^the account "([^"]+)" was removed from classic Outlook's contacts$`, func(string) { w.app.RemoveAccount(contactsAppStore) })
	step(sc, `^the app holds the contact "([^"]+)" of "([^"]*)", email "([^"]+)" \(([^)]+)\), phone "([^"]+)" \(([^)]+)\), born "([^"]*)", in the groups "([^"]*)"$`,
		func(name, org, email, emailLabel, phone, phoneLabel, born, groups string) {
			given, family, _ := strings.Cut(name, " ")
			var in []string
			for _, g := range strings.Split(groups, ",") {
				if g = strings.TrimSpace(g); g != "" {
					in = append(in, g)
				}
			}
			w.app.AddPerson(contactsapptest.Person{Account: w.account(), Person: contactsapp.Person{
				DisplayName: name, GivenName: given, FamilyName: family, Organization: org,
				Emails:   []contactsapp.Value{{Value: email, Label: emailLabel}},
				Phones:   []contactsapp.Value{{Value: phone, Label: phoneLabel}},
				Birthday: born, Groups: in,
			}})
		})

	// The settings.
	step(sc, `^the user connects, in the contacts settings, the (Contacts|classic Outlook) account "([^"]+)"$`, func(app, id string) {
		w.connect(app, id)
	})
	step(sc, `^the user connected and saved the (Contacts|classic Outlook) contacts account "([^"]+)"$`, func(app, id string) error {
		w.connect(app, id)
		if w.err != nil || len(w.ids) == 0 {
			return fmt.Errorf("connect: %w %+v", w.err, w.ids)
		}
		return w.save(app, id, w.ids[0].Config)
	})
	step(sc, `^the user saved the Contacts account "([^"]+)"$`, func(id string) error {
		return w.save("Contacts", id, map[string]json.RawMessage{"address": json.RawMessage(`"Contacts"`)})
	})
	step(sc, `^connecting the contacts app is refused with the code "([^"]+)" naming the account "([^"]+)"$`, func(code, id string) error {
		return w.checkCode(code, id)
	})
	step(sc, `^the contacts connection offers the app accounts "([^"]+)"$`, func(want string) error {
		if w.err != nil {
			return w.err
		}
		var got []string
		for _, id := range w.ids {
			got = append(got, id.Address)
		}
		if strings.Join(got, ", ") != want {
			return fmt.Errorf("the connection offers %q", got)
		}
		return nil
	})
	step(sc, `^the settings offer the contacts kind "([^"]+)", but not "([^"]+)"$`, func(offered, hidden string) error {
		available := contacts.KindAvailable(w.deps)
		if !available(offered) || available(hidden) {
			return fmt.Errorf("%s offered: %v, %s offered: %v", offered, available(offered), hidden, available(hidden))
		}
		return nil
	})
	step(sc, `^the settings offer neither the contacts kind "([^"]+)" nor "([^"]+)"$`, func(a, b string) error {
		available := contacts.KindAvailable(w.deps)
		if available(a) || available(b) {
			return fmt.Errorf("%s offered: %v, %s offered: %v", a, available(a), b, available(b))
		}
		return nil
	})
	step(sc, `^the contacts app was asked nothing$`, func() error {
		if runs := w.app.Runs(); len(runs) != 0 {
			return fmt.Errorf("the app ran %+v", runs)
		}
		return nil
	})
	step(sc, `^the contacts app was asked for its groups only$`, func() error {
		if runs := w.app.Runs(); len(runs) != 1 || runs[0].Script != contactsapp.AppleGroups {
			return fmt.Errorf("the app ran %+v", runs)
		}
		return nil
	})
	step(sc, `^the contacts app was asked for nothing more than connecting$`, func() error {
		if runs := w.app.Runs(); len(runs) != 1 || (runs[0].Script != contactsapp.AppleGroups && runs[0].Script != contactsapp.OutlookAccounts) {
			return fmt.Errorf("the app ran %+v", runs)
		}
		return nil
	})

	// Reading.
	step(sc, `^Kleia lists the contacts of the app account "([^"]+)"$`, func(id string) { w.list(id, contacts.Query{}) })
	step(sc, `^Kleia lists the contacts of the group "([^"]+)" of the app account "([^"]+)"$`, func(group, id string) {
		w.list(id, contacts.Query{Group: group})
	})
	step(sc, `^Kleia searches the contacts of the app account "([^"]+)" for "([^"]+)"$`, func(id, text string) {
		w.list(id, contacts.Query{Text: text})
	})
	step(sc, `^the contacts app call is refused with the code "([^"]+)" naming the account "([^"]+)"$`, func(code, id string) error {
		return w.checkCode(code, id)
	})
	step(sc, `^the app account lists the contacts, in order:$`, func(table *godog.Table) error {
		if w.err != nil {
			return w.err
		}
		var got, want []string
		for _, c := range w.listed {
			got = append(got, contactRow(c))
		}
		for _, row := range table.Rows[1:] {
			var cells []string
			for _, c := range row.Cells {
				cells = append(cells, c.Value)
			}
			want = append(want, strings.Join(cells, " | "))
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			return fmt.Errorf("listed:\n%s\nexpected:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})
	step(sc, `^the app account lists the names "([^"]+)"$`, func(want string) error {
		if w.err != nil {
			return w.err
		}
		if got := w.listedNames(); got != want {
			return fmt.Errorf("listed %q", got)
		}
		return nil
	})
	step(sc, `^the app account "([^"]+)" has the groups "([^"]+)"$`, func(id, want string) error {
		book, err := w.book(id)
		if err != nil {
			return err
		}
		groups, err := book.Groups(context.Background())
		if err != nil {
			return err
		}
		var got []string
		for _, g := range groups {
			got = append(got, g.Name)
		}
		if strings.Join(got, ", ") != want {
			return fmt.Errorf("groups %q", got)
		}
		return nil
	})
	step(sc, `^reading "([^"]+)" of the app account "([^"]+)" by its reference gives the same contact$`, func(name, id string) error {
		for _, c := range w.listed {
			if contacts.Name(c) != name {
				continue
			}
			account, stamp, cid, err := contacts.ParseRef(contacts.Ref(id, contactsAppStamp, c.ID))
			if err != nil || account != id || stamp != contactsAppStamp {
				return fmt.Errorf("the reference: %w", err)
			}
			book, err := w.book(account)
			if err != nil {
				return err
			}
			got, err := book.Get(context.Background(), cid)
			if err != nil {
				return err
			}
			if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", c) {
				return fmt.Errorf("read %+v, listed %+v", got, c)
			}
			return nil
		}
		return fmt.Errorf("no contact %q listed: %s", name, w.listedNames())
	})

	// Writing.
	step(sc, `^Kleia changes a contact of the app account "([^"]+)"$`, func(id string) error {
		acc, ok := w.accounts[id]
		if !ok {
			return fmt.Errorf("no saved account %q", id)
		}
		_, err := w.deps.Editor(acc)
		w.refused(id, err)
		return nil
	})
}
