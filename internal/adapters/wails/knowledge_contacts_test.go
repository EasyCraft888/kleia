package wails_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

const peopleStamp = "aaaaaaaaaaaaaaaa"

// peopleBook is an account's contacts in memory.
type peopleBook struct {
	groups []contacts.Group
	people []contacts.Contact
	err    error
}

func (book *peopleBook) Groups(context.Context) ([]contacts.Group, error) {
	return book.groups, book.err
}

func (book *peopleBook) List(_ context.Context, query contacts.Query) (contacts.Page, error) {
	if book.err != nil {
		return contacts.Page{}, book.err
	}
	return contacts.Select(book.people, query, false), nil
}

func (book *peopleBook) Get(_ context.Context, id contacts.ContactID) (contacts.Contact, error) {
	if book.err != nil {
		return contacts.Contact{}, book.err
	}
	for _, contact := range book.people {
		if contact.ID == id {
			return contact, nil
		}
	}
	return contacts.Contact{}, contacts.ErrContactNotFound
}

// peopleService is the section with the contacts account "people", and
// the scope "default".
func peopleService(t *testing.T, book *peopleBook) *wails.KnowledgeService {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	accounts := map[string]ports.AccountConfig{"people": {
		Kind: contacts.KindGoogle, Stamp: peopleStamp, Config: json.RawMessage(`{"mailAccount":"people","address":"me@example.test"}`),
	}}
	settings := ports.Settings{Modules: map[string]ports.ModuleConfig{contacts.ID: {Accounts: accounts}}}
	directory := contacts.NewDirectory(contacts.Deps{
		Settings: func() ports.Settings { return settings },
		Open: map[string]func(contacts.Account) (contacts.ContactBook, error){
			contacts.KindGoogle: func(contacts.Account) (contacts.ContactBook, error) { return book, nil },
		},
	})
	return wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store:    store,
		Indexed:  func(context.Context) ([]ports.KnowledgeSource, error) { return nil, nil },
		Progress: func() knowledge.Progress { return knowledge.Progress{} },
		Contacts: directory,
	})
}

func people() *peopleBook {
	return &peopleBook{
		groups: []contacts.Group{{ID: "fam", Name: "Family"}, {ID: "cli", Name: "Clients"}},
		people: []contacts.Contact{
			{ID: "ana", DisplayName: "Ana Lima", Emails: []contacts.Email{{Address: "ana@acme.test"}}, Groups: []string{"cli"}},
			{ID: "bob", DisplayName: "Bruno Diaz", Groups: []string{"fam"}},
		},
	}
}

func TestKnowledgeContactAccountsAndGroups(t *testing.T) {
	service := peopleService(t, people())
	accounts, err := service.ContactAccounts()
	if err != nil || !reflect.DeepEqual(accounts, []wails.KnowledgeContactAccountView{{ID: "people", Kind: contacts.KindGoogle}}) {
		t.Errorf("accounts %+v, %v", accounts, err)
	}
	groups, err := service.ContactGroups(context.Background(), "people")
	if err != nil || len(groups) != 2 || groups[0].Ref != "people."+peopleStamp+":fam" || groups[0].Name != "Family" || groups[0].Kind != "group" {
		t.Errorf("groups %+v, %v", groups, err)
	}
	if _, err := service.ContactGroups(context.Background(), "nobody"); knowledgeCode(err) != errcode.ContactsUnknownAccount {
		t.Errorf("an unknown account: %v", err)
	}
	down := peopleService(t, &peopleBook{err: contacts.ErrUnreachable})
	if _, err := down.ContactGroups(context.Background(), "people"); knowledgeCode(err) != errcode.ContactsUnreachable {
		t.Errorf("an unreachable account: %v", err)
	}

	none, _, _ := newKnowledgeService(t, nil, nil)
	if got, err := none.ContactAccounts(); err != nil || len(got) != 0 {
		t.Errorf("no contacts module: %+v, %v", got, err)
	}
	if _, err := none.ContactGroups(context.Background(), "people"); knowledgeCode(err) != errcode.ContactsNoAccount {
		t.Errorf("no contacts module: %v", err)
	}
	if got, err := none.ContactLookup(context.Background(), "ana"); err != nil || len(got) != 0 {
		t.Errorf("no contacts module: %+v, %v", got, err)
	}
	if got := none.ContactLabels(context.Background(), []wails.KnowledgeRuleView{{Dimension: "contact", Value: "x:y"}}); !reflect.DeepEqual(got, []wails.KnowledgeContactLabelView{{Status: wails.LabelUnreadable}}) {
		t.Errorf("no contacts module: %q", got)
	}
}

func TestKnowledgeContactLookupAndLabels(t *testing.T) {
	service := peopleService(t, people())
	ctx := context.Background()
	got, err := service.ContactLookup(ctx, "  li ")
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.KnowledgeContactPickView{
		{Kind: "contact", Ref: "people." + peopleStamp + ":ana", Name: "Ana Lima", Account: "people", Addresses: []string{"ana@acme.test"}},
		{Kind: "group", Ref: "people." + peopleStamp + ":cli", Name: "Clients", Account: "people", Addresses: []string{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("lookup %+v", got)
	}
	if got, _ := service.ContactLookup(ctx, " "); len(got) != 0 {
		t.Errorf("an empty lookup: %+v", got)
	}
	labels := service.ContactLabels(ctx, []wails.KnowledgeRuleView{
		{Dimension: "contact", Value: "people." + peopleStamp + ":ana"},
		{Dimension: "contact_group", Value: "people." + peopleStamp + ":fam"},
		{Dimension: "group", Value: "people." + peopleStamp + ":cli"},
		{Dimension: "contact", Value: "people." + peopleStamp + ":gone"},
		{Dimension: "contact_group", Value: "other:fam"},
		{Dimension: "sender", Value: "a@b.test"},
	})
	wantLabels := []wails.KnowledgeContactLabelView{
		{Name: "Ana Lima", Status: wails.LabelFound},
		{Name: "Family", Status: wails.LabelFound},
		{Name: "Clients", Status: wails.LabelFound},
		{Status: wails.LabelGone},
		{Status: wails.LabelGone},
		{},
	}
	if !reflect.DeepEqual(labels, wantLabels) {
		t.Errorf("labels %+v", labels)
	}
	if got := service.ContactLabels(ctx, []wails.KnowledgeRuleView{{Dimension: "group", Value: "people." + peopleStamp + ":none"}}); !reflect.DeepEqual(got, []wails.KnowledgeContactLabelView{{Status: wails.LabelGone}}) {
		t.Errorf("a deleted group: %+v", got)
	}
}

// A source that cannot be read (offline, sign-in failed) leaves its rules
// unreadable, never gone: the editor must not tell the user to remove them.
func TestKnowledgeContactLabelsUnreadable(t *testing.T) {
	down := peopleService(t, &peopleBook{err: contacts.ErrUnreachable})
	got := down.ContactLabels(context.Background(), []wails.KnowledgeRuleView{
		{Dimension: "contact", Value: "people." + peopleStamp + ":ana"},
		{Dimension: "contact", Value: "people." + peopleStamp + ":bob"},
		{Dimension: "contact_group", Value: "people." + peopleStamp + ":fam"},
	})
	unreadable := wails.KnowledgeContactLabelView{Status: wails.LabelUnreadable}
	if !reflect.DeepEqual(got, []wails.KnowledgeContactLabelView{unreadable, unreadable, unreadable}) {
		t.Errorf("an unreachable account: %+v", got)
	}
	unauthorized := peopleService(t, &peopleBook{err: contacts.ErrAuthFailed})
	if got := unauthorized.ContactLabels(context.Background(), []wails.KnowledgeRuleView{{Dimension: "group", Value: "people." + peopleStamp + ":fam"}}); !reflect.DeepEqual(got, []wails.KnowledgeContactLabelView{unreadable}) {
		t.Errorf("a failed sign-in: %+v", got)
	}
}

func TestKnowledgeContactSources(t *testing.T) {
	service := peopleService(t, people())
	ctx := context.Background()
	family := ports.KnowledgeRule{Dimension: ports.RuleGroup, Value: "people." + peopleStamp + ":fam"}
	source := ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: "people", Include: []ports.KnowledgeRule{family}}
	if err := service.AddContactSource("default", source); err != nil {
		t.Fatal(err)
	}
	if err := service.AddContactSource("default", source); err != nil {
		t.Fatal(err)
	}
	view, _ := service.Get(ctx)
	want := []wails.KnowledgeEmailSourceView{{Account: "people", Include: []wails.KnowledgeRuleView{{Dimension: "group", Value: family.Value}}, Exclude: []wails.KnowledgeRuleView{}}}
	if !reflect.DeepEqual(view.Scopes[0].Contacts, want) || len(view.Scopes[0].Emails) != 0 {
		t.Errorf("contacts %+v", view.Scopes[0].Contacts)
	}
	next := ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: "people", Exclude: []ports.KnowledgeRule{family}}
	if err := service.ReplaceContactSource("default", source, next); err != nil {
		t.Fatal(err)
	}
	if err := service.ReplaceContactSource("default", source, next); knowledgeCode(err) != errcode.KnowledgeSourceNotFound {
		t.Errorf("a source replaced twice: %v", err)
	}
	if err := service.AddContactSource("default", ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: "people"}); knowledgeCode(err) != errcode.KnowledgeInvalidSourceRef {
		t.Errorf("an email source added as contacts: %v", err)
	}
	bad := ports.KnowledgeScopeSource{Kind: ports.KnowledgeContact, Ref: "people", Include: []ports.KnowledgeRule{{Dimension: ports.RuleGroup, Value: "other:fam"}}}
	if err := service.AddContactSource("default", bad); knowledgeCode(err) != errcode.KnowledgeInvalidRuleValue {
		t.Errorf("a group of another account: %v", err)
	}
	if err := service.RemoveContactSource("default", next); err != nil {
		t.Fatal(err)
	}
	if err := service.RemoveContactSource("default", next); knowledgeCode(err) != errcode.KnowledgeSourceNotFound {
		t.Errorf("a source removed twice: %v", err)
	}
	if view, _ := service.Get(ctx); len(view.Scopes[0].Contacts) != 0 {
		t.Errorf("contacts %+v", view.Scopes[0].Contacts)
	}
}
