package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

func TestFromOAuthGivesTheEmailSentinels(t *testing.T) {
	for from, to := range map[error]error{
		oauth.ErrSignInDenied:   email.ErrSignInDenied,
		oauth.ErrSignInTimeout:  email.ErrSignInTimeout,
		oauth.ErrAuthFailed:     email.ErrAuthFailed,
		oauth.ErrTLS:            email.ErrTLS,
		oauth.ErrUnreachable:    email.ErrUnreachable,
		oauth.ErrInvalidAccount: email.ErrInvalidAccount,
	} {
		got := email.FromOAuth(fmt.Errorf("wrapped: %w", from))
		if !errors.Is(got, to) || !errors.Is(got, from) {
			t.Errorf("%v gives %v", from, got)
		}
	}
	other := errors.New("other")
	if got := email.FromOAuth(other); got != other || email.FromOAuth(nil) != nil { //nolint:errorlint // the same error, unchanged
		t.Error("another error is changed")
	}
}

type failing struct{ err error }

func (f failing) Token(context.Context) (oauth.Token, error) { return oauth.Token{}, f.err }

func TestOAuthTokensMapTheFailures(t *testing.T) {
	if email.OAuthTokens(nil) != nil {
		t.Error("no source gives a source")
	}
	_, err := email.OAuthTokens(failing{oauth.ErrAuthFailed}).Token(context.Background())
	if !errors.Is(err, email.ErrAuthFailed) {
		t.Errorf("token failure %v", err)
	}
}

func TestOAuthAccountsAreTheValidGmailAndOutlookAccounts(t *testing.T) {
	s := ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {Accounts: map[string]ports.AccountConfig{
		"perso": {Kind: email.KindGmail, Config: json.RawMessage(`{"address":"a@gmail.test"}`)},
		"work":  {Kind: email.KindOutlook, Config: json.RawMessage(`{"address":"a@contoso.test","clientId":"app"}`)},
		"imap":  {Kind: email.KindIMAPSMTP, Config: json.RawMessage(`{}`)},
		"bad":   {Kind: email.KindGmail, Config: json.RawMessage(`{}`)},
	}}}}
	got := email.OAuthAccounts(s)
	want := []email.OAuthIdentity{
		{ID: "perso", Kind: email.KindGmail, Address: "a@gmail.test"},
		{ID: "work", Kind: email.KindOutlook, Address: "a@contoso.test", ClientID: "app", Tenant: "common"},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("accounts %+v", got)
	}
}
