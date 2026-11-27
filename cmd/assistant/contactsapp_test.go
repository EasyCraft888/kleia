package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp/contactsapptest"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

func TestContactsDepsOfferTheContactsAppsDetected(t *testing.T) {
	d := contactsDeps(func() ports.Settings { return ports.Settings{} }, readOnlyKeychain{}, oauth.NewCache(), func(string) error { return nil })
	for _, kind := range []string{contacts.KindAppleContacts, contacts.KindOutlookClassic} {
		if d.Open[kind] == nil || d.Connect[kind] == nil || d.Available[kind] == nil {
			t.Errorf("%s not wired", kind)
		}
		if d.OpenEditor[kind] != nil {
			t.Errorf("%s is writable", kind)
		}
		if d.Available[kind]() != contactsapp.Detect()[kind] {
			t.Errorf("%s: not detected", kind)
		}
	}
	app := contactsapptest.New(contacts.KindOutlookClassic)
	app.AddAccount(contactsapptest.Account{ID: "00AB", Address: "alice@corp.test"})
	detected := map[string]bool{contacts.KindOutlookClassic: true}
	withContactsApps(&d, map[string]contactsapp.Bridge{contacts.KindOutlookClassic: app, contacts.KindAppleContacts: app}, func() map[string]bool { return detected })
	if !contacts.KindAvailable(d)(contacts.KindOutlookClassic) || contacts.KindAvailable(d)(contacts.KindAppleContacts) {
		t.Error("the kinds offered are not those detected")
	}
	ids, err := d.Connect[contacts.KindOutlookClassic](context.Background(), contacts.ConnectRequest{})
	if err != nil || len(ids) != 1 || ids[0].Address != "alice@corp.test" {
		t.Errorf("connect %+v, %v", ids, err)
	}
	acc := contacts.Account{Kind: contacts.KindAppleContacts, Config: json.RawMessage(`{"address":"Contacts"}`)}
	if _, err := d.Open[contacts.KindAppleContacts](acc); !errors.Is(err, contacts.ErrAppUnavailable) {
		t.Errorf("an app not detected: %v", err)
	}
}
