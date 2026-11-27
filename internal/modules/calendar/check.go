package calendar

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// CheckTimeout bounds the connection test of one account.
const CheckTimeout = 30 * time.Second

// AccountChecker is the check of the settings at save
// (module.AccountChecker): Deps.Check, by kind.
type AccountChecker struct {
	d Deps
}

var _ module.AccountChecker = (*AccountChecker)(nil)

// NewAccountChecker creates the check at save on the checks of d.
func NewAccountChecker(d Deps) *AccountChecker { return &AccountChecker{d: d} }

// CheckAccount implements module.AccountChecker.
func (c *AccountChecker) CheckAccount(ctx context.Context, accountID, kind string, config json.RawMessage) error {
	check := c.d.Check[kind]
	if check == nil {
		return nil
	}
	if coded := connectError(accountID, check(ctx, ConnectRequest{AccountID: accountID, Kind: kind, Config: config})); coded != nil {
		return coded
	}
	return nil
}

// AccountTester is the connection test of the settings
// (module.AccountTester), for the kinds a user adds by hand: the check at
// save, then the connect step when the kind has one (it lists the
// calendars of a CalDAV server), else the account's calendars listed
// (an .ics file read). It stores nothing and writes nothing.
type AccountTester struct {
	d       Deps
	timeout time.Duration
}

var _ module.AccountTester = (*AccountTester)(nil)

// NewAccountTester creates the connection test on the factories of d.
func NewAccountTester(d Deps) *AccountTester { return &AccountTester{d: d, timeout: CheckTimeout} }

// TestAccount implements module.AccountTester: one check, the reading
// side. A kind turned on from an email account has no test here: Settings
// › Calendar signs it in.
func (t *AccountTester) TestAccount(ctx context.Context, accountID, kind string, config json.RawMessage, secrets ports.Secrets) ([]module.AccountCheck, error) {
	if _, ok := kinds[kind]; !ok || OAuthKind(kind) {
		return nil, fmt.Errorf("%w: no connection test for the kind %s", ErrInvalidAccount, kind)
	}
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	coded := connectError(accountID, t.test(ctx, ConnectRequest{AccountID: accountID, Kind: kind, Config: config, Secrets: secrets}))
	code := ""
	if coded != nil {
		code = string(coded.Code)
	}
	slog.Info("calendar account tested", "module", ID, "account", accountID, "kind", kind, "code", code)
	return []module.AccountCheck{{Side: module.SideRead, Err: coded}}, nil
}

func (t *AccountTester) test(ctx context.Context, r ConnectRequest) error {
	if check := t.d.Check[r.Kind]; check != nil {
		if err := check(ctx, r); err != nil {
			return err
		}
	}
	if connect := t.d.Connect[r.Kind]; connect != nil {
		_, err := connect(ctx, r)
		return err
	}
	open := t.d.Open[r.Kind]
	if open == nil {
		return fmt.Errorf("%w: no reader for the kind %s", ErrInvalidAccount, r.Kind)
	}
	acc, err := DecodeAccount(r.AccountID, "", r.Kind, r.Config)
	if err != nil {
		return err
	}
	cal, err := open(acc)
	if err != nil {
		return err //nolint:wrapcheck // the port's errors
	}
	_, err = cal.Calendars(ctx)
	return err //nolint:wrapcheck // the port's errors
}

// Editor opens the writing side of acc: ErrReadOnly for a kind without an
// editor (an .ics file), before anything is asked of the user (ADR 0080).
func (d Deps) Editor(acc Account) (Editor, error) {
	open := d.OpenEditor[acc.Kind]
	if open == nil {
		return nil, fmt.Errorf("%w: the kind %s is read-only", ErrReadOnly, acc.Kind)
	}
	return open(acc)
}
