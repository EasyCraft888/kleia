package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/carddav"
	"github.com/easycraft/kleia/internal/modules/contacts/carddav/carddavtest"
	"github.com/easycraft/kleia/internal/modules/contacts/vcf"
	"github.com/easycraft/kleia/internal/modules/module"
)

// Steps of the CardDAV and .vcf sources (E28-4, ADR 0081): the accounts
// are added through wails.SettingsService, as the generic "Add an account"
// form calls it, on the contacts module wired as cmd/assistant's
// withCardDAVAndVCF wires it (withCardDAV); the CardDAV server is
// carddavtest, over TLS on loopback, and the .vcf files are written to the
// scenario's temporary folder (the calendar world's, calendar_dav_steps).

// contactsDAVState is the part of a contacts scenario of E28-4.
type contactsDAVState struct {
	server  *carddavtest.Server
	books   map[string]string // display name → address book path
	offered []wails.IdentityView
	err     error  // what the last action was refused with
	before  string // a card as another client left it
}

// withCardDAV adds the carddav and vcf kinds to the module's dependencies
// as cmd/assistant does: the CardDAV client trusts the fake's certificate
// and makes no SRV lookup; the guard is the allowed folders of config.yaml.
func (w *calendarWorld) withCardDAV(d contacts.Deps) contacts.Deps {
	opts := func() []carddav.Option {
		o := []carddav.Option{carddav.WithLookup(nil), carddav.WithNow(func() time.Time { return referenceDate })}
		if w.people.dav.server != nil {
			o = append(o, carddav.WithHTTPClient(w.people.dav.server.Client()))
		}
		return o
	}
	openDAV := func(acc contacts.Account) (*carddav.Adapter, error) { return carddav.New(acc, w.keychain, opts()...) }
	guard := func() (*fsguard.Guard, error) { return fsguard.New(w.store.Current().AllowedFolders, nil) }
	if d.OpenEditor == nil {
		d.OpenEditor = map[string]func(contacts.Account) (contacts.ContactEditor, error){}
	}
	d.Check = map[string]func(context.Context, contacts.ConnectRequest) error{
		contacts.KindCardDAV: carddav.Check,
		contacts.KindVCF:     vcf.Check(guard),
	}
	d.Open[contacts.KindCardDAV] = func(acc contacts.Account) (contacts.ContactBook, error) { return openDAV(acc) }
	d.OpenEditor[contacts.KindCardDAV] = func(acc contacts.Account) (contacts.ContactEditor, error) { return openDAV(acc) }
	d.Connect[contacts.KindCardDAV] = func(ctx context.Context, r contacts.ConnectRequest) ([]module.Identity, error) {
		return carddav.Connect(opts()...)(ctx, r)
	}
	d.Open[contacts.KindVCF] = func(acc contacts.Account) (contacts.ContactBook, error) { return vcf.New(acc, guard) }
	return d
}

// vcardOf is a vCard of one person, its UID from its name.
func vcardOf(version, name string, extra ...string) string {
	given, family, _ := strings.Cut(name, " ")
	uid := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
	lines := append([]string{
		"BEGIN:VCARD", "VERSION:" + version, "UID:" + uid, "FN:" + name, "N:" + family + ";" + given + ";;;",
		"EMAIL;TYPE=WORK:" + uid + "@example.test",
	}, extra...)
	return strings.Join(append(lines, "END:VCARD", ""), "\r\n")
}

func (w *calendarWorld) writeVCF(rel, names string, broken bool) error {
	var b strings.Builder
	for _, n := range strings.Split(names, ", ") {
		b.WriteString(vcardOf("3.0", n))
	}
	if broken {
		b.WriteString("BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Never closed\r\n")
	}
	p := w.file(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(b.String()), 0o600)
}

func (w *calendarWorld) addVCF(id, rel string) error {
	cfg, err := json.Marshal(map[string]string{"path": w.file(rel)})
	if err != nil {
		return err
	}
	return w.settings.AddAccount(context.Background(), contacts.ID, id, contacts.KindVCF, cfg)
}

func (w *calendarWorld) contactsAccount(id string) (contacts.Account, error) {
	for _, acc := range contacts.Accounts(w.store.Current()) {
		if acc.ID == id {
			return acc, nil
		}
	}
	return contacts.Account{}, fmt.Errorf("no enabled contacts account %q", id)
}

func (w *calendarWorld) contactsBook(id string) (contacts.ContactBook, error) {
	acc, err := w.contactsAccount(id)
	if err != nil {
		return nil, err
	}
	return w.people.deps.OpenBook(acc)
}

func (w *calendarWorld) listContacts(id, group string) error {
	book, err := w.contactsBook(id)
	if err != nil {
		return err
	}
	page, err := book.List(context.Background(), contacts.Query{Group: group})
	w.people.listed = page.Contacts
	return err
}

func (w *calendarWorld) contactsEditor(id string) (contacts.ContactEditor, error) {
	acc, err := w.contactsAccount(id)
	if err != nil {
		return nil, err
	}
	return w.people.deps.Editor(acc)
}

func (w *calendarWorld) cardDAVConfig(user, scheme, password, book string) json.RawMessage {
	host := strings.TrimPrefix(w.people.dav.server.URL, "https://")
	cfg := map[string]string{"url": scheme + host + "/", "username": user, "password": password}
	if book != "" {
		cfg["addressBook"] = book
	}
	b, _ := json.Marshal(cfg)
	return b
}

func (w *calendarWorld) connectCardDAV(id, user, scheme, password string) error {
	view, err := w.settings.ConnectAccount(context.Background(), contacts.ID, id, contacts.KindCardDAV, w.cardDAVConfig(user, scheme, password, ""))
	w.people.dav.offered = view.Identities
	return err
}

func (w *calendarWorld) saveCardDAV(id, user, scheme, password string) error {
	book := w.people.dav.books["Contacts"]
	if len(w.people.dav.offered) > 0 {
		book, _ = w.people.dav.offered[0].Config["addressBook"].(string)
	}
	return w.settings.AddAccount(context.Background(), contacts.ID, id, contacts.KindCardDAV, w.cardDAVConfig(user, scheme, password, book))
}

// card is the path and the text of the CardDAV card of name.
func (w *calendarWorld) card(name string) (string, string, error) {
	s := w.people.dav.server
	for _, p := range s.Objects(w.people.dav.books["Contacts"]) {
		raw, _ := s.Object(p)
		if strings.Contains(raw, "FN:"+name+"\r\n") {
			return p, raw, nil
		}
	}
	return "", "", fmt.Errorf("no card of %q on the server", name)
}

// listed is the contact of name Kleia listed last.
func (w *calendarWorld) listed(name string) (contacts.Contact, error) {
	for _, c := range w.people.listed {
		if contacts.Name(c) == name {
			return c, nil
		}
	}
	return contacts.Contact{}, fmt.Errorf("no contact %q was listed", name)
}

func contactsRefused(err error, code, account string) error {
	coded := contacts.ErrorCode(account, err)
	if c, ok := errcode.As(err); ok {
		coded = c
	}
	if coded == nil || string(coded.Code) != code || (account != "" && coded.Params["account"] != account) {
		return fmt.Errorf("refused with %w, expected %s naming %q", err, code, account)
	}
	return nil
}

var cardDAVQuoted = regexp.MustCompile(`"([^"]+)"`)

func initContactsDAV(sc *godog.ScenarioContext, world func() *calendarWorld) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w := world(); w != nil && w.people.dav.server != nil {
			w.people.dav.server.Close()
		}
		return ctx, nil
	})

	// Scenery.
	step(sc, `^the file "([^"]+)" holds the cards "([^"]+)"( and a card that does not parse)?$`, func(rel, names, broken string) error {
		return world().writeVCF(rel, names, broken != "")
	})
	step(sc, `^the file "([^"]+)" is edited to hold the cards "([^"]+)"$`, func(rel, names string) error {
		return world().writeVCF(rel, names, false)
	})
	step(sc, `^the user added the \.vcf account "([^"]+)" for "([^"]+)"$`, func(id, rel string) error {
		w := world()
		if err := w.addVCF(id, rel); err != nil {
			return fmt.Errorf("adding %q was refused: %s", id, described(err))
		}
		if b, err := os.ReadFile(w.file(rel)); err == nil {
			w.dav.before = string(b)
		}
		return nil
	})
	step(sc, `^the CardDAV server, faked on loopback, of "([^"]+)" with the password "([^"]+)" has the address books (.+)$`,
		func(user, password, names string) error {
			w := world()
			if err := w.start(); err != nil {
				return err
			}
			w.people.dav.server = carddavtest.New(user, password)
			w.people.dav.books = map[string]string{}
			for _, m := range cardDAVQuoted.FindAllStringSubmatch(names, -1) {
				name, readOnly := strings.CutSuffix(m[1], " (read-only)")
				w.people.dav.books[name] = w.people.dav.server.AddBook(strings.ToLower(name), name, readOnly)
			}
			return nil
		})
	step(sc, `^the CardDAV address book "([^"]+)" holds the vCard (3\.0|4\.0) contact "([^"]+)"(?: in the category "([^"]+)")?$`,
		func(book, version, name, category string) {
			w := world()
			var extra []string
			if category != "" {
				extra = append(extra, "CATEGORIES:"+category, "PHOTO;ENCODING=b;TYPE=JPEG:AAAA")
			}
			uid := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
			w.people.dav.server.Put(w.people.dav.books[book]+uid+".vcf", vcardOf(version, name, extra...))
		})
	step(sc, `^the CardDAV address book "([^"]+)" holds the group "([^"]+)" of "([^"]+)"$`, func(book, group, member string) {
		w := world()
		uid := strings.ToLower(group)
		w.people.dav.server.Put(w.people.dav.books[book]+uid+".vcf", strings.Join([]string{
			"BEGIN:VCARD", "VERSION:3.0", "UID:" + uid, "FN:" + group, "X-ADDRESSBOOKSERVER-KIND:group",
			"X-ADDRESSBOOKSERVER-MEMBER:urn:uuid:" + strings.ToLower(strings.ReplaceAll(member, " ", "-")), "END:VCARD", "",
		}, "\r\n"))
	})
	step(sc, `^the user connected and saved the CardDAV account "([^"]+)" of "([^"]+)" with the password "([^"]+)"$`,
		func(id, user, password string) error {
			w := world()
			if err := w.connectCardDAV(id, user, "https://", password); err != nil {
				return fmt.Errorf("connect: %s", described(err))
			}
			if err := w.saveCardDAV(id, user, "https://", password); err != nil {
				return fmt.Errorf("save: %s", described(err))
			}
			return nil
		})
	step(sc, `^Kleia listed the contacts of "([^"]+)"$`, func(id string) error { return world().listContacts(id, "") })
	step(sc, `^another client changes the contact "([^"]+)" on the CardDAV server$`, func(name string) error {
		w := world()
		p, raw, err := w.card(name)
		if err != nil {
			return err
		}
		changed := strings.Replace(raw, "FN:"+name+"\r\n", "FN:"+name+"\r\nNOTE:Changed elsewhere\r\n", 1)
		w.people.dav.server.Put(p, changed)
		w.people.dav.before = changed
		return nil
	})

	// Actions.
	step(sc, `^the user adds the \.vcf account "([^"]+)" for "([^"]+)"$`, func(id, rel string) {
		w := world()
		w.people.dav.err = w.addVCF(id, rel)
	})
	step(sc, `^Kleia lists the contacts of "([^"]+)"$`, func(id string) error { return world().listContacts(id, "") })
	step(sc, `^Kleia lists the contacts of the group "([^"]+)" of "([^"]+)"$`, func(group, id string) error {
		w := world()
		book, err := w.contactsBook(id)
		if err != nil {
			return err
		}
		groups, err := book.Groups(context.Background())
		if err != nil {
			return err
		}
		for _, g := range groups {
			if g.Name == group {
				return w.listContacts(id, g.ID)
			}
		}
		return fmt.Errorf("no group %q in %+v", group, groups)
	})
	step(sc, `^Kleia tries to list the contacts of "([^"]+)"$`, func(id string) {
		w := world()
		w.people.dav.err = w.listContacts(id, "")
	})
	step(sc, `^Kleia asks to write to the contacts of "([^"]+)"$`, func(id string) {
		w := world()
		_, w.people.dav.err = w.contactsEditor(id)
	})
	step(sc, `^the user connects the CardDAV account "([^"]+)" of "([^"]+)" with the password "([^"]+)"$`,
		func(id, user, password string) {
			w := world()
			w.people.dav.err = w.connectCardDAV(id, user, "https://", password)
		})
	step(sc, `^the user saves the CardDAV account "([^"]+)"$`, func(id string) error {
		w := world()
		if err := w.people.dav.err; err != nil {
			return fmt.Errorf("connect: %s", described(err))
		}
		if err := w.saveCardDAV(id, "alice", "https://", "s3cret"); err != nil {
			return fmt.Errorf("save: %s", described(err))
		}
		return nil
	})
	step(sc, `^the user (connects|saves) the CardDAV account "([^"]+)" at "(https?://)" with the password "([^"]+)"$`,
		func(does, id, scheme, password string) {
			w := world()
			if does == "connects" {
				w.people.dav.err = w.connectCardDAV(id, "alice", scheme, password)
				return
			}
			w.people.dav.err = w.saveCardDAV(id, "alice", scheme, password)
		})
	step(sc, `^Kleia creates in the contacts of "([^"]+)" the contact "([^"]+)" with the email "([^"]+)"$`, func(id, name, email string) error {
		w := world()
		ed, err := w.contactsEditor(id)
		if err != nil {
			return err
		}
		given, family, _ := strings.Cut(name, " ")
		_, err = ed.Create(context.Background(), contacts.Draft{GivenName: given, FamilyName: family, Emails: []contacts.Email{{Address: email, Label: contacts.LabelHome}}})
		return err
	})
	step(sc, `^Kleia changes the job title of "([^"]+)" in "([^"]+)" to "([^"]+)"$`, func(name, id, title string) error {
		w := world()
		if err := w.listContacts(id, ""); err != nil {
			return err
		}
		c, err := w.listed(name)
		if err != nil {
			return err
		}
		ed, err := w.contactsEditor(id)
		if err != nil {
			return err
		}
		return ed.Update(context.Background(), c.ID, contacts.Patch{JobTitle: &title}, c.Version)
	})
	step(sc, `^Kleia changes the job title of the contact "([^"]+)" it read to "([^"]+)"$`, func(name, title string) error {
		w := world()
		c, err := w.listed(name)
		if err != nil {
			return err
		}
		ed, err := w.contactsEditor("dav")
		if err != nil {
			return err
		}
		w.people.dav.err = ed.Update(context.Background(), c.ID, contacts.Patch{JobTitle: &title}, c.Version)
		return nil
	})

	// Outcomes.
	step(sc, `^the (?:contacts|CardDAV) account is refused with the code "([^"]+)" naming the account "([^"]+)"$`,
		func(code, id string) error { return contactsRefused(world().people.dav.err, code, id) })
	step(sc, `^the CardDAV write is refused with the code "([^"]+)"$`, func(code string) error {
		return contactsRefused(world().people.dav.err, code, "")
	})
	step(sc, `^the contacts of "([^"]+)" are read-only$`, func(id string) error {
		ed, err := world().contactsEditor(id)
		if !errors.Is(err, contacts.ErrReadOnly) {
			return fmt.Errorf("the contacts of %q have an editor %v: %w", id, ed, err)
		}
		return nil
	})
	step(sc, `^the groups of the contacts "([^"]+)" are "([^"]+)"$`, func(id, names string) error {
		book, err := world().contactsBook(id)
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
		return sameValue("groups", strings.Join(got, ", "), names)
	})
	step(sc, `^the connect step offers the address book "([^"]+)"$`, func(names string) error {
		w := world()
		if w.people.dav.err != nil {
			return fmt.Errorf("connect: %s", described(w.people.dav.err))
		}
		var got []string
		for _, i := range w.people.dav.offered {
			got = append(got, i.Address)
		}
		return sameValue("address books offered", strings.Join(got, ", "), names)
	})
	step(sc, `^the configuration file holds the CardDAV account "([^"]+)" with the address book "([^"]+)", and no password$`,
		func(id, name string) error {
			w := world()
			accounts, err := w.savedContacts()
			if err != nil {
				return err
			}
			acc, ok := accounts[id]
			if !ok || acc.Kind != contacts.KindCardDAV {
				return fmt.Errorf("config.yaml holds %+v", accounts)
			}
			var cfg map[string]string
			if err := json.Unmarshal(acc.Config, &cfg); err != nil {
				return err
			}
			if cfg["addressBook"] != w.people.dav.books[name] || cfg["username"] != "alice" || !strings.HasPrefix(cfg["url"], "https://") {
				return fmt.Errorf("the account's config %v", cfg)
			}
			if _, has := cfg["password"]; has {
				return errors.New("config.yaml holds the password")
			}
			raw, err := os.ReadFile(w.store.Path())
			if err != nil {
				return err
			}
			if strings.Contains(string(raw), "s3cret") {
				return errors.New("config.yaml holds the password")
			}
			return nil
		})
	step(sc, `^the CardDAV server received no request$`, func() error {
		if reqs := world().people.dav.server.Requests(); len(reqs) != 0 {
			return fmt.Errorf("the server received %+v", reqs)
		}
		return nil
	})
	step(sc, `^the CardDAV card of "([^"]+)" is a vCard 4\.0$`, func(name string) error {
		_, raw, err := world().card(name)
		if err != nil {
			return err
		}
		if !strings.Contains(raw, "VERSION:4.0\r\n") || !strings.Contains(raw, "UID:urn:uuid:") {
			return fmt.Errorf("the card %q", raw)
		}
		return nil
	})
	step(sc, `^the CardDAV card of "([^"]+)" is still a vCard 3\.0 in the category "([^"]+)", with the job title "([^"]+)"$`,
		func(name, category, title string) error {
			_, raw, err := world().card(name)
			if err != nil {
				return err
			}
			for _, want := range []string{"VERSION:3.0\r\n", "CATEGORIES:" + category + "\r\n", "TITLE:" + title + "\r\n", "PHOTO"} {
				if !strings.Contains(raw, want) {
					return fmt.Errorf("the card lacks %q: %q", want, raw)
				}
			}
			return nil
		})
	step(sc, `^every write the CardDAV server received carried an If-Match or an If-None-Match$`, func() error {
		writes := 0
		for _, r := range world().people.dav.server.Requests() {
			if r.Method != http.MethodPut && r.Method != http.MethodDelete {
				continue
			}
			writes++
			if r.IfMatch == "" && r.IfNoneMatch == "" {
				return fmt.Errorf("an unconditional write: %+v", r)
			}
		}
		if writes == 0 {
			return errors.New("the server received no write")
		}
		return nil
	})
	step(sc, `^the CardDAV card of "([^"]+)" is as the other client left it$`, func(name string) error {
		w := world()
		_, raw, err := w.card(name)
		if err != nil {
			return err
		}
		return sameValue("card", raw, w.people.dav.before)
	})
}
