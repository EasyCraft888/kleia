package graph

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calhttp"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth"
)

// Connect is the sign-in of the calendar of a connected Outlook account
// (ADR 0080): the Outlook account's own public client, on its tenant's
// provider, asks the calendar scopes only, with the Outlook address as
// login_hint, in the browser open opens; then /me tells the address signed
// in (its mail when a bare address, else its user principal name, as the
// Outlook sign-in reads it). A failed call of /me is unreachable, or a
// refused token. A sign-in without Calendars.ReadWrite is calendar.ErrScopeMissing,
// another address calendar.ErrAccountMismatch. The identity carries the
// client and tenant, copied from the Outlook account, and the calendar's
// own refresh token as its secret; nothing is stored here, and the Outlook
// account is never read nor written.
func Connect(provider func(tenant string) oauth.Provider, open func(string) error, opts ...Option) calendar.ConnectFunc {
	return func(ctx context.Context, r calendar.ConnectRequest) ([]module.Identity, error) {
		if r.Mail.ClientID == "" {
			return nil, fmt.Errorf("%w: the Outlook account names no client", calendar.ErrInvalidAccount)
		}
		p := provider(r.Mail.Tenant).WithAuthParam("login_hint", r.Mail.Address)
		grant, err := oauth.SignIn(ctx, p, r.Mail.ClientID, "", open)
		if err != nil {
			return nil, calendar.FromOAuth(err)
		}
		tok := oauth.Token{Access: grant.AccessToken, Scopes: grant.Scopes}
		if !tok.Granted(ScopeCalendars) {
			return nil, fmt.Errorf("%w: %s was not granted", calendar.ErrScopeMissing, ScopeCalendars)
		}
		a, err := newAdapter(calhttp.Granted{Tok: tok}, opts)
		if err != nil {
			return nil, err
		}
		prof, err := a.profile(ctx)
		if err != nil {
			return nil, calhttp.ConnectError(err) //nolint:wrapcheck // the calendar sentinels
		}
		// The rule of the Outlook sign-in, so that both read one address.
		address, ok := oauth.MicrosoftAddress(prof.Mail, prof.UserPrincipalName)
		if !ok || !sameAddress(address, r.Mail.Address) {
			return nil, calendar.ErrAccountMismatch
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
