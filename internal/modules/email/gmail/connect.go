package gmail

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/oauth"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Connect is the sign-in of a Gmail account from the settings (ADR 0028):
// it signs Kleia's client (p's default one, ADR 0042) in with p in the
// browser open opens, then
// reads the address of the Google account signed in. A sign-in that does
// not grant the reading of the mail is refused; one that does not grant
// sending is accepted, and the send check reports it. The identity's
// secret is the refresh token; nothing is stored here.
func Connect(p oauth.Provider, open func(string) error, opts ...Option) email.ConnectFunc {
	return func(ctx context.Context, _ string, acc email.Account, _ ports.Secrets) ([]module.Identity, error) {
		if acc.OAuth == nil {
			return nil, fmt.Errorf("%w: not an OAuth account", email.ErrInvalidAccount)
		}
		if p.Default.ID == "" {
			return nil, email.ErrNoClient
		}
		grant, err := oauth.SignIn(ctx, p, p.Default.ID, p.Default.Secret, open)
		if err != nil {
			return nil, err //nolint:wrapcheck // the port's errors, wrapped by oauth
		}
		if !slices.Contains(grant.Scopes, oauth.ScopeGmailRead) {
			return nil, fmt.Errorf("%w: the reading of the mail was not granted", email.ErrSignInDenied)
		}
		c, err := newClient(acc, granted{grant}, opts)
		if err != nil {
			return nil, err
		}
		prof, err := c.profile(ctx)
		if err != nil {
			return nil, err
		}
		if !plainAddress(prof.EmailAddress) {
			return nil, fmt.Errorf("%w: Google reported no address", email.ErrAuthFailed)
		}
		address, _ := json.Marshal(prof.EmailAddress) // a string always marshals
		return []module.Identity{{
			Address: prof.EmailAddress,
			Config:  map[string]json.RawMessage{"address": address},
			Secrets: map[string]string{"refreshtoken": grant.RefreshToken},
		}}, nil
	}
}

// granted hands out the access token of a sign-in.
type granted struct{ g oauth.Grant }

func (t granted) Token(context.Context) (oauth.Token, error) {
	return oauth.Token{Access: t.g.AccessToken, Scopes: t.g.Scopes}, nil
}
