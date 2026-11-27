package wails_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

var calendarCandidates = []calendar.Identity{
	{MailAccount: "perso", Kind: calendar.KindGoogle, Address: "alice@gmail.test"},
	{MailAccount: "work", Kind: calendar.KindMicrosoft, Address: "alice@contoso.test", ClientID: "app", Tenant: "contoso.test"},
}

// newCalendar is Settings › Calendar on the real calendar connector, the
// sign-in faked by connect.
func newCalendar(t *testing.T, connect calendar.ConnectFunc) (*wails.CalendarService, func() ports.Settings, memSecrets) {
	t.Helper()
	var svc *wails.SettingsService
	var current func() ports.Settings
	d := calendar.Deps{
		Settings:  func() ports.Settings { return current() },
		Connected: func() []calendar.Identity { return calendarCandidates },
		Connect:   map[string]calendar.ConnectFunc{calendar.KindGoogle: connect, calendar.KindMicrosoft: connect},
	}
	svc, store, secrets, _ := newSettingsWith(t, connectCatalog{
		manifests: manifests{calendar.Module{}.Manifest()}, connector: calendar.NewAccountConnector(d),
	})
	current = store.Current
	return wails.NewCalendarService(svc, d.Connected, nil), store.Current, secrets
}

// signIn reports the candidate's address and the fields a real sign-in
// fills in.
func signIn(_ context.Context, r calendar.ConnectRequest) ([]module.Identity, error) {
	cfg := map[string]json.RawMessage{}
	cfg["address"], _ = json.Marshal(r.Mail.Address)
	if r.Mail.ClientID != "" {
		cfg["clientId"], _ = json.Marshal(r.Mail.ClientID)
		cfg["tenant"], _ = json.Marshal(r.Mail.Tenant)
	}
	return []module.Identity{{Address: r.Mail.Address, Config: cfg, Secrets: map[string]string{"refreshtoken": "rt-" + r.AccountID}}}, nil
}

func TestTheCalendarOfAConnectedAccountTurnsOnAndOff(t *testing.T) {
	ctx := context.Background()
	svc, settings, secrets := newCalendar(t, signIn)
	views := svc.Accounts(ctx)
	if len(views) != 2 || views[0].On || views[1].On || views[0].Kind != calendar.KindGoogle {
		t.Fatalf("off by default: %+v", views)
	}
	for _, id := range []string{"perso", "work"} {
		if err := svc.TurnOn(ctx, id); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	acc := settings().Modules[calendar.ID].Accounts["work"]
	var c map[string]string
	_ = json.Unmarshal(acc.Config, &c)
	if acc.Kind != calendar.KindMicrosoft || acc.Stamp == "" || c["mailAccount"] != "work" || c["clientId"] != "app" ||
		c["tenant"] != "contoso.test" || c["address"] != "alice@contoso.test" || c["refreshtoken"] != "" {
		t.Errorf("work: %+v %s", acc, acc.Config)
	}
	if secrets["module/calendar/accounts/perso/refreshtoken"] != "rt-perso" || len(secrets) != 2 {
		t.Errorf("keychain %v", secrets)
	}
	if views := svc.Accounts(ctx); !views[0].On || !views[1].On || views[0].Error != nil {
		t.Errorf("on: %+v", views)
	}
	if err := svc.TurnOn(ctx, "perso"); err != nil {
		t.Errorf("again: %v", err)
	}
	if err := svc.TurnOff(ctx, "perso"); err != nil {
		t.Fatal(err)
	}
	if _, ok := settings().Modules[calendar.ID].Accounts["perso"]; ok || secrets["module/calendar/accounts/perso/refreshtoken"] != "" {
		t.Errorf("off: %v %v", settings().Modules[calendar.ID].Accounts, secrets)
	}
	if err := svc.TurnOff(ctx, "perso"); err != nil {
		t.Errorf("off again: %v", err)
	}
}

func TestTurningOnIsRefusedWithTheCalendarCodes(t *testing.T) {
	ctx := context.Background()
	svc, _, secrets := newCalendar(t, func(context.Context, calendar.ConnectRequest) ([]module.Identity, error) {
		return nil, calendar.ErrScopeMissing
	})
	for id, want := range map[string]errcode.Code{"perso": errcode.CalendarScopeMissing, "nobody": errcode.CalendarUnknownAccount} {
		err := svc.TurnOn(ctx, id)
		if got, _ := errcode.As(err); got == nil || got.Code != want || got.Params["account"] != id {
			t.Errorf("%s: %v", id, err)
		}
	}
	if len(secrets) != 0 {
		t.Errorf("keychain %v", secrets)
	}
	empty, _, _ := newCalendar(t, func(context.Context, calendar.ConnectRequest) ([]module.Identity, error) { return nil, nil })
	if err := empty.TurnOn(ctx, "perso"); code(err) != errcode.CalendarAccountMismatch {
		t.Errorf("no identity: %v", err)
	}
	if views := wails.NewCalendarService(nil, nil, nil); views == nil {
		t.Error("no service")
	}
}

func TestACalendarHeldForAnotherAddressIsShownMismatchedAndSignedInAgain(t *testing.T) {
	ctx := context.Background()
	svc, settings, secrets := newCalendar(t, signIn)
	if err := svc.TurnOn(ctx, "perso"); err != nil {
		t.Fatal(err)
	}
	old := settings().Modules[calendar.ID].Accounts["perso"]
	// The email account perso is deleted and connected again for bob.
	calendarCandidates[0].Address = "Bob@gmail.test"
	t.Cleanup(func() { calendarCandidates[0].Address = "alice@gmail.test" })
	views := svc.Accounts(ctx)
	if v := views[0]; v.On || v.Error == nil || v.Error.Code != errcode.CalendarAccountMismatch || v.Error.Params["account"] != "perso" ||
		v.Address != "Bob@gmail.test" {
		t.Fatalf("stale: %+v", v)
	}
	secrets["module/calendar/accounts/perso/refreshtoken"] = "alice-token"
	if err := svc.TurnOn(ctx, "perso"); err != nil {
		t.Fatal(err)
	}
	acc := settings().Modules[calendar.ID].Accounts["perso"]
	var c map[string]string
	_ = json.Unmarshal(acc.Config, &c)
	if c["address"] != "Bob@gmail.test" || acc.Stamp == old.Stamp || secrets["module/calendar/accounts/perso/refreshtoken"] != "rt-perso" {
		t.Errorf("replaced: %+v %s %v", acc, acc.Config, secrets)
	}
	if v := svc.Accounts(ctx)[0]; !v.On || v.Error != nil {
		t.Errorf("on again: %+v", v)
	}
	// The same address in another case is the same account.
	calendarCandidates[0].Address = "BOB@GMAIL.TEST"
	if v := svc.Accounts(ctx)[0]; !v.On || v.Error != nil {
		t.Errorf("case: %+v", v)
	}
}
