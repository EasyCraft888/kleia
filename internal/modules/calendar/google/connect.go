package google

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calhttp"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth"
)

// Connect is the sign-in of the calendar of a connected Gmail account
// (ADR 0080): Kleia's client (p's default one, ADR 0042) asks the calendar
// scopes only, with the Gmail address as login_hint, in the browser open
// opens; then the primary calendar tells the address signed in. A sign-in
// without both scopes is calendar.ErrScopeMissing, another address
// calendar.ErrAccountMismatch, a failed call of the primary calendar
// unreachable (or a refused token, or a missing scope). The identity's secret is the calendar's own
// refresh token; nothing is stored here, and the Gmail account is never
// read nor written.
func Connect(p oauth.Provider, open func(string) error, opts ...Option) calendar.ConnectFunc {
	return func(ctx context.Context, r calendar.ConnectRequest) ([]module.Identity, error) {
		if p.Default.ID == "" {
			return nil, calendar.ErrNoClient
		}
		hinted := p.WithAuthParam("login_hint", r.Mail.Address)
		grant, err := oauth.SignIn(ctx, hinted, p.Default.ID, p.Default.Secret, open)
		if err != nil {
			return nil, calendar.FromOAuth(err)
		}
		tok := oauth.Token{Access: grant.AccessToken, Scopes: grant.Scopes}
		for _, s := range Scopes {
			if !tok.Granted(s) {
				return nil, fmt.Errorf("%w: %s was not granted", calendar.ErrScopeMissing, s)
			}
		}
		a, err := newAdapter(calhttp.Granted{Tok: tok}, opts)
		if err != nil {
			return nil, err
		}
		address, err := a.primary(ctx)
		if err != nil {
			return nil, calhttp.ConnectError(err) //nolint:wrapcheck // the calendar sentinels
		}
		if !sameAddress(address, r.Mail.Address) {
			return nil, calendar.ErrAccountMismatch
		}
		raw, _ := json.Marshal(r.Mail.Address) // a string always marshals
		return []module.Identity{{
			Address: r.Mail.Address,
			Config:  map[string]json.RawMessage{"address": raw},
			Secrets: map[string]string{"refreshtoken": grant.RefreshToken},
		}}, nil
	}
}
