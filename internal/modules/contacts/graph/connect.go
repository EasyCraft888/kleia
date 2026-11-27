package graph

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/conthttp"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/oauth/restapi"
)

// Connect is the sign-in of the contacts of a connected Outlook account
// (ADR 0081): the Outlook account's own public client, on its tenant's
// provider, asks the contacts scopes only, with the Outlook address as
// login_hint, in the browser open opens; then /me tells the address signed
// in (its mail when a bare address, else its user principal name, as the
// Outlook sign-in reads it). A failed call of /me is unreachable, or a
// refused token. A sign-in without Contacts.ReadWrite is
// contacts.ErrScopeMissing, another address contacts.ErrAccountMismatch.
// The identity carries the client and tenant, copied from the Outlook
// account, and the contacts' own refresh token as its secret; nothing is
// stored here, and the Outlook account is never read nor written.
func Connect(provider func(tenant string) oauth.Provider, open func(string) error, opts ...Option) contacts.ConnectFunc {
	return func(ctx context.Context, r contacts.ConnectRequest) ([]module.Identity, error) {
		if r.Mail.ClientID == "" {
			return nil, fmt.Errorf("%w: the Outlook account names no client", contacts.ErrInvalidAccount)
		}
		p := provider(r.Mail.Tenant).WithAuthParam("login_hint", r.Mail.Address)
		grant, err := oauth.SignIn(ctx, p, r.Mail.ClientID, "", open)
		if err != nil {
			return nil, contacts.FromOAuth(err)
		}
		tok := oauth.Token{Access: grant.AccessToken, Scopes: grant.Scopes}
		if !tok.Granted(ScopeContacts) {
			return nil, fmt.Errorf("%w: %s was not granted", contacts.ErrScopeMissing, ScopeContacts)
		}
		a, err := newAdapter(restapi.Granted{Tok: tok}, opts)
		if err != nil {
			return nil, err
		}
		prof, err := a.profile(ctx)
		if err != nil {
			return nil, conthttp.ConnectError(err) //nolint:wrapcheck // the contacts sentinels
		}
		// The rule of the Outlook sign-in, so that both read one address.
		address, ok := oauth.MicrosoftAddress(prof.Mail, prof.UserPrincipalName)
		if !ok || !sameAddress(address, r.Mail.Address) {
			return nil, contacts.ErrAccountMismatch
		}
		cfg := map[string]json.RawMessage{}
		for k, v := range map[string]string{"address": r.Mail.Address, "clientId": r.Mail.ClientID, "tenant": r.Mail.Tenant} {
			if v != "" {
				cfg[k], _ = json.Marshal(v) // a string always marshals
			}
		}
		return []module.Identity{{
			Address: r.Mail.Address,
			Config:  cfg,
			Secrets: map[string]string{"refreshtoken": grant.RefreshToken},
		}}, nil
	}
}
