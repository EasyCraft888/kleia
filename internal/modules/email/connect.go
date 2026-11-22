package email

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Errors of the sign-in of an OAuth account (ADR 0027).
var (
	// ErrSignInDenied: the user refused the access, or did not grant the
	// reading of the mail.
	ErrSignInDenied = errors.New("email: the sign-in was refused")
	// ErrSignInTimeout: the sign-in did not complete in time.
	ErrSignInTimeout = errors.New("email: the sign-in did not complete in time")
	// ErrSendNotGranted: the account may read but was not granted sending.
	ErrSendNotGranted = errors.New("email: the account was not granted sending; sign it in again from the settings")
)

// ConnectFunc signs an account in, as typed in the settings, and returns
// the identities the provider reports: the address, the fields it fills in
// and the secrets to store. secrets holds the account's typed secrets under
// their keychain references (module.AccountSecretRef).
type ConnectFunc func(ctx context.Context, accountID string, acc Account, secrets ports.Secrets) ([]module.Identity, error)

// AccountConnector is the connect step of the settings
// (module.AccountConnector, ADR 0028). It stores nothing: the settings keep
// what it returns until Save.
type AccountConnector struct {
	connect map[string]ConnectFunc
}

var _ module.AccountConnector = (*AccountConnector)(nil)

// NewAccountConnector creates the connect step on the sign-ins of d, by
// account kind.
func NewAccountConnector(d Deps) *AccountConnector {
	return &AccountConnector{connect: d.Connect}
}

// ConnectAccount implements module.AccountConnector. The config is valid
// against its kind, but for the fields the connection fills in.
func (c *AccountConnector) ConnectAccount(ctx context.Context, accountID, kind string, config json.RawMessage, secrets ports.Secrets) ([]module.Identity, error) {
	connect := c.connect[kind]
	if connect == nil {
		return nil, fmt.Errorf("%w: no sign-in for the kind %s", ErrInvalidAccount, kind)
	}
	ends, err := decodeAccount(kind, accountID, config)
	if err != nil {
		return nil, err
	}
	if o := ends.imap.OAuth; o != nil && o.ClientSecret != "" {
		if v, err := secrets.Get(ctx, o.ClientSecret); err != nil || v == "" {
			//nolint:wrapcheck // a coded error of the settings, built here
			return nil, errcode.New(errcode.SettingsInvalidConfig).WithFields([]errcode.FieldError{{
				InstancePath: "/clientsecret", Keyword: "required",
				Params: map[string]string{"missingProperty": "clientsecret"},
			}})
		}
	}
	ids, err := connect(ctx, accountID, ends.imap, secrets)
	coded := checkError(accountID, err)
	code := ""
	if coded != nil {
		code = string(coded.Code)
	}
	slog.Info("email account signed in", "module", ID, "account", accountID, "code", code)
	if coded != nil {
		return nil, coded
	}
	return ids, nil
}
