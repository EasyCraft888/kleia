package contactsapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/mail"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/module"
)

// AppleContactsName is the address of an apple_contacts account: the app,
// whose dictionary has no accounts.
const AppleContactsName = "Contacts"

// Connect is the connect step of an account of a contacts app from the
// settings (ADR 0028): it asks the app for what it holds, which the first
// time makes the OS ask the user whether Kleia may control the app (and
// read the contacts), or Outlook warn of a program accessing it. Contacts
// gives one identity, the app; classic Outlook one per account with an
// address, by the StoreID of its delivery store. There is no secret;
// nothing is stored here.
func Connect(b Bridge, kind string) contacts.ConnectFunc {
	return func(ctx context.Context, _ contacts.ConnectRequest) ([]module.Identity, error) {
		if b == nil {
			return nil, fmt.Errorf("%w: no contacts app for the kind %q", contacts.ErrInvalidAccount, kind)
		}
		switch kind {
		case contacts.KindAppleContacts:
			return connectApple(ctx, b)
		case contacts.KindOutlookClassic:
			return connectOutlook(ctx, b)
		}
		return nil, fmt.Errorf("%w: no contacts app for the kind %q", contacts.ErrInvalidAccount, kind)
	}
}

// connectApple asks Contacts for its groups: an address book without any
// is still one.
func connectApple(ctx context.Context, b Bridge) ([]module.Identity, error) {
	if err := b.Run(ctx, AppleGroups, accountIn{}, &groupsOut{}); err != nil {
		return nil, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	name, _ := json.Marshal(AppleContactsName) // a string always marshals
	return []module.Identity{{Address: AppleContactsName, Config: map[string]json.RawMessage{"address": name}}}, nil
}

func connectOutlook(ctx context.Context, b Bridge) ([]module.Identity, error) {
	var out accountsOut
	if err := b.Run(ctx, OutlookAccounts, accountIn{}, &out); err != nil {
		return nil, err //nolint:wrapcheck // the bridge's errors are the port's
	}
	var ids []module.Identity
	for _, a := range out.Accounts {
		address := firstAddress(a.Addresses)
		if a.ID == "" || address == "" {
			continue
		}
		id, _ := json.Marshal(a.ID)      // a string always marshals
		addr, _ := json.Marshal(address) // a string always marshals
		ids = append(ids, module.Identity{Address: address, Config: map[string]json.RawMessage{"appAccount": id, "address": addr}})
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: Outlook holds no account with an address", contacts.ErrAppAccountMissing)
	}
	return ids, nil
}

func firstAddress(list []string) string {
	for _, a := range list {
		if p, err := mail.ParseAddress(a); err == nil && p.Name == "" && p.Address == a {
			return a
		}
	}
	return ""
}

// Wire adds the kind of a contacts app to d, reached through b (ADR 0081
// § Installed apps): its reading side, its connect step, and its
// availability, which never reaches the app. It has no writing side: a
// write is contacts.ErrReadOnly (Deps.Editor). An account of a kind whose
// app is not available is contacts.ErrAppUnavailable, before any script
// runs.
func Wire(d *contacts.Deps, kind string, b Bridge, available func() bool) {
	if d.Open == nil {
		d.Open = map[string]func(contacts.Account) (contacts.ContactBook, error){}
	}
	if d.Connect == nil {
		d.Connect = map[string]contacts.ConnectFunc{}
	}
	if d.Available == nil {
		d.Available = map[string]func() bool{}
	}
	d.Open[kind] = func(acc contacts.Account) (contacts.ContactBook, error) {
		if !available() {
			return nil, fmt.Errorf("%w: %s", contacts.ErrAppUnavailable, kind)
		}
		a, err := New(acc, b)
		if err != nil {
			return nil, err
		}
		return a, nil
	}
	connect := Connect(b, kind)
	d.Connect[kind] = func(ctx context.Context, r contacts.ConnectRequest) ([]module.Identity, error) {
		if !available() {
			return nil, fmt.Errorf("%w: %s", contacts.ErrAppUnavailable, kind)
		}
		return connect(ctx, r)
	}
	d.Available[kind] = available
}
