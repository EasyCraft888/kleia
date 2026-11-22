package email

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// CheckTimeout bounds each side of the connection test: a server that does
// not answer in time is unreachable.
const CheckTimeout = 20 * time.Second

// CheckFunc checks one side (module.SideRead, module.SideSend) of an
// account: it connects and logs in with the password read from secrets,
// stores nothing and never sends.
type CheckFunc func(ctx context.Context, side string, acc Account, secrets ports.Secrets) error

// AccountTester is the connection test of the settings (module.AccountTester):
// it checks an account as typed, before it is saved, on its reading and its
// sending side at once. It is not a tool: nothing is journaled nor approved.
type AccountTester struct {
	check   map[string]CheckFunc
	timeout time.Duration
}

var _ module.AccountTester = (*AccountTester)(nil)

// NewAccountTester creates the test on the checks of d, by account kind.
func NewAccountTester(d Deps) *AccountTester {
	return &AccountTester{check: d.Check, timeout: CheckTimeout}
}

// TestAccount implements module.AccountTester. The account's config is
// already valid against its kind; its password is read from secrets under
// the account's keychain reference.
func (t *AccountTester) TestAccount(ctx context.Context, accountID, kind string, config json.RawMessage, secrets ports.Secrets) ([]module.AccountCheck, error) {
	check := t.check[kind]
	if check == nil || kind != KindIMAPSMTP {
		return nil, fmt.Errorf("%w: no connection test for the kind %s", ErrInvalidAccount, kind)
	}
	ends, err := decodeAccount(accountID, config)
	if err != nil {
		return nil, err
	}
	sides := []struct {
		name string
		acc  Account
	}{{module.SideRead, ends.imap}, {module.SideSend, ends.smtp}}
	out := make([]module.AccountCheck, len(sides))
	var wg sync.WaitGroup
	for i, s := range sides {
		wg.Go(func() {
			sideCtx, cancel := context.WithTimeout(ctx, t.timeout)
			defer cancel()
			out[i] = module.AccountCheck{Side: s.name, Err: checkError(accountID, check(sideCtx, s.name, s.acc, secrets))}
			code := ""
			if out[i].Err != nil {
				code = string(out[i].Err.Code)
			}
			slog.Info("email account tested", "module", ID, "account", accountID, "side", s.name, "code", code)
		})
	}
	wg.Wait()
	return out, nil
}

// checkError gives a side's failure its code: a side out of time is
// unreachable.
func checkError(accountID string, err error) *errcode.Error {
	if err == nil {
		return nil
	}
	if coded := ErrorCode(accountID, err); coded != nil {
		return coded
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errcode.Wrap(errcode.EmailUnreachable, err, "account", accountID)
	case errors.Is(err, context.Canceled):
		return errcode.Wrap(errcode.Cancelled, err)
	}
	return errcode.Wrap(errcode.Internal, err)
}
