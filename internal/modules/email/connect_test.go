package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

type typedSecrets map[ports.SecretRef]string

func (s typedSecrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := s[ref]; ok {
		return v, nil
	}
	return "", errors.New("not found")
}

var gmailTyped = json.RawMessage(`{}`)

func TestConnectorSignsAGmailAccountIn(t *testing.T) {
	var got email.Account
	c := email.NewAccountConnector(email.Deps{Connect: map[string]email.ConnectFunc{
		email.KindGmail: func(_ context.Context, _ string, acc email.Account, _ ports.Secrets) ([]module.Identity, error) {
			got = acc
			return []module.Identity{{Address: "alice@gmail.test"}}, nil
		},
	}})
	ids, err := c.ConnectAccount(context.Background(), "perso", email.KindGmail, gmailTyped, typedSecrets{})
	if err != nil || len(ids) != 1 {
		t.Fatalf("identities %+v, %v", ids, err)
	}
	if got.OAuth == nil || got.OAuth.ClientID != "" || got.OAuth.RefreshToken != "module/email/accounts/perso/refreshtoken" {
		t.Errorf("account %+v", got)
	}
}

func TestConnectorRefusals(t *testing.T) {
	fails := func(err error) email.ConnectFunc {
		return func(context.Context, string, email.Account, ports.Secrets) ([]module.Identity, error) {
			return nil, err
		}
	}
	c := email.NewAccountConnector(email.Deps{Connect: map[string]email.ConnectFunc{email.KindGmail: fails(email.ErrSignInDenied)}})
	secrets := typedSecrets{}

	_, err := c.ConnectAccount(context.Background(), "perso", email.KindGmail, gmailTyped, secrets)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.EmailSignInDenied || coded.Params["account"] != "perso" {
		t.Errorf("denied: %v", err)
	}
	c = email.NewAccountConnector(email.Deps{Connect: map[string]email.ConnectFunc{email.KindGmail: fails(context.Canceled)}})
	if _, err := c.ConnectAccount(context.Background(), "perso", email.KindGmail, gmailTyped, secrets); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if _, err := c.ConnectAccount(context.Background(), "perso", email.KindIMAPSMTP, testedAccount, secrets); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("no sign-in for imap_smtp: %v", err)
	}
	c = email.NewAccountConnector(email.Deps{Connect: map[string]email.ConnectFunc{"other": fails(nil)}})
	if _, err := c.ConnectAccount(context.Background(), "perso", "other", gmailTyped, secrets); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("unknown kind: %v", err)
	}
}

// TestConnectorWithoutClient: a build without Kleia's Google client
// refuses the sign-in as an invalid account (ADR 0042).
func TestConnectorWithoutClient(t *testing.T) {
	c := email.NewAccountConnector(email.Deps{Connect: map[string]email.ConnectFunc{
		email.KindGmail: func(context.Context, string, email.Account, ports.Secrets) ([]module.Identity, error) {
			return nil, email.ErrNoClient
		},
	}})
	_, err := c.ConnectAccount(context.Background(), "perso", email.KindGmail, gmailTyped, typedSecrets{})
	if !errors.Is(err, email.ErrNoClient) {
		t.Errorf("no client: %v", err)
	}
}

// TestGmailAccountsAreListedAndTested: a gmail account is one account on
// both sides, with its OAuth client, and its kind has a connect step.
func TestGmailAccountsAreListedAndTested(t *testing.T) {
	cfg := json.RawMessage(`{"clientId":"kleia-desktop","address":"alice@gmail.test"}`)
	var (
		mu    sync.Mutex
		sides []email.Account
	)
	tst := email.NewAccountTester(email.Deps{Check: map[string]email.CheckFunc{
		email.KindGmail: func(_ context.Context, _ string, acc email.Account, _ ports.Secrets) error {
			mu.Lock()
			defer mu.Unlock()
			sides = append(sides, acc)
			return nil
		},
	}})
	checks, err := tst.TestAccount(context.Background(), "perso", email.KindGmail, cfg, nil)
	if err != nil || len(checks) != 2 {
		t.Fatalf("checks %+v, %v", checks, err)
	}
	if len(sides) != 2 || sides[0].Address != "alice@gmail.test" || sides[0].OAuth == nil || sides[1].OAuth == nil {
		t.Errorf("sides %+v", sides)
	}
	if fields := module.AccountConnectFields(email.Module{}.Manifest(), email.KindGmail); len(fields) != 2 {
		t.Errorf("connect fields %v", fields)
	}
	if fields := module.AccountConnectFields(email.Module{}.Manifest(), email.KindIMAPSMTP); fields != nil {
		t.Errorf("imap_smtp has a connect step: %v", fields)
	}
}
