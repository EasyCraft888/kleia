package contacts_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

func TestManifestKindsHaveAConnectStep(t *testing.T) {
	man := contacts.Module{}.Manifest()
	if man.ID != contacts.ID || man.AccountKinds[contacts.KindGoogle] == nil || man.AccountKinds[contacts.KindMicrosoft] == nil {
		t.Fatalf("manifest %+v", man)
	}
	st := module.Resolve([]module.Module{contacts.Module{}}, ports.Settings{})[0]
	if st.Error != nil || st.Enabled {
		t.Errorf("status %+v", st)
	}
	if got := strings.Join(module.AccountConnectFields(man, contacts.KindMicrosoft), ","); got != "address,clientId,refreshtoken,tenant" {
		t.Errorf("microsoft connect fields %s", got)
	}
	if got := strings.Join(module.AccountConnectFields(man, contacts.KindGoogle), ","); got != "address,refreshtoken" {
		t.Errorf("google connect fields %s", got)
	}
	if fields, err := module.ValidateAccount(man, contacts.KindGoogle, json.RawMessage(`{"mailAccount":"perso","address":"a@gmail.test"}`)); err != nil || fields != nil {
		t.Errorf("google account: %v %v", fields, err)
	}
}

func settingsWith(accounts map[string]ports.AccountConfig) ports.Settings {
	return ports.Settings{Modules: map[string]ports.ModuleConfig{contacts.ID: {Accounts: accounts}}}
}

func TestAccountsDecodeTheOAuthKinds(t *testing.T) {
	s := settingsWith(map[string]ports.AccountConfig{
		"perso": {Kind: contacts.KindGoogle, Stamp: "0123456789abcdef", Config: json.RawMessage(`{"mailAccount":"perso","address":"a@gmail.test"}`)},
		"work":  {Kind: contacts.KindMicrosoft, Config: json.RawMessage(`{"mailAccount":"work","address":"a@contoso.test","clientId":"app","tenant":"contoso.test"}`)},
		"bad":   {Kind: contacts.KindGoogle, Config: json.RawMessage(`{"address":"a@gmail.test"}`)},
	})
	accs := contacts.Accounts(s)
	if len(accs) != 2 {
		t.Fatalf("accounts %+v", accs)
	}
	if a := accs[0]; a.ID != "perso" || a.Stamp != "0123456789abcdef" || a.Address != "a@gmail.test" ||
		a.OAuth.RefreshToken != "module/contacts/accounts/perso/refreshtoken" || a.OAuth.MailAccount != "perso" {
		t.Errorf("google %+v %+v", a, a.OAuth)
	}
	if a := accs[1]; a.OAuth.ClientID != "app" || a.OAuth.Tenant != "contoso.test" {
		t.Errorf("microsoft %+v", a.OAuth)
	}
	if _, err := contacts.DecodeAccount("x", "", "ldap", nil); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("unknown kind: %v", err)
	}
	if _, err := contacts.DecodeAccount("x", "", contacts.KindGoogle, json.RawMessage(`[`)); !errors.Is(err, contacts.ErrInvalidAccount) {
		t.Errorf("unreadable: %v", err)
	}
}

func TestKindAvailableNeverOffersTheOAuthKinds(t *testing.T) {
	avail := contacts.KindAvailable(contacts.Deps{Available: map[string]func() bool{"app": func() bool { return false }}})
	if avail(contacts.KindGoogle) || avail(contacts.KindMicrosoft) || avail("app") || !avail("other") {
		t.Error("availability")
	}
}

func TestErrorCodes(t *testing.T) {
	for err, code := range map[error]errcode.Code{
		contacts.ErrUnknownAccount:  errcode.ContactsUnknownAccount,
		contacts.ErrInvalidAccount:  errcode.ContactsInvalidAccount,
		contacts.ErrNoClient:        errcode.ContactsNoClient,
		oauth.ErrInvalidAccount:     errcode.ContactsInvalidAccount,
		contacts.ErrAccountMismatch: errcode.ContactsAccountMismatch,
		contacts.ErrScopeMissing:    errcode.ContactsScopeMissing,
		contacts.ErrAccountIDTaken:  errcode.ContactsAccountIDTaken,
		oauth.ErrSignInDenied:       errcode.ContactsSignInDenied,
		oauth.ErrSignInTimeout:      errcode.ContactsSignInTimeout,
		oauth.ErrAuthFailed:         errcode.ContactsAuthFailed,
		oauth.ErrTLS:                errcode.ContactsTLS,
		oauth.ErrUnreachable:        errcode.ContactsUnreachable,
		contacts.ErrReadOnly:        errcode.ContactsReadOnly,
	} {
		got := contacts.ErrorCode("perso", fmt.Errorf("x: %w", err))
		if got == nil || got.Code != code || got.Params["account"] != "perso" {
			t.Errorf("%v: %+v", err, got)
		}
	}
	for err, code := range map[error]errcode.Code{
		contacts.ErrContactNotFound: errcode.ContactsContactNotFound, contacts.ErrContactChanged: errcode.ContactsContactChanged,
	} {
		if got := contacts.ErrorCode("perso", err); got == nil || got.Code != code || len(got.Params) != 0 {
			t.Errorf("%v: %+v", err, got)
		}
	}
	if contacts.ErrorCode("perso", nil) != nil || contacts.ErrorCode("perso", errors.New("x")) != nil {
		t.Error("an error without a code")
	}
	if !errors.Is(contacts.FromOAuth(oauth.ErrInvalidAccount), contacts.ErrInvalidAccount) {
		t.Error("invalid account")
	}
}

func TestConnectorChecksTheCandidateBeforeAnySignIn(t *testing.T) {
	signedIn := 0
	settings := settingsWith(map[string]ports.AccountConfig{"taken": {Kind: "caldav"}})
	d := contacts.Deps{
		Settings: func() ports.Settings { return settings },
		Connected: func() []contacts.Identity {
			return []contacts.Identity{
				{MailAccount: "perso", Kind: contacts.KindGoogle, Address: "a@gmail.test"},
				{MailAccount: "taken", Kind: contacts.KindGoogle, Address: "t@gmail.test"},
			}
		},
		Connect: map[string]contacts.ConnectFunc{contacts.KindGoogle: func(_ context.Context, r contacts.ConnectRequest) ([]module.Identity, error) {
			signedIn++
			if r.Mail.Address == "fail@gmail.test" {
				return nil, oauth.ErrSignInTimeout
			}
			return []module.Identity{{Address: r.Mail.Address}}, nil
		}},
	}
	c := contacts.NewAccountConnector(d)
	ctx := context.Background()
	cfg := func(id string) json.RawMessage { return json.RawMessage(`{"mailAccount":"` + id + `"}`) }
	ids, err := c.ConnectAccount(ctx, "perso", contacts.KindGoogle, cfg("perso"), nil)
	if err != nil || len(ids) != 1 || ids[0].Address != "a@gmail.test" {
		t.Fatalf("perso: %+v %v", ids, err)
	}
	for _, c2 := range []struct {
		id, kind string
		cfg      json.RawMessage
		code     errcode.Code
	}{
		{"taken", contacts.KindGoogle, cfg("taken"), errcode.ContactsAccountIDTaken},
		{"nobody", contacts.KindGoogle, cfg("nobody"), errcode.ContactsUnknownAccount},
		{"perso", contacts.KindMicrosoft, cfg("perso"), errcode.ContactsInvalidAccount},
		{"perso", contacts.KindGoogle, cfg("other"), errcode.ContactsUnknownAccount},
	} {
		_, err := c.ConnectAccount(ctx, c2.id, c2.kind, c2.cfg, nil)
		var coded *errcode.Error
		if !errors.As(err, &coded) || coded.Code != c2.code {
			t.Errorf("%s %s: %v", c2.id, c2.kind, err)
		}
	}
	if signedIn != 1 {
		t.Errorf("%d sign-ins", signedIn)
	}
	d.Connected = func() []contacts.Identity {
		return []contacts.Identity{{MailAccount: "perso", Kind: contacts.KindGoogle, Address: "fail@gmail.test"}}
	}
	_, err = contacts.NewAccountConnector(d).ConnectAccount(ctx, "perso", contacts.KindGoogle, cfg("perso"), nil)
	var coded *errcode.Error
	if !errors.As(err, &coded) || coded.Code != errcode.ContactsSignInTimeout || coded.Params["account"] != "perso" {
		t.Errorf("timeout: %v", err)
	}
	for in, code := range map[error]errcode.Code{
		context.Canceled: errcode.Cancelled, context.DeadlineExceeded: errcode.ContactsUnreachable, errors.New("x"): errcode.Internal,
	} {
		d.Connect[contacts.KindGoogle] = func(context.Context, contacts.ConnectRequest) ([]module.Identity, error) { return nil, in }
		d.Connected = func() []contacts.Identity {
			return []contacts.Identity{{MailAccount: "perso", Kind: contacts.KindGoogle}}
		}
		_, err := contacts.NewAccountConnector(d).ConnectAccount(ctx, "perso", contacts.KindGoogle, cfg("perso"), nil)
		if !errors.As(err, &coded) || coded.Code != code {
			t.Errorf("%v: %v", in, err)
		}
	}
	if _, ok := (contacts.Deps{}).Candidate("perso"); ok {
		t.Error("a candidate without Connected")
	}
}
