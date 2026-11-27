package email

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

// FromOAuth gives an error of the oauth package the email sentinel of its
// kind, so that an OAuth account fails with the email codes (ADR 0080, §
// The OAuth package); any other error is returned as it is.
func FromOAuth(err error) error {
	for _, m := range []struct{ from, to error }{
		{oauth.ErrSignInDenied, ErrSignInDenied},
		{oauth.ErrSignInTimeout, ErrSignInTimeout},
		{oauth.ErrAuthFailed, ErrAuthFailed},
		{oauth.ErrTLS, ErrTLS},
		{oauth.ErrUnreachable, ErrUnreachable},
		{oauth.ErrInvalidAccount, ErrInvalidAccount},
	} {
		if errors.Is(err, m.from) {
			return fmt.Errorf("%w: %w", m.to, err)
		}
	}
	return err
}

// TokenSource hands out an OAuth account's access tokens (*oauth.Source).
type TokenSource interface {
	Token(ctx context.Context) (oauth.Token, error)
}

// OAuthTokens is a token source whose failures carry the email sentinels
// (FromOAuth).
func OAuthTokens(src TokenSource) TokenSource {
	if src == nil {
		return nil
	}
	return mappedTokens{src}
}

type mappedTokens struct{ src TokenSource }

func (m mappedTokens) Token(ctx context.Context) (oauth.Token, error) {
	tok, err := m.src.Token(ctx)
	return tok, FromOAuth(err)
}

// OAuthIdentity is an email account signed in with OAuth: its id and kind
// (gmail, outlook), its address, and an outlook account's own client and
// tenant.
type OAuthIdentity struct {
	ID, Kind, Address string
	ClientID, Tenant  string
}

// OAuthAccounts are the valid gmail and outlook accounts of the settings,
// sorted by id: those whose calendar can be turned on (ADR 0080). Nothing
// is read from the keychain.
func OAuthAccounts(settings ports.Settings) []OAuthIdentity {
	st := module.Resolve([]module.Module{Module{}}, settings)[0]
	var out []OAuthIdentity
	for _, a := range st.Accounts {
		if !a.Enabled() || (a.Kind != KindGmail && a.Kind != KindOutlook) {
			continue
		}
		ends, err := decodeAccount(a.Kind, a.ID, a.Config)
		if err != nil || ends.imap.OAuth == nil {
			continue
		}
		out = append(out, OAuthIdentity{
			ID: a.ID, Kind: a.Kind, Address: ends.imap.Address,
			ClientID: ends.imap.OAuth.ClientID, Tenant: ends.imap.OAuth.Tenant,
		})
	}
	return out
}
