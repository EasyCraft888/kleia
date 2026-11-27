package main

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/ports"
)

type resolverBook struct{ people []contacts.Contact }

func (resolverBook) Groups(context.Context) ([]contacts.Group, error) { return nil, nil }

func (b resolverBook) List(_ context.Context, q contacts.Query) (contacts.Page, error) {
	return contacts.Select(b.people, q, false), nil
}

func (b resolverBook) Get(_ context.Context, id contacts.ContactID) (contacts.Contact, error) {
	for _, c := range b.people {
		if c.ID == id {
			return c, nil
		}
	}
	return contacts.Contact{}, contacts.ErrContactNotFound
}

func TestContactResolverReadsTheDirectory(t *testing.T) {
	book := resolverBook{people: []contacts.Contact{
		{ID: "ana", DisplayName: "Ana", Emails: []contacts.Email{{Address: "Ana@Acme.test"}}, Groups: []string{"g"}},
		{ID: "bob", DisplayName: "Bob", Emails: []contacts.Email{{Address: "bob@example.test"}}, Groups: []string{"g"}},
	}}
	settings := ports.Settings{Modules: map[string]ports.ModuleConfig{contacts.ID: {Accounts: map[string]ports.AccountConfig{
		"people": {Kind: contacts.KindGoogle, Stamp: "aaaaaaaaaaaaaaaa", Config: json.RawMessage(`{"mailAccount":"people","address":"me@example.test"}`)},
	}}}}
	r := contactResolver{dir: contacts.NewDirectory(contacts.Deps{
		Settings: func() ports.Settings { return settings },
		Open: map[string]func(contacts.Account) (contacts.ContactBook, error){
			contacts.KindGoogle: func(contacts.Account) (contacts.ContactBook, error) { return book, nil },
		},
	})}
	ctx := context.Background()
	if got, err := r.Addresses(ctx, "people.aaaaaaaaaaaaaaaa:ana"); err != nil || !slices.Equal(got, []string{"ana@acme.test"}) {
		t.Errorf("addresses %v, %v", got, err)
	}
	if got, err := r.GroupAddresses(ctx, "people.aaaaaaaaaaaaaaaa:g"); err != nil || len(got) != 2 {
		t.Errorf("group addresses %v, %v", got, err)
	}
	if _, err := r.Addresses(ctx, "people.old:ana"); err == nil {
		t.Error("a reference of an earlier account resolves")
	}
}
