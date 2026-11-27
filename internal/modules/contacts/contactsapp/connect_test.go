package contactsapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp/contactsapptest"
)

func TestConnectingContactsAsksItsGroupsOnly(t *testing.T) {
	app := contactsapptest.New(contacts.KindAppleContacts)
	ids, err := contactsapp.Connect(app, contacts.KindAppleContacts)(context.Background(), contacts.ConnectRequest{})
	if err != nil || len(ids) != 1 || ids[0].Address != "Contacts" || string(ids[0].Config["address"]) != `"Contacts"` {
		t.Errorf("%+v, %v", ids, err)
	}
	if runs := app.Runs(); len(runs) != 1 || runs[0].Script != contactsapp.AppleGroups {
		t.Errorf("ran %+v", runs)
	}
	app.Deny()
	if _, err := contactsapp.Connect(app, contacts.KindAppleContacts)(context.Background(), contacts.ConnectRequest{}); !errors.Is(err, contacts.ErrAutomationDenied) {
		t.Errorf("denied: %v", err)
	}
}

func TestConnectingOutlookOffersItsAccountsWithAnAddress(t *testing.T) {
	app := contactsapptest.New(contacts.KindOutlookClassic)
	connect := contactsapp.Connect(app, contacts.KindOutlookClassic)
	if _, err := connect(context.Background(), contacts.ConnectRequest{}); !errors.Is(err, contacts.ErrAppAccountMissing) {
		t.Errorf("no account: %v", err)
	}
	app.AddAccount(contactsapptest.Account{ID: "00AB", Name: "Work", Address: "alice@corp.test"})
	app.AddAccount(contactsapptest.Account{ID: "00EF", Name: "Archive"})
	app.AddAccount(contactsapptest.Account{ID: "00CD", Name: "Named", Address: "Bob <bob@corp.test>"})
	ids, err := connect(context.Background(), contacts.ConnectRequest{})
	if err != nil || len(ids) != 1 || ids[0].Address != "alice@corp.test" || string(ids[0].Config["appAccount"]) != `"00AB"` {
		t.Errorf("%+v, %v", ids, err)
	}
}

func TestConnectRefusesAnotherKind(t *testing.T) {
	app := contactsapptest.New(contacts.KindAppleContacts)
	if _, err := contactsapp.Connect(app, contacts.KindGoogle)(context.Background(), contacts.ConnectRequest{}); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("google: %v", err)
	}
	if _, err := contactsapp.Connect(nil, contacts.KindAppleContacts)(context.Background(), contacts.ConnectRequest{}); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("no bridge: %v", err)
	}
}

func TestWireMakesTheKindReadOnlyAndAvailableWhereDetected(t *testing.T) {
	app := contactsapptest.New(contacts.KindAppleContacts)
	installed := false
	var d contacts.Deps
	contactsapp.Wire(&d, contacts.KindAppleContacts, app, func() bool { return installed })
	acc := contacts.Account{ID: "mac", Kind: contacts.KindAppleContacts, Config: json.RawMessage(`{"address":"Contacts"}`)}
	if contacts.KindAvailable(d)(contacts.KindAppleContacts) {
		t.Error("offered while not installed")
	}
	if _, err := d.OpenBook(acc); !errors.Is(err, contacts.ErrAppUnavailable) {
		t.Errorf("open: %v", err)
	}
	if _, err := d.Connect[contacts.KindAppleContacts](context.Background(), contacts.ConnectRequest{}); !errors.Is(err, contacts.ErrAppUnavailable) {
		t.Errorf("connect: %v", err)
	}
	if len(app.Runs()) != 0 {
		t.Errorf("the app was asked %+v", app.Runs())
	}
	installed = true
	if !contacts.KindAvailable(d)(contacts.KindAppleContacts) {
		t.Error("not offered once installed")
	}
	if _, err := d.OpenBook(acc); err != nil {
		t.Errorf("open: %v", err)
	}
	if _, err := d.OpenBook(contacts.Account{Kind: contacts.KindAppleContacts, Config: json.RawMessage(`[`)}); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("a bad config: %v", err)
	}
	if _, err := d.Connect[contacts.KindAppleContacts](context.Background(), contacts.ConnectRequest{}); err != nil {
		t.Errorf("connect: %v", err)
	}
	if _, err := d.Editor(acc); !errors.Is(err, contacts.ErrReadOnly) {
		t.Errorf("an editor: %v", err)
	}
}
