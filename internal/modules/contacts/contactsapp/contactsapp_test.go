package contactsapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp/contactsapptest"
)

const store = "00AB12CD"

func apple(t *testing.T) (*contactsapptest.App, *contactsapp.Adapter) {
	t.Helper()
	app := contactsapptest.New(contacts.KindAppleContacts)
	a, err := contactsapp.New(contacts.Account{ID: "mac", Kind: contacts.KindAppleContacts, Config: json.RawMessage(`{"address":"Contacts"}`)}, app)
	if err != nil {
		t.Fatal(err)
	}
	return app, a
}

func outlook(t *testing.T) (*contactsapptest.App, *contactsapp.Adapter) {
	t.Helper()
	app := contactsapptest.New(contacts.KindOutlookClassic)
	app.AddAccount(contactsapptest.Account{ID: store, Name: "Work", Address: "alice@corp.test"})
	a, err := contactsapp.New(contacts.Account{
		ID: "work", Kind: contacts.KindOutlookClassic,
		Config: json.RawMessage(`{"appAccount":"` + store + `","address":"alice@corp.test"}`),
	}, app)
	if err != nil {
		t.Fatal(err)
	}
	return app, a
}

func TestNewRefusesWhatIsNotAnAppAccount(t *testing.T) {
	app := contactsapptest.New(contacts.KindOutlookClassic)
	for name, acc := range map[string]contacts.Account{
		"another kind": {Kind: contacts.KindGoogle},
		"no StoreID":   {Kind: contacts.KindOutlookClassic, Config: json.RawMessage(`{"address":"a@b.test"}`)},
		"not JSON":     {Kind: contacts.KindAppleContacts, Config: json.RawMessage(`{`)},
	} {
		if _, err := contactsapp.New(acc, app); !errors.Is(err, contacts.ErrInvalidAccount) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := contactsapp.New(contacts.Account{Kind: contacts.KindAppleContacts}, nil); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("no bridge: %v", err)
	}
}

func TestContactsAreReadWithEveryField(t *testing.T) {
	app, a := apple(t)
	app.AddGroup(contactsapptest.Group{ID: "G1:ABGroup", Name: "Family"})
	app.AddPerson(contactsapptest.Person{Person: contactsapp.Person{
		ID: "P1:ABPerson", Version: "2026-11-01T10:00:00.000Z",
		DisplayName: " Léa Martin ", GivenName: "Léa", FamilyName: "Martin", Nickname: "Lé",
		Organization: "Acme", JobTitle: "CTO",
		Emails: []contactsapp.Value{
			{Value: "lea@home.test", Label: "_$!<Home>!$_"}, {Value: "not an address", Label: "work"},
			{Value: " lea@acme.test ", Label: "work"},
		},
		Phones: []contactsapp.Value{{Value: "+33 6 12 34 56 78", Label: "iPhone"}, {Value: " ", Label: "home"}, {Value: "01 23", Label: "_$!<Main>!$_"}},
		Addresses: []contactsapp.Address{
			{Street: "1 rue de la Paix", City: "Paris", PostalCode: "75002", Country: "France", Label: "_$!<Work>!$_"},
			{Label: "home"},
		},
		Birthday: "--02-29", URLs: []string{"https://lea.test", " "}, Notes: "Met in Lyon",
		Groups: []string{"G1:ABGroup", ""},
	}})
	app.AddPerson(contactsapptest.Person{Person: contactsapp.Person{ID: "P2:ABPerson", DisplayName: "Bob", Birthday: "1990-02-30"}})
	page, err := a.List(context.Background(), contacts.Query{})
	if err != nil || len(page.Contacts) != 2 || page.Truncated {
		t.Fatalf("list %+v, %v", page, err)
	}
	bob, lea := page.Contacts[0], page.Contacts[1]
	if bob.DisplayName != "Bob" || bob.Birthday != "" || bob.Groups != nil {
		t.Errorf("bob %+v", bob)
	}
	want := contacts.Contact{
		ID: lea.ID, Version: "2026-11-01T10:00:00.000Z",
		DisplayName: "Léa Martin", GivenName: "Léa", FamilyName: "Martin", Nickname: "Lé",
		Organization: "Acme", JobTitle: "CTO",
		Emails:    []contacts.Email{{Address: "lea@home.test", Label: contacts.LabelHome}, {Address: "lea@acme.test", Label: contacts.LabelWork}},
		Phones:    []contacts.Phone{{Number: "+33 6 12 34 56 78", Label: contacts.LabelMobile}, {Number: "01 23", Label: contacts.LabelOther}},
		Addresses: []contacts.Address{{Street: "1 rue de la Paix", City: "Paris", PostalCode: "75002", Country: "France", Label: contacts.LabelWork}},
		Birthday:  "--02-29", URLs: []string{"https://lea.test"}, Notes: "Met in Lyon",
		Groups: []string{"G1:ABGroup"},
	}
	if fmt.Sprintf("%+v", lea) != fmt.Sprintf("%+v", want) {
		t.Errorf("lea\n%+v\nwant\n%+v", lea, want)
	}
	got, err := a.Get(context.Background(), lea.ID)
	if err != nil || fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
		t.Errorf("get %+v, %v", got, err)
	}
	groups, err := a.Groups(context.Background())
	if err != nil || len(groups) != 1 || groups[0] != (contacts.Group{ID: "G1:ABGroup", Name: "Family"}) {
		t.Errorf("groups %+v, %v", groups, err)
	}
}

func TestListingSelectsByGroupAndText(t *testing.T) {
	app, a := outlook(t)
	app.AddGroup(contactsapptest.Group{Account: store, ID: "F01", Name: "Clients"})
	app.AddPerson(contactsapptest.Person{Account: store, Person: contactsapp.Person{DisplayName: "Zoé Durand", Groups: []string{"F01"}}})
	app.AddPerson(contactsapptest.Person{Account: store, Person: contactsapp.Person{DisplayName: "Yann Morel"}})
	app.AddPerson(contactsapptest.Person{Account: "00FF", Person: contactsapp.Person{DisplayName: "Elsewhere"}})
	page, err := a.List(context.Background(), contacts.Query{})
	if err != nil || names(page) != "Yann Morel, Zoé Durand" {
		t.Errorf("all %q, %v", names(page), err)
	}
	page, err = a.List(context.Background(), contacts.Query{Group: "F01"})
	if err != nil || names(page) != "Zoé Durand" {
		t.Errorf("group %q, %v", names(page), err)
	}
	page, err = a.List(context.Background(), contacts.Query{Text: "zoe"})
	if err != nil || names(page) != "Zoé Durand" {
		t.Errorf("text %q, %v", names(page), err)
	}
	page, err = a.List(context.Background(), contacts.Query{Limit: 1})
	if err != nil || names(page) != "Yann Morel" || !page.Truncated {
		t.Errorf("limit %+v, %v", page, err)
	}
	if _, err := a.List(context.Background(), contacts.Query{Group: "F99"}); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("unknown group: %v", err)
	}
	runs := app.Runs()
	var in map[string]any
	_ = json.Unmarshal(runs[0].In, &in)
	if runs[0].Script != contactsapp.OutlookPeople || in["account"] != store || in["max"] != float64(contacts.MaxRead) {
		t.Errorf("ran %s %s", runs[0].Script, runs[0].In)
	}
}

func TestAListingStopsAtMaxRead(t *testing.T) {
	_, a := apple(t)
	capped, err := contactsapp.New(contacts.Account{Kind: contacts.KindAppleContacts}, bridge(func(_ contactsapp.Script, out any) error {
		people := make([]contactsapp.Person, contacts.MaxRead+1)
		for i := range people {
			people[i] = contactsapp.Person{ID: fmt.Sprint("P", i)}
		}
		b, _ := json.Marshal(map[string]any{"ok": true, "data": map[string]any{"people": people}})
		return contactsapp.Decode(b, out)
	}))
	if err != nil {
		t.Fatal(err)
	}
	page, err := capped.List(context.Background(), contacts.Query{})
	if err != nil || len(page.Contacts) != contacts.MaxRead || !page.Truncated {
		t.Errorf("%d contacts, truncated %v, %v", len(page.Contacts), page.Truncated, err)
	}
	if page, err := a.List(context.Background(), contacts.Query{}); err != nil || len(page.Contacts) != 0 || page.Truncated {
		t.Errorf("empty %+v, %v", page, err)
	}
}

type bridge func(s contactsapp.Script, out any) error

func (b bridge) Run(_ context.Context, s contactsapp.Script, _ any, out any) error { return b(s, out) }

func TestAPersonWithoutIDIsLeftOut(t *testing.T) {
	a, _ := contactsapp.New(contacts.Account{Kind: contacts.KindAppleContacts}, bridge(func(s contactsapp.Script, out any) error {
		data := map[string]any{"people": []contactsapp.Person{{DisplayName: "No id"}, {ID: strings.Repeat("x", 600)}, {ID: "P1"}}}
		if s == contactsapp.AppleGet {
			data = map[string]any{"person": contactsapp.Person{ID: "P2"}}
		}
		b, _ := json.Marshal(map[string]any{"ok": true, "data": data})
		return contactsapp.Decode(b, out)
	}))
	page, err := a.List(context.Background(), contacts.Query{})
	if err != nil || len(page.Contacts) != 1 {
		t.Errorf("%+v, %v", page, err)
	}
	if _, err := a.Get(context.Background(), page.Contacts[0].ID); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("another person answered: %v", err)
	}
}

func TestGetRefusesAnIDOfAnotherKindAndAPersonGone(t *testing.T) {
	app, a := outlook(t)
	id := app.AddPerson(contactsapptest.Person{Account: store, Person: contactsapp.Person{DisplayName: "Yann"}})
	page, _ := a.List(context.Background(), contacts.Query{})
	c, err := a.Get(context.Background(), page.Contacts[0].ID)
	if err != nil || c.DisplayName != "Yann" {
		t.Errorf("get %+v, %v", c, err)
	}
	appleID, _ := contacts.EncodeID(1, id)
	if _, err := a.Get(context.Background(), appleID); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("an apple id: %v", err)
	}
	gone, _ := contacts.EncodeID(2, "00DEAD")
	if _, err := a.Get(context.Background(), gone); !errors.Is(err, contacts.ErrContactNotFound) {
		t.Errorf("gone: %v", err)
	}
}

func TestTheAppsRefusalsAreTheirCodes(t *testing.T) {
	app, a := outlook(t)
	app.RemoveAccount(store)
	if _, err := a.Groups(context.Background()); !errors.Is(err, contacts.ErrAppAccountMissing) {
		t.Errorf("removed: %v", err)
	}
	if coded := contacts.ErrorCode("work", contacts.ErrAppAccountMissing); coded == nil || coded.Code != "contacts.app_account_missing" || coded.Params["account"] != "work" {
		t.Errorf("code %+v", coded)
	}
	app, b := apple(t)
	app.Deny()
	if _, err := b.List(context.Background(), contacts.Query{}); !errors.Is(err, contacts.ErrAutomationDenied) {
		t.Errorf("denied: %v", err)
	}
	app.Unavailable()
	if _, err := b.Groups(context.Background()); !errors.Is(err, contacts.ErrAppUnavailable) {
		t.Errorf("unavailable: %v", err)
	}
	id, _ := contacts.EncodeID(1, "P1")
	if _, err := b.Get(context.Background(), id); !errors.Is(err, contacts.ErrAppUnavailable) {
		t.Errorf("get unavailable: %v", err)
	}
	slow, d := apple(t)
	slow.Slow()
	if _, err := d.List(context.Background(), contacts.Query{}); !errors.Is(err, contacts.ErrUnreachable) {
		t.Errorf("timeout: %v", err)
	}
	done, cancel := context.WithCancel(context.Background())
	cancel()
	_, c := apple(t)
	if _, err := c.Groups(done); !errors.Is(err, contacts.ErrUnreachable) {
		t.Errorf("no answer: %v", err)
	}
}

func TestTheFakeRunsOnlyTheScriptsOfItsApp(t *testing.T) {
	app := contactsapptest.New(contacts.KindAppleContacts)
	if err := app.Run(context.Background(), contactsapp.OutlookGroups, struct{}{}, nil); err == nil {
		t.Error("an Outlook script on Contacts")
	}
	if err := app.Run(context.Background(), contactsapp.AppleGroups, func() {}, nil); err == nil {
		t.Error("an argument that is not JSON")
	}
	if err := app.Run(context.Background(), contactsapp.AppleGroups, []int{1}, nil); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("an argument that is not an object: %v", err)
	}
}

func TestAppLabel(t *testing.T) {
	for in, want := range map[string]contacts.Label{
		"_$!<Home>!$_": contacts.LabelHome, "work": contacts.LabelWork, "iPhone": contacts.LabelMobile,
		"_$!<Mobile>!$_": contacts.LabelMobile, "cell": contacts.LabelMobile, "_$!<HomePage>!$_": contacts.LabelOther,
		"": contacts.LabelOther, "School": contacts.LabelOther,
	} {
		if got := contactsapp.AppLabel(in); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
}

func names(p contacts.Page) string {
	var out []string
	for _, c := range p.Contacts {
		out = append(out, contacts.Name(c))
	}
	return strings.Join(out, ", ")
}
