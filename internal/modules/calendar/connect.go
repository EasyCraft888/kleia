package calendar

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

// AccountConnector is the connect step of the settings
// (module.AccountConnector, ADR 0028). It stores nothing: the settings
// keep what it returns until Save.
type AccountConnector struct {
	d Deps
}

var _ module.AccountConnector = (*AccountConnector)(nil)

// NewAccountConnector creates the connect step on the sign-ins of d, by
// account kind.
func NewAccountConnector(d Deps) *AccountConnector {
	return &AccountConnector{d: d}
}

// ConnectAccount implements module.AccountConnector. A kind turned on from
// a connected email account (google, microsoft) is refused before any
// sign-in when the id is not that of a connected account of its kind, or
// when another calendar account holds it.
func (c *AccountConnector) ConnectAccount(ctx context.Context, accountID, kind string, config json.RawMessage, secrets ports.Secrets) ([]module.Identity, error) {
	ids, err := c.connect(ctx, accountID, kind, config, secrets)
	coded := connectError(accountID, err)
	code := ""
	if coded != nil {
		code = string(coded.Code)
	}
	slog.Info("calendar account signed in", "module", ID, "account", accountID, "kind", kind, "code", code)
	if coded != nil {
		return nil, coded
	}
	return ids, nil
}

func (c *AccountConnector) connect(ctx context.Context, accountID, kind string, config json.RawMessage, secrets ports.Secrets) ([]module.Identity, error) {
	connect := c.d.Connect[kind]
	if connect == nil {
		return nil, fmt.Errorf("%w: no sign-in for the kind %s", ErrInvalidAccount, kind)
	}
	r := ConnectRequest{AccountID: accountID, Kind: kind, Config: config, Secrets: secrets}
	if OAuthKind(kind) {
		mail, err := c.candidate(accountID, kind, config)
		if err != nil {
			return nil, err
		}
		r.Mail = mail
	}
	return connect(ctx, r)
}

// candidate is the connected email account a google or microsoft account
// is turned on for: the one of its id, of its kind, named by its
// mailAccount.
func (c *AccountConnector) candidate(accountID, kind string, config json.RawMessage) (Identity, error) {
	if c.d.Settings != nil {
		if held, ok := c.d.Settings().Modules[ID].Accounts[accountID]; ok && held.Kind != kind {
			return Identity{}, fmt.Errorf("%w: a %s account holds it", ErrAccountIDTaken, held.Kind)
		}
	}
	var typed struct {
		MailAccount string `json:"mailAccount"`
	}
	_ = json.Unmarshal(config, &typed) // validated against the kind by the settings
	mail, ok := c.d.Candidate(accountID)
	if !ok || mail.Kind != kind || typed.MailAccount != accountID {
		return Identity{}, fmt.Errorf("%w: no connected email account %q of kind %s", ErrUnknownAccount, accountID, kind)
	}
	return mail, nil
}

// connectError is the code of a failed connect step: a calendar code, else
// a deadline (unreachable) or a cancellation, else an internal error.
func connectError(accountID string, err error) *errcode.Error {
	if err == nil {
		return nil
	}
	if coded := ErrorCode(accountID, err); coded != nil {
		return coded
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errcode.Wrap(errcode.CalendarUnreachable, err, "account", accountID)
	case errors.Is(err, context.Canceled):
		return errcode.Wrap(errcode.Cancelled, err)
	}
	return errcode.Wrap(errcode.Internal, err)
}
