package calendar_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/module"
)

type staticCalendar struct {
	calendar.Calendar
	err error
}

func (s staticCalendar) Calendars(context.Context) ([]calendar.Info, error) { return nil, s.err }

func TestDavKindsAreOfferedWithoutConnectForICS(t *testing.T) {
	man := calendar.Module{}.Manifest()
	if module.AccountConnectFields(man, calendar.KindICS) != nil {
		t.Error("ics has a connect step")
	}
	if got := module.AccountConnectFields(man, calendar.KindCalDAV); len(got) != 1 || got[0] != "calendar" {
		t.Errorf("caldav connect fields %v", got)
	}
	if got := module.AccountSecrets(man, calendar.KindCalDAV); len(got) != 1 || got[0] != "/password" {
		t.Errorf("caldav secrets %v", got)
	}
	available := calendar.KindAvailable(calendar.Deps{})
	if !available(calendar.KindCalDAV) || !available(calendar.KindICS) {
		t.Error("the kinds a user adds are not offered")
	}
}

func TestAccountChecker(t *testing.T) {
	d := calendar.Deps{Check: map[string]func(context.Context, calendar.ConnectRequest) error{
		calendar.KindICS: func(context.Context, calendar.ConnectRequest) error { return calendar.ErrPathNotAllowed },
	}}
	c := calendar.NewAccountChecker(d)
	err := c.CheckAccount(context.Background(), "local", calendar.KindICS, json.RawMessage(`{"path":"/x"}`))
	var coded *errcode.Error
	if !errors.As(err, &coded) || coded.Code != errcode.CalendarPathNotAllowed || coded.Params["account"] != "local" {
		t.Fatalf("check: %v", err)
	}
	if err := c.CheckAccount(context.Background(), "x", calendar.KindGoogle, nil); err != nil {
		t.Fatalf("no check: %v", err)
	}
}

func TestAccountTester(t *testing.T) {
	ctx := context.Background()
	var connected bool
	d := calendar.Deps{
		Check: map[string]func(context.Context, calendar.ConnectRequest) error{
			calendar.KindCalDAV: func(_ context.Context, r calendar.ConnectRequest) error {
				if string(r.Config) == `{"url":"http://x"}` {
					return calendar.ErrTLSRequired
				}
				return nil
			},
		},
		Connect: map[string]calendar.ConnectFunc{
			calendar.KindCalDAV: func(context.Context, calendar.ConnectRequest) ([]module.Identity, error) {
				connected = true
				return nil, nil
			},
		},
		Open: map[string]func(calendar.Account) (calendar.Calendar, error){
			calendar.KindICS: func(calendar.Account) (calendar.Calendar, error) {
				return staticCalendar{err: calendar.ErrPathNotAllowed}, nil
			},
		},
	}
	tester := calendar.NewAccountTester(d)
	checks, err := tester.TestAccount(ctx, "dav", calendar.KindCalDAV, json.RawMessage(`{"url":"https://x"}`), nil)
	if err != nil || len(checks) != 1 || checks[0].Side != module.SideRead || checks[0].Err != nil || !connected {
		t.Fatalf("caldav: %+v %v", checks, err)
	}
	checks, _ = tester.TestAccount(ctx, "dav", calendar.KindCalDAV, json.RawMessage(`{"url":"http://x"}`), nil)
	if checks[0].Err == nil || checks[0].Err.Code != errcode.CalendarTLSRequired {
		t.Fatalf("http: %+v", checks)
	}
	checks, _ = tester.TestAccount(ctx, "local", calendar.KindICS, json.RawMessage(`{"path":"/x"}`), nil)
	if checks[0].Err == nil || checks[0].Err.Code != errcode.CalendarPathNotAllowed {
		t.Fatalf("ics: %+v", checks)
	}
	if _, err := tester.TestAccount(ctx, "perso", calendar.KindGoogle, nil, nil); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Fatalf("google: %v", err)
	}
	empty := calendar.NewAccountTester(calendar.Deps{})
	checks, _ = empty.TestAccount(ctx, "local", calendar.KindICS, json.RawMessage(`{"path":"/x"}`), nil)
	if checks[0].Err == nil {
		t.Fatal("no reader tested")
	}
}

func TestEditorOfAReadOnlyKind(t *testing.T) {
	d := calendar.Deps{OpenEditor: map[string]func(calendar.Account) (calendar.Editor, error){}}
	if _, err := d.Editor(calendar.Account{ID: "local", Kind: calendar.KindICS}); !errors.Is(err, calendar.ErrReadOnly) {
		t.Fatalf("ics editor: %v", err)
	}
	coded := calendar.ErrorCode("local", calendar.ErrReadOnly)
	if coded == nil || coded.Code != errcode.CalendarReadOnly {
		t.Fatalf("code %v", coded)
	}
	if c := calendar.ErrorCode("dav", calendar.ErrTLSRequired); c == nil || c.Code != errcode.CalendarTLSRequired {
		t.Fatalf("tls code %v", c)
	}
}

func TestToolsTellTheDavReasons(t *testing.T) {
	for _, s := range []error{calendar.ErrTLSRequired, calendar.ErrPathNotAllowed} {
		if got := calendar.Reason(fmt.Errorf("server said secret: %w", s)); got != s.Error() {
			t.Errorf("reason %q, want %q", got, s.Error())
		}
	}
}
