package main

import (
	"fmt"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/contactsapp"
	"github.com/easycraft/kleia/internal/modules/contacts/google"
	"github.com/easycraft/kleia/internal/modules/contacts/graph"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

// contactsDeps are the contacts module's factories, by account kind (ADR
// 0081): the contacts of the connected Gmail and Outlook accounts, each
// with its own refresh token in the keychain and its access tokens in the
// one cache of every module, signed in in the browser open opens. The
// candidates are the gmail and outlook accounts of the email settings: the
// contacts module never imports the email module.
func contactsDeps(settings func() ports.Settings, secrets oauth.Store, tokens *oauth.Cache, open func(string) error) contacts.Deps {
	googleAuth := googleContactsProvider()
	d := contacts.Deps{
		Settings:   settings,
		Open:       map[string]func(contacts.Account) (contacts.ContactBook, error){},
		OpenEditor: map[string]func(contacts.Account) (contacts.ContactEditor, error){},
		Connect: map[string]contacts.ConnectFunc{
			contacts.KindGoogle:    google.Connect(googleAuth, open),
			contacts.KindMicrosoft: graph.Connect(microsoftContactsProvider, open),
		},
		Connected: func() []contacts.Identity { return contactsCandidates(settings(), googleAuth.Default.ID != "") },
	}
	openGoogle := func(acc contacts.Account) (*google.Adapter, error) {
		src, err := contactsTokens(tokens, googleAuth, acc, secrets)
		if err != nil {
			return nil, err
		}
		return google.New(acc, src) //nolint:wrapcheck // the port's errors
	}
	openGraph := func(acc contacts.Account) (*graph.Adapter, error) {
		if acc.OAuth == nil {
			return nil, fmt.Errorf("%w: not an OAuth account", contacts.ErrInvalidAccount)
		}
		src, err := contactsTokens(tokens, microsoftContactsProvider(acc.OAuth.Tenant), acc, secrets)
		if err != nil {
			return nil, err
		}
		return graph.New(acc, src) //nolint:wrapcheck // the port's errors
	}
	d.Open[contacts.KindGoogle] = func(acc contacts.Account) (contacts.ContactBook, error) { return openGoogle(acc) }
	d.OpenEditor[contacts.KindGoogle] = func(acc contacts.Account) (contacts.ContactEditor, error) { return openGoogle(acc) }
	d.Open[contacts.KindMicrosoft] = func(acc contacts.Account) (contacts.ContactBook, error) { return openGraph(acc) }
	d.OpenEditor[contacts.KindMicrosoft] = func(acc contacts.Account) (contacts.ContactEditor, error) { return openGraph(acc) }
	withContactsApps(&d, map[string]contactsapp.Bridge{
		contacts.KindAppleContacts:  contactsapp.OSAScript{},
		contacts.KindOutlookClassic: contactsapp.PowerShell{},
	}, contactsapp.Detect)
	return d
}

// withContactsApps adds the kinds of the contacts apps installed on the
// machine, each reached through its bridge (ADR 0081 § Installed apps):
// Contacts through osascript, classic Outlook through PowerShell, both
// read-only. A kind is available where detect finds its app; detecting
// never asks the app anything.
func withContactsApps(d *contacts.Deps, bridges map[string]contactsapp.Bridge, detect func() map[string]bool) {
	for kind, bridge := range bridges {
		contactsapp.Wire(d, kind, bridge, func() bool { return detect()[kind] })
	}
}

// googleContactsProvider is Google's authorization server with Kleia's own
// client, asking the contacts scopes only (ADR 0081).
func googleContactsProvider() oauth.Provider {
	return oauth.Google(oauth.Client{ID: googleClientID, Secret: googleClientSecret}, google.Scopes...)
}

// microsoftContactsProvider is the Microsoft identity platform of a
// tenant, asking the contacts scopes only.
func microsoftContactsProvider(tenant string) oauth.Provider {
	return oauth.Microsoft(tenant, graph.Scopes...)
}

// contactsTokens is the token source of a contacts account: its own
// refresh token, the client copied from its email account (none for
// google: Kleia's).
func contactsTokens(tokens *oauth.Cache, p oauth.Provider, acc contacts.Account, store oauth.Store) (*oauth.Source, error) {
	if acc.OAuth == nil {
		return nil, fmt.Errorf("%w: not an OAuth account", contacts.ErrInvalidAccount)
	}
	src, err := tokens.Source(p, oauth.Account{ClientID: acc.OAuth.ClientID, RefreshToken: acc.OAuth.RefreshToken}, store)
	if err != nil {
		return nil, contacts.FromOAuth(err) //nolint:wrapcheck // the contacts sentinels, wrapping oauth's
	}
	return src, nil
}

// contactsCandidates are the email accounts whose contacts can be turned
// on: the gmail ones, when the build carries Kleia's Google client (ADR
// 0042), and the outlook ones.
func contactsCandidates(settings ports.Settings, googleClient bool) []contacts.Identity {
	var out []contacts.Identity
	for _, a := range email.OAuthAccounts(settings) {
		switch {
		case a.Kind == email.KindGmail && googleClient:
			out = append(out, contacts.Identity{MailAccount: a.ID, Kind: contacts.KindGoogle, Address: a.Address})
		case a.Kind == email.KindOutlook:
			out = append(out, contacts.Identity{
				MailAccount: a.ID, Kind: contacts.KindMicrosoft, Address: a.Address, ClientID: a.ClientID, Tenant: a.Tenant,
			})
		}
	}
	return out
}
