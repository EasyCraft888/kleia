package google

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/contacts/conthttp"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/oauth/restapi"
)

// Connect is the sign-in of the contacts of a connected Gmail account (ADR
// 0081): Kleia's client (p's default one, ADR 0042) asks the contacts
// scopes only, with the Gmail address as login_hint, in the browser open
// opens; then the user info tells the address signed in. A sign-in
// without both scopes is contacts.ErrScopeMissing, another address
// contacts.ErrAccountMismatch, a failed call of the user info unreachable
// (or a refused token, or a missing scope). The identity's secret is the
// contacts' own refresh token; nothing is stored here, and the Gmail
// account is never read nor written.
func Connect(p oauth.Provider, open func(string) error, opts ...Option) contacts.ConnectFunc {
	return func(ctx context.Context, r contacts.ConnectRequest) ([]module.Identity, error) {
		if p.Default.ID == "" {
			return nil, contacts.ErrNoClient
		}
		hinted := p.WithAuthParam("login_hint", r.Mail.Address)
		grant, err := oauth.SignIn(ctx, hinted, p.Default.ID, p.Default.Secret, open)
		if err != nil {
			return nil, contacts.FromOAuth(err)
		}
		tok := oauth.Token{Access: grant.AccessToken, Scopes: grant.Scopes}
		for _, s := range Scopes {
			if !tok.Granted(s) {
				return nil, fmt.Errorf("%w: %s was not granted", contacts.ErrScopeMissing, s)
			}
		}
		a, err := newAdapter(restapi.Granted{Tok: tok}, opts)
		if err != nil {
			return nil, err
		}
		address, err := a.address(ctx)
		if err != nil {
			return nil, conthttp.ConnectError(err) //nolint:wrapcheck // the contacts sentinels
		}
		if !strings.EqualFold(strings.TrimSpace(address), strings.TrimSpace(r.Mail.Address)) {
			return nil, contacts.ErrAccountMismatch
		}
		raw, _ := json.Marshal(r.Mail.Address) // a string always marshals
		return []module.Identity{{
			Address: r.Mail.Address,
			Config:  map[string]json.RawMessage{"address": raw},
			Secrets: map[string]string{"refreshtoken": grant.RefreshToken},
		}}, nil
	}
}
