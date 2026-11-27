package calendar_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

func TestManifestKindsHaveAConnectStep(t *testing.T) {
	man := calendar.Module{}.Manifest()
	if man.ID != calendar.ID || man.AccountKinds[calendar.KindGoogle] == nil || man.AccountKinds[calendar.KindMicrosoft] == nil {
		t.Fatalf("manifest %+v", man)
	}
	st := module.Resolve([]module.Module{calendar.Module{}}, ports.Settings{})[0]
	if st.Error != nil || st.Enabled {
		t.Errorf("status %+v", st)
	}
	if got := strings.Join(module.AccountConnectFields(man, calendar.KindMicrosoft), ","); got != "address,clientId,refreshtoken,tenant" {
		t.Errorf("microsoft connect fields %s", got)
	}
	if got := strings.Join(module.AccountConnectFields(man, calendar.KindGoogle), ","); got != "address,refreshtoken" {
		t.Errorf("google connect fields %s", got)
	}
	if fields, err := module.ValidateAccount(man, calendar.KindGoogle, json.RawMessage(`{"mailAccount":"perso","address":"a@gmail.test"}`)); err != nil || fields != nil {
		t.Errorf("google account: %v %v", fields, err)
	}
}

func settingsWith(accounts map[string]ports.AccountConfig) ports.Settings {
	return ports.Settings{Modules: map[string]ports.ModuleConfig{calendar.ID: {Accounts: accounts}}}
}

func TestAccountsDecodeTheOAuthKinds(t *testing.T) {
	s := settingsWith(map[string]ports.AccountConfig{
		"perso": {Kind: calendar.KindGoogle, Stamp: "0123456789abcdef", Config: json.RawMessage(`{"mailAccount":"perso","address":"a@gmail.test"}`)},
		"work":  {Kind: calendar.KindMicrosoft, Config: json.RawMessage(`{"mailAccount":"work","address":"a@contoso.test","clientId":"app","tenant":"contoso.test"}`)},
		"bad":   {Kind: calendar.KindGoogle, Config: json.RawMessage(`{"address":"a@gmail.test"}`)},
	})
	accs := calendar.Accounts(s)
	if len(accs) != 2 {
		t.Fatalf("accounts %+v", accs)
	}
	if a := accs[0]; a.ID != "perso" || a.Stamp != "0123456789abcdef" || a.Address != "a@gmail.test" ||
		a.OAuth.RefreshToken != "module/calendar/accounts/perso/refreshtoken" || a.OAuth.MailAccount != "perso" {
		t.Errorf("google %+v %+v", a, a.OAuth)
	}
	if a := accs[1]; a.OAuth.ClientID != "app" || a.OAuth.Tenant != "contoso.test" {
		t.Errorf("microsoft %+v", a.OAuth)
	}
	if _, err := calendar.DecodeAccount("x", "", "webcal", nil); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("unknown kind: %v", err)
	}
	if _, err := calendar.DecodeAccount("x", "", calendar.KindGoogle, json.RawMessage(`[`)); !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("unreadable: %v", err)
	}
}

func TestKindAvailableNeverOffersTheOAuthKinds(t *testing.T) {
	avail := calendar.KindAvailable(calendar.Deps{Available: map[string]func() bool{"app": func() bool { return false }}})
	if avail(calendar.KindGoogle) || avail(calendar.KindMicrosoft) || avail("app") || !avail("other") {
		t.Error("availability")
	}
}

func TestRefsAndOpaqueIDs(t *testing.T) {
	id, err := calendar.EncodeID(1, "cal", "ev:1.2")
	if err != nil {
		t.Fatal(err)
	}
	ref := calendar.Ref("perso", "0123456789abcdef", id)
	acc, stamp, got, err := calendar.ParseRef(ref)
	if err != nil || acc != "perso" || stamp != "0123456789abcdef" || got != id {
		t.Fatalf("parse %s: %s %s %s %v", ref, acc, stamp, got, err)
	}
	parts, err := calendar.DecodeID(got, 1, 2)
	if err != nil || parts[0] != "cal" || parts[1] != "ev:1.2" {
		t.Errorf("decode %v %v", parts, err)
	}
	if calendar.Ref("perso", "", "x") != "perso:x" {
		t.Error("ref without a stamp")
	}
	for _, bad := range []string{"", "perso", ":x", "perso:", ".s:x"} {
		if _, _, _, err := calendar.ParseRef(bad); !errors.Is(err, calendar.ErrInvalidRef) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := calendar.DecodeID(got, 1, 3); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("parts: %v", err)
	}
	if _, err := calendar.EncodeID(1, "a\x00b"); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Errorf("NUL: %v", err)
	}
	if _, err := calendar.EncodeID(1, strings.Repeat("x", 400)); !errors.Is(err, calendar.ErrInvalidEvent) {
		t.Errorf("too long: %v", err)
	}
}

func TestMatchText(t *testing.T) {
	e := calendar.Event{Title: "Team stand-up", Location: "Room 4", Description: "Daily",
		Organizer: calendar.Person{Name: "Alice", Address: "alice@x.test"},
		Attendees: []calendar.Person{{Name: "Bob Martin", Address: "bob@example.test"}}}
	for text, want := range map[string]bool{
		"": true, "stand-up": true, "ROOM": true, "martin daily": true, "bob@example": true, "alice": true,
		"carol": false, "team carol": false,
	} {
		if calendar.MatchText(e, text) != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
}

func TestErrorCodes(t *testing.T) {
	for err, code := range map[error]errcode.Code{
		calendar.ErrUnknownAccount:  errcode.CalendarUnknownAccount,
		calendar.ErrInvalidAccount:  errcode.CalendarInvalidAccount,
		calendar.ErrNoClient:        errcode.CalendarNoClient,
		oauth.ErrInvalidAccount:     errcode.CalendarInvalidAccount,
		calendar.ErrAccountMismatch: errcode.CalendarAccountMismatch,
		calendar.ErrScopeMissing:    errcode.CalendarScopeMissing,
		calendar.ErrAccountIDTaken:  errcode.CalendarAccountIDTaken,
		oauth.ErrSignInDenied:       errcode.CalendarSignInDenied,
		oauth.ErrSignInTimeout:      errcode.CalendarSignInTimeout,
		oauth.ErrAuthFailed:         errcode.CalendarAuthFailed,
		oauth.ErrTLS:                errcode.CalendarTLS,
		oauth.ErrUnreachable:        errcode.CalendarUnreachable,
		calendar.ErrReadOnly:        errcode.CalendarReadOnly,
	} {
		got := calendar.ErrorCode("perso", fmt.Errorf("x: %w", err))
		if got == nil || got.Code != code || got.Params["account"] != "perso" {
			t.Errorf("%v: %+v", err, got)
		}
	}
	for err, code := range map[error]errcode.Code{
		calendar.ErrEventNotFound: errcode.CalendarEventNotFound, calendar.ErrEventChanged: errcode.CalendarEventChanged,
	} {
		if got := calendar.ErrorCode("perso", err); got == nil || got.Code != code || len(got.Params) != 0 {
			t.Errorf("%v: %+v", err, got)
		}
	}
	if calendar.ErrorCode("perso", nil) != nil || calendar.ErrorCode("perso", errors.New("x")) != nil {
		t.Error("an error without a code")
	}
	if !errors.Is(calendar.FromOAuth(oauth.ErrInvalidAccount), calendar.ErrInvalidAccount) {
		t.Error("invalid account")
	}
}

// fakeCalendar is a Calendar of two events: an occurrence and its series.
type fakeCalendar struct{ calendar.Calendar }

func (fakeCalendar) Get(_ context.Context, id calendar.EventID) (calendar.Event, error) {
	switch id {
	case "occ":
		return calendar.Event{ID: "occ", SeriesID: "series", Version: "v-occ"}, nil
	case "series":
		return calendar.Event{ID: "series", Version: "v-series"}, nil
	}
	return calendar.Event{}, calendar.ErrEventNotFound
}

func TestResolve(t *testing.T) {
	ctx := context.Background()
	if e, err := calendar.Resolve(ctx, fakeCalendar{}, "occ", calendar.ApplySeries); err != nil || e.ID != "series" {
		t.Errorf("series: %+v %v", e, err)
	}
	if e, err := calendar.Resolve(ctx, fakeCalendar{}, "occ", calendar.ApplyOccurrence); err != nil || e.Version != "v-occ" {
		t.Errorf("occurrence: %+v %v", e, err)
	}
	if _, err := calendar.Resolve(ctx, fakeCalendar{}, "gone", calendar.ApplySeries); !errors.Is(err, calendar.ErrEventNotFound) {
		t.Errorf("gone: %v", err)
	}
}

func TestConnectorChecksTheCandidateBeforeAnySignIn(t *testing.T) {
	signedIn := 0
	settings := settingsWith(map[string]ports.AccountConfig{"taken": {Kind: "caldav"}})
	d := calendar.Deps{
		Settings: func() ports.Settings { return settings },
		Connected: func() []calendar.Identity {
			return []calendar.Identity{
				{MailAccount: "perso", Kind: calendar.KindGoogle, Address: "a@gmail.test"},
				{MailAccount: "taken", Kind: calendar.KindGoogle, Address: "t@gmail.test"},
			}
		},
		Connect: map[string]calendar.ConnectFunc{calendar.KindGoogle: func(_ context.Context, r calendar.ConnectRequest) ([]module.Identity, error) {
			signedIn++
			if r.Mail.Address == "fail@gmail.test" {
				return nil, oauth.ErrSignInTimeout
			}
			return []module.Identity{{Address: r.Mail.Address}}, nil
		}},
	}
	c := calendar.NewAccountConnector(d)
	ctx := context.Background()
	cfg := func(id string) json.RawMessage { return json.RawMessage(`{"mailAccount":"` + id + `"}`) }
	ids, err := c.ConnectAccount(ctx, "perso", calendar.KindGoogle, cfg("perso"), nil)
	if err != nil || len(ids) != 1 || ids[0].Address != "a@gmail.test" {
		t.Fatalf("perso: %+v %v", ids, err)
	}
	for _, c2 := range []struct {
		id, kind string
		cfg      json.RawMessage
		code     errcode.Code
	}{
		{"taken", calendar.KindGoogle, cfg("taken"), errcode.CalendarAccountIDTaken},
		{"nobody", calendar.KindGoogle, cfg("nobody"), errcode.CalendarUnknownAccount},
		{"perso", calendar.KindMicrosoft, cfg("perso"), errcode.CalendarInvalidAccount},
		{"perso", calendar.KindGoogle, cfg("other"), errcode.CalendarUnknownAccount},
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
	d.Connected = func() []calendar.Identity {
		return []calendar.Identity{{MailAccount: "perso", Kind: calendar.KindGoogle, Address: "fail@gmail.test"}}
	}
	_, err = calendar.NewAccountConnector(d).ConnectAccount(ctx, "perso", calendar.KindGoogle, cfg("perso"), nil)
	var coded *errcode.Error
	if !errors.As(err, &coded) || coded.Code != errcode.CalendarSignInTimeout || coded.Params["account"] != "perso" {
		t.Errorf("timeout: %v", err)
	}
	for in, code := range map[error]errcode.Code{
		context.Canceled: errcode.Cancelled, context.DeadlineExceeded: errcode.CalendarUnreachable, errors.New("x"): errcode.Internal,
	} {
		d.Connect[calendar.KindGoogle] = func(context.Context, calendar.ConnectRequest) ([]module.Identity, error) { return nil, in }
		d.Connected = func() []calendar.Identity {
			return []calendar.Identity{{MailAccount: "perso", Kind: calendar.KindGoogle}}
		}
		_, err := calendar.NewAccountConnector(d).ConnectAccount(ctx, "perso", calendar.KindGoogle, cfg("perso"), nil)
		if !errors.As(err, &coded) || coded.Code != code {
			t.Errorf("%v: %v", in, err)
		}
	}
	if _, ok := (calendar.Deps{}).Candidate("perso"); ok {
		t.Error("a candidate without Connected")
	}
}
