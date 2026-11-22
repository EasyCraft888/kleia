package email_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

var testedAccount = json.RawMessage(`{"username":"alice@home.test","address":"alice@home.test",
	"imap":{"host":"imap.home.test"},"smtp":{"host":"smtp.home.test","security":"starttls","port":587}}`)

type sideCalls struct {
	mu   sync.Mutex
	accs map[string]email.Account
}

func tester(t *testing.T, calls *sideCalls, results map[string]error) *email.AccountTester {
	t.Helper()
	return email.NewAccountTester(email.Deps{Check: map[string]email.CheckFunc{
		email.KindIMAPSMTP: func(ctx context.Context, side string, acc email.Account, _ ports.Secrets) error {
			calls.mu.Lock()
			calls.accs[side] = acc
			calls.mu.Unlock()
			err := results[side]
			if errors.Is(err, context.DeadlineExceeded) {
				<-ctx.Done()
				return ctx.Err()
			}
			return err
		},
	}})
}

func checksBySide(t *testing.T, checks []module.AccountCheck) map[string]*errcode.Error {
	t.Helper()
	if len(checks) != 2 || checks[0].Side != module.SideRead || checks[1].Side != module.SideSend {
		t.Fatalf("checks = %+v", checks)
	}
	return map[string]*errcode.Error{checks[0].Side: checks[0].Err, checks[1].Side: checks[1].Err}
}

// TestAccountTesterChecksBothSides: the reading side is checked on the
// IMAP server, the sending side on the SMTP server, with the account's
// password reference.
func TestAccountTesterChecksBothSides(t *testing.T) {
	calls := &sideCalls{accs: map[string]email.Account{}}
	checks, err := tester(t, calls, nil).TestAccount(context.Background(), "perso", email.KindIMAPSMTP, testedAccount, nil)
	if err != nil {
		t.Fatal(err)
	}
	for side, e := range checksBySide(t, checks) {
		if e != nil {
			t.Errorf("%s: %v", side, e)
		}
	}
	read, send := calls.accs[module.SideRead], calls.accs[module.SideSend]
	if read.Host != "imap.home.test" || read.Port != 993 || read.Security != email.SecurityTLS {
		t.Errorf("read side = %+v", read)
	}
	if send.Host != "smtp.home.test" || send.Port != 587 || send.Security != email.SecurityStartTLS {
		t.Errorf("send side = %+v", send)
	}
	if read.Password != "module/email/accounts/perso/password" || send.Password != read.Password {
		t.Errorf("password refs = %s, %s", read.Password, send.Password)
	}
}

// TestAccountTesterCodes: each side's failure has its own code, naming the
// account; a side out of time is unreachable.
func TestAccountTesterCodes(t *testing.T) {
	cases := []struct {
		name       string
		read, send error
		want       [2]errcode.Code
	}{
		{"credentials", email.ErrAuthFailed, email.ErrTLS, [2]errcode.Code{errcode.EmailAuthFailed, errcode.EmailTLS}},
		{"deadline", context.DeadlineExceeded, nil, [2]errcode.Code{errcode.EmailUnreachable, ""}},
		{"uncoded", nil, errors.New("vault locked"), [2]errcode.Code{"", errcode.Internal}},
		{"cancelled", context.Canceled, email.ErrUnreachable, [2]errcode.Code{errcode.Cancelled, errcode.EmailUnreachable}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := &sideCalls{accs: map[string]email.Account{}}
			tt := tester(t, calls, map[string]error{module.SideRead: c.read, module.SideSend: c.send}).WithCheckTimeout(10 * time.Millisecond)
			checks, err := tt.TestAccount(context.Background(), "perso", email.KindIMAPSMTP, testedAccount, nil)
			if err != nil {
				t.Fatal(err)
			}
			got := checksBySide(t, checks)
			for i, side := range []string{module.SideRead, module.SideSend} {
				e := got[side]
				var code errcode.Code
				if e != nil {
					code = e.Code
				}
				if code != c.want[i] {
					t.Errorf("%s: %v, want %q", side, e, c.want[i])
				}
				if e != nil && e.Code != errcode.Internal && e.Code != errcode.Cancelled && e.Params["account"] != "perso" {
					t.Errorf("%s: %v does not name the account", side, e)
				}
			}
		})
	}
}

func TestCheckTimeout(t *testing.T) {
	if email.CheckTimeout != 20*time.Second {
		t.Errorf("CheckTimeout = %s", email.CheckTimeout)
	}
}

func TestAccountTesterRefusesWhatItCannotTest(t *testing.T) {
	calls := &sideCalls{accs: map[string]email.Account{}}
	if _, err := tester(t, calls, nil).TestAccount(context.Background(), "perso", "pigeon", testedAccount, nil); err == nil {
		t.Error("an unknown kind was tested")
	}
	if _, err := email.NewAccountTester(email.Deps{}).TestAccount(context.Background(), "perso", email.KindIMAPSMTP, testedAccount, nil); err == nil {
		t.Error("tested without a check")
	}
	if _, err := tester(t, calls, nil).TestAccount(context.Background(), "perso", email.KindIMAPSMTP, json.RawMessage(`{`), nil); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("unreadable account: %v", err)
	}
	if len(calls.accs) != 0 {
		t.Errorf("checked: %+v", calls.accs)
	}
}
