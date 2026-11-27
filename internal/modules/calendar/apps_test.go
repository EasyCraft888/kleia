package calendar_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

func TestTheAppKindsAreFilledByTheirConnectStep(t *testing.T) {
	man := calendar.Module{}.Manifest()
	if got := strings.Join(module.AccountConnectFields(man, calendar.KindAppleCalendar), ","); got != "address" {
		t.Errorf("apple_calendar connect fields %s", got)
	}
	if got := strings.Join(module.AccountConnectFields(man, calendar.KindOutlookClassic), ","); got != "address,appAccount" {
		t.Errorf("outlook_classic connect fields %s", got)
	}
	if secrets := module.AccountSecrets(man, calendar.KindOutlookClassic); len(secrets) != 0 {
		t.Errorf("secrets %v", secrets)
	}
	if fields, err := module.ValidateAccount(man, calendar.KindOutlookClassic, json.RawMessage(`{"appAccount":"00AB","address":"a@corp.test"}`)); err != nil || fields != nil {
		t.Errorf("outlook_classic account: %v %v", fields, err)
	}
	if fields, err := module.ValidateAccount(man, calendar.KindOutlookClassic, json.RawMessage(`{"appAccount":"not hex","address":"a@corp.test"}`)); err != nil || len(fields) == 0 {
		t.Errorf("a StoreID that is not hexadecimal: %v %v", fields, err)
	}
	if fields, err := module.ValidateAccount(man, calendar.KindAppleCalendar, json.RawMessage(`{"address":"Calendar"}`)); err != nil || fields != nil {
		t.Errorf("apple_calendar account: %v %v", fields, err)
	}
	acc, err := calendar.DecodeAccount("mac", "", calendar.KindAppleCalendar, json.RawMessage(`{"address":"Calendar"}`))
	if err != nil || acc.OAuth != nil || calendar.OAuthKind(acc.Kind) {
		t.Errorf("apple_calendar decoded %+v, %v", acc, err)
	}
}

func TestTheAppErrorsHaveTheirCodes(t *testing.T) {
	for err, want := range map[error]errcode.Code{
		calendar.ErrAutomationDenied:  errcode.CalendarAutomationDenied,
		calendar.ErrAppUnavailable:    errcode.CalendarAppUnavailable,
		calendar.ErrAppAccountMissing: errcode.CalendarAppAccountMissing,
	} {
		got := calendar.ErrorCode("mac", errors.Join(errors.New("wrapped"), err))
		if got == nil || got.Code != want || got.Params["account"] != "mac" {
			t.Errorf("%v: %+v", err, got)
		}
	}
}

func TestAnAppNotAvailableIsReportedAsSuch(t *testing.T) {
	d := calendar.Deps{
		Settings: func() ports.Settings {
			return settingsWith(map[string]ports.AccountConfig{"mac": {Kind: calendar.KindAppleCalendar, Config: json.RawMessage(`{"address":"Calendar"}`)}})
		},
		Open: map[string]func(calendar.Account) (calendar.Calendar, error){calendar.KindAppleCalendar: func(calendar.Account) (calendar.Calendar, error) {
			return nil, errors.New("never opened")
		}},
		Available: map[string]func() bool{calendar.KindAppleCalendar: func() bool { return false }},
		Now:       func() time.Time { return time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC) },
		Zone:      func() *time.Location { return time.UTC },
	}
	from := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	page, err := calendar.NewAgenda(d).Events(context.Background(), calendar.AgendaQuery{From: from, To: from.AddDate(0, 0, 1)})
	if err != nil || len(page.Errors) != 1 {
		t.Fatalf("page %+v, %v", page, err)
	}
	if code := page.Errors[0].Code(); code.Code != errcode.CalendarAppUnavailable || code.Params["account"] != "mac" {
		t.Errorf("code %+v", code)
	}
	for _, sentinel := range []error{calendar.ErrAutomationDenied, calendar.ErrAppUnavailable, calendar.ErrAppAccountMissing} {
		if got := calendar.Reason(errors.Join(sentinel, errors.New("the app said: secret"))); got != sentinel.Error() {
			t.Errorf("reason %q", got)
		}
	}
}
