package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/ports"
)

// panelBook is a contacts account of the panel: its contacts and groups,
// or the error it fails with.
type panelBook struct {
	contacts []contacts.Contact
	groups   []contacts.Group
	err      error
	groupErr error
}

func (book *panelBook) Groups(context.Context) ([]contacts.Group, error) {
	if book.groupErr != nil {
		return nil, book.groupErr
	}
	return book.groups, book.err
}

func (book *panelBook) List(_ context.Context, query contacts.Query) (contacts.Page, error) {
	if book.err != nil {
		return contacts.Page{}, book.err
	}
	return contacts.Select(book.contacts, query, false), nil
}

func (book *panelBook) Get(_ context.Context, id contacts.ContactID) (contacts.Contact, error) {
	for _, contact := range book.contacts {
		if contact.ID == id {
			return contact, nil
		}
	}
	return contacts.Contact{}, contacts.ErrContactNotFound
}

const panelStamp = "00000000000000aa"

// newPanel is the contacts panel over google accounts holding books.
func newPanel(books map[string]*panelBook) *wails.ContactsService {
	accounts := map[string]ports.AccountConfig{}
	for id := range books {
		config := fmt.Sprintf(`{"mailAccount":%q,"address":"%s@example.test"}`, id, id)
		accounts[id] = ports.AccountConfig{Kind: contacts.KindGoogle, Stamp: panelStamp, Config: json.RawMessage(config)}
	}
	settings := ports.Settings{Modules: map[string]ports.ModuleConfig{contacts.ID: {Accounts: accounts}}}
	dependencies := contacts.Deps{
		Settings: func() ports.Settings { return settings },
		Open: map[string]func(contacts.Account) (contacts.ContactBook, error){
			contacts.KindGoogle: func(account contacts.Account) (contacts.ContactBook, error) { return books[account.ID], nil },
		},
	}
	return wails.NewContactsService(nil, nil, contacts.NewDirectory(dependencies))
}

func ada() contacts.Contact {
	return contacts.Contact{
		ID: "c1", DisplayName: "Ada\u202e Lovelace", Organization: "Analytical\nEngines", JobTitle: "Countess",
		Emails:    []contacts.Email{{Address: "ada@example.test", Label: contacts.LabelWork}, {Address: " "}},
		Phones:    []contacts.Phone{{Number: "+44 20 7946 0000", Label: contacts.LabelMobile}},
		Addresses: []contacts.Address{{City: "London", Country: "UK", Label: contacts.LabelHome}, {}},
		Birthday:  "1815-12-10", URLs: []string{"https://ada.example.test"},
		Notes: "secret notes", Groups: []string{"g1", "gone"},
	}
}

func coded(t *testing.T, err error) *errcode.Error {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok {
		t.Fatalf("error %v has no code", err)
	}
	return coded
}

func TestTheContactsPanelListsTheContactsOfEveryAccountWithTheirGroups(t *testing.T) {
	home := &panelBook{contacts: []contacts.Contact{ada(), {ID: "c2", GivenName: "Charles", FamilyName: "Babbage"}}, groups: []contacts.Group{{ID: "g1", Name: "Family"}}}
	work := &panelBook{contacts: []contacts.Contact{{ID: "c3", Organization: "Bletchley"}}, groups: []contacts.Group{{ID: "g9"}}}
	service := newPanel(map[string]*panelBook{"home": home, "work": work})

	sources, err := service.Sources(context.Background())
	if err != nil || len(sources) != 2 || sources[0] != (wails.ContactsSourceView{ID: "home", Kind: contacts.KindGoogle, Address: "home@example.test"}) {
		t.Fatalf("sources = %+v, %v", sources, err)
	}
	page, err := service.List(context.Background(), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, contact := range page.Contacts {
		names = append(names, contact.Name)
	}
	if got := strings.Join(names, ","); got != "Ada Lovelace,Bletchley,Charles Babbage" {
		t.Errorf("names = %s", got)
	}
	first := page.Contacts[0]
	if first.Organization != "Analytical Engines" || first.Email != "ada@example.test" || first.Account != "home" || first.Ref != "home."+panelStamp+":c1" {
		t.Errorf("first = %+v", first)
	}
	if len(page.Groups) != 2 || page.Groups[0].Name != "Family" || page.Groups[1].Name != "g9" || page.Groups[1].Account != "work" {
		t.Errorf("groups = %+v", page.Groups)
	}

	byGroup, err := service.List(context.Background(), "", page.Groups[0].Ref, "")
	if err != nil || len(byGroup.Contacts) != 1 || byGroup.Contacts[0].Name != "Ada Lovelace" {
		t.Errorf("by group = %+v, %v", byGroup, err)
	}
	byText, err := service.List(context.Background(), "", "", "babb")
	if err != nil || len(byText.Contacts) != 1 || byText.Contacts[0].Name != "Charles Babbage" {
		t.Errorf("by text = %+v, %v", byText, err)
	}
	byAccount, err := service.List(context.Background(), "work", "", "")
	if err != nil || len(byAccount.Contacts) != 1 || byAccount.Contacts[0].Account != "work" {
		t.Errorf("by account = %+v, %v", byAccount, err)
	}
}

func TestTheContactsPanelShowsAFailingAccountBesideTheOthers(t *testing.T) {
	service := newPanel(map[string]*panelBook{
		"home": {contacts: []contacts.Contact{ada()}},
		"work": {err: fmt.Errorf("refused: %w", contacts.ErrAuthFailed)},
	})
	page, err := service.List(context.Background(), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Contacts) != 1 || len(page.Errors) != 1 {
		t.Fatalf("page = %+v", page)
	}
	if failure := page.Errors[0]; failure.Account != "work" || failure.Error.Code != errcode.ContactsAuthFailed || failure.Error.Params["account"] != "work" {
		t.Errorf("failure = %+v", failure)
	}
}

func TestTheContactCardShowsEveryFieldButTheNotes(t *testing.T) {
	service := newPanel(map[string]*panelBook{"home": {contacts: []contacts.Contact{ada()}, groups: []contacts.Group{{ID: "g1", Name: "Family"}}}})
	card, err := service.Get(context.Background(), "home."+panelStamp+":c1")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(card)
	if strings.Contains(string(raw), "secret") {
		t.Errorf("the card holds the notes: %s", raw)
	}
	if card.Name != "Ada Lovelace" || card.JobTitle != "Countess" || card.Birthday != "1815-12-10" || card.Account != "home" ||
		card.Kind != contacts.KindGoogle || card.Address != "home@example.test" {
		t.Errorf("card = %+v", card)
	}
	if len(card.Emails) != 1 || card.Emails[0] != (wails.ContactLabeled{Value: "ada@example.test", Label: "work"}) {
		t.Errorf("emails = %+v", card.Emails)
	}
	if len(card.Phones) != 1 || card.Phones[0].Label != "mobile" {
		t.Errorf("phones = %+v", card.Phones)
	}
	if len(card.Addresses) != 1 || card.Addresses[0].City != "London" || card.Addresses[0].Label != "home" {
		t.Errorf("addresses = %+v", card.Addresses)
	}
	if strings.Join(card.Groups, ",") != "Family,gone" || len(card.URLs) != 1 {
		t.Errorf("groups = %v, urls = %v", card.Groups, card.URLs)
	}
}

func TestTheContactCardKeepsTheGroupIdsWhenTheGroupsDoNotAnswer(t *testing.T) {
	service := newPanel(map[string]*panelBook{"home": {contacts: []contacts.Contact{ada()}, groupErr: errors.New("down")}})
	card, err := service.Get(context.Background(), "home."+panelStamp+":c1")
	if err != nil || strings.Join(card.Groups, ",") != "g1,gone" {
		t.Errorf("card = %+v, %v", card, err)
	}
}

func TestTheContactsPanelAnswersWithCodes(t *testing.T) {
	service := newPanel(map[string]*panelBook{"home": {contacts: []contacts.Contact{ada()}}})
	ctx := context.Background()
	for reference, want := range map[string]errcode.Code{
		"not a ref":                 errcode.ContactsContactNotFound,
		"home." + panelStamp + ":x": errcode.ContactsContactNotFound,
		"home.ffffffffffffffff:c1":  errcode.ContactsUnknownAccount,
		"nobody:c1":                 errcode.ContactsUnknownAccount,
	} {
		_, err := service.Get(ctx, reference)
		if got := coded(t, err); got.Code != want {
			t.Errorf("Get(%q) = %s, want %s", reference, got.Code, want)
		}
	}
	_, err := service.List(ctx, "nobody", "", "")
	if got := coded(t, err); got.Code != errcode.ContactsUnknownAccount || got.Params["account"] != "nobody" {
		t.Errorf("List(nobody) = %+v", got)
	}

	none := newPanel(map[string]*panelBook{})
	if _, err := none.Sources(ctx); code(err) != errcode.ContactsNoAccount {
		t.Errorf("Sources without accounts = %v", err)
	}
	if _, err := none.List(ctx, "", "", ""); code(err) != errcode.ContactsNoAccount {
		t.Errorf("List without accounts = %v", err)
	}
	unwired := wails.NewContactsService(nil, nil, nil)
	if _, err := unwired.Sources(ctx); code(err) != errcode.ContactsNoAccount {
		t.Errorf("Sources unwired = %v", err)
	}
	if _, err := unwired.List(ctx, "", "", ""); code(err) != errcode.ContactsNoAccount {
		t.Errorf("List unwired = %v", err)
	}
	if _, err := unwired.Get(ctx, "home:c1"); code(err) != errcode.ContactsNoAccount {
		t.Errorf("Get unwired = %v", err)
	}
}
