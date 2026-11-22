package outlook

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/oauth"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Connect is the sign-in of an Outlook account from the settings (ADR
// 0028): it signs the account's public client in, with the provider of the
// account's tenant and no client secret, in the browser open opens, then
// reads the address of the Microsoft account signed in: its mail, else its
// user principal name. A sign-in that does not grant the reading of the
// mail is refused; one that does not grant sending is accepted, and the
// send check reports it. The identity's secret is the refresh token;
// nothing is stored here.
func Connect(provider func(tenant string) oauth.Provider, open func(string) error, opts ...Option) email.ConnectFunc {
	return func(ctx context.Context, _ string, acc email.Account, _ ports.Secrets) ([]module.Identity, error) {
		if acc.OAuth == nil {
			return nil, fmt.Errorf("%w: not an OAuth account", email.ErrInvalidAccount)
		}
		grant, err := oauth.SignIn(ctx, provider(acc.OAuth.Tenant), acc.OAuth.ClientID, "", open)
		if err != nil {
			return nil, err //nolint:wrapcheck // the port's errors, wrapped by oauth
		}
		tok := oauth.Token{Access: grant.AccessToken, Scopes: grant.Scopes}
		if !tok.Granted(oauth.ScopeMailRead) {
			return nil, fmt.Errorf("%w: the reading of the mail was not granted", email.ErrSignInDenied)
		}
		c, err := newClient(acc, granted{tok}, opts)
		if err != nil {
			return nil, err
		}
		prof, err := c.profile(ctx)
		if err != nil {
			return nil, err
		}
		address := prof.Mail
		if !plainAddress(address) {
			address = prof.UserPrincipalName
		}
		if !plainAddress(address) {
			return nil, fmt.Errorf("%w: Microsoft reported no address", email.ErrAuthFailed)
		}
		raw, _ := json.Marshal(address) // a string always marshals
		return []module.Identity{{
			Address: address,
			Config:  map[string]json.RawMessage{"address": raw},
			Secrets: map[string]string{"refreshtoken": grant.RefreshToken},
		}}, nil
	}
}

// granted hands out the access token of a sign-in.
type granted struct{ tok oauth.Token }

func (t granted) Token(context.Context) (oauth.Token, error) { return t.tok, nil }
