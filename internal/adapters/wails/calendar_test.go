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
func newCalendar(t *testing.T, connect calendar.ConnectFunc) (*wails.CalendarService, func() ports.Settings, memorySecrets) {
	t.Helper()
	var service *wails.SettingsService
	var current func() ports.Settings
	dependencies := calendar.Deps{
		Settings:  func() ports.Settings { return current() },
		Connected: func() []calendar.Identity { return calendarCandidates },
		Connect:   map[string]calendar.ConnectFunc{calendar.KindGoogle: connect, calendar.KindMicrosoft: connect},
	}
	service, store, secrets, _ := newSettingsWith(t, connectCatalog{
		manifests: manifests{calendar.Module{}.Manifest()}, connector: calendar.NewAccountConnector(dependencies),
	})
	current = store.Current
	return wails.NewCalendarService(service, dependencies.Connected, nil), store.Current, secrets
}

// signIn reports the candidate's address and the fields a real sign-in
// fills in.
func signIn(_ context.Context, request calendar.ConnectRequest) ([]module.Identity, error) {
	config := map[string]json.RawMessage{}
	config["address"], _ = json.Marshal(request.Mail.Address)
	if request.Mail.ClientID != "" {
		config["clientId"], _ = json.Marshal(request.Mail.ClientID)
		config["tenant"], _ = json.Marshal(request.Mail.Tenant)
	}
	return []module.Identity{{Address: request.Mail.Address, Config: config, Secrets: map[string]string{"refreshtoken": "rt-" + request.AccountID}}}, nil
}

func TestTheCalendarOfAConnectedAccountTurnsOnAndOff(t *testing.T) {
	ctx := context.Background()
	service, settings, secrets := newCalendar(t, signIn)
	views := service.Accounts(ctx)
	if len(views) != 2 || views[0].On || views[1].On || views[0].Kind != calendar.KindGoogle {
		t.Fatalf("off by default: %+v", views)
	}
	for _, id := range []string{"perso", "work"} {
		if err := service.TurnOn(ctx, id); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	account := settings().Modules[calendar.ID].Accounts["work"]
	var fields map[string]string
	_ = json.Unmarshal(account.Config, &fields)
	if account.Kind != calendar.KindMicrosoft || account.Stamp == "" || fields["mailAccount"] != "work" || fields["clientId"] != "app" ||
		fields["tenant"] != "contoso.test" || fields["address"] != "alice@contoso.test" || fields["refreshtoken"] != "" {
		t.Errorf("work: %+v %s", account, account.Config)
	}
	if secrets["module/calendar/accounts/perso/refreshtoken"] != "rt-perso" || len(secrets) != 2 {
		t.Errorf("keychain %v", secrets)
	}
	if views := service.Accounts(ctx); !views[0].On || !views[1].On || views[0].Error != nil {
		t.Errorf("on: %+v", views)
	}
	if err := service.TurnOn(ctx, "perso"); err != nil {
		t.Errorf("again: %v", err)
	}
	if err := service.TurnOff(ctx, "perso"); err != nil {
		t.Fatal(err)
	}
	if _, ok := settings().Modules[calendar.ID].Accounts["perso"]; ok || secrets["module/calendar/accounts/perso/refreshtoken"] != "" {
		t.Errorf("off: %v %v", settings().Modules[calendar.ID].Accounts, secrets)
	}
	if err := service.TurnOff(ctx, "perso"); err != nil {
		t.Errorf("off again: %v", err)
	}
}

func TestTurningOnIsRefusedWithTheCalendarCodes(t *testing.T) {
	ctx := context.Background()
	service, _, secrets := newCalendar(t, func(context.Context, calendar.ConnectRequest) ([]module.Identity, error) {
		return nil, calendar.ErrScopeMissing
	})
	for id, want := range map[string]errcode.Code{"perso": errcode.CalendarScopeMissing, "nobody": errcode.CalendarUnknownAccount} {
		err := service.TurnOn(ctx, id)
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
	service, settings, secrets := newCalendar(t, signIn)
	if err := service.TurnOn(ctx, "perso"); err != nil {
		t.Fatal(err)
	}
	old := settings().Modules[calendar.ID].Accounts["perso"]
	// The email account perso is deleted and connected again for bob.
	calendarCandidates[0].Address = "Bob@gmail.test"
	t.Cleanup(func() { calendarCandidates[0].Address = "alice@gmail.test" })
	views := service.Accounts(ctx)
	if view := views[0]; view.On || view.Error == nil || view.Error.Code != errcode.CalendarAccountMismatch || view.Error.Params["account"] != "perso" ||
		view.Address != "Bob@gmail.test" {
		t.Fatalf("stale: %+v", view)
	}
	secrets["module/calendar/accounts/perso/refreshtoken"] = "alice-token"
	if err := service.TurnOn(ctx, "perso"); err != nil {
		t.Fatal(err)
	}
	account := settings().Modules[calendar.ID].Accounts["perso"]
	var fields map[string]string
	_ = json.Unmarshal(account.Config, &fields)
	if fields["address"] != "Bob@gmail.test" || account.Stamp == old.Stamp || secrets["module/calendar/accounts/perso/refreshtoken"] != "rt-perso" {
		t.Errorf("replaced: %+v %s %v", account, account.Config, secrets)
	}
	if view := service.Accounts(ctx)[0]; !view.On || view.Error != nil {
		t.Errorf("on again: %+v", view)
	}
	// The same address in another case is the same account.
	calendarCandidates[0].Address = "BOB@GMAIL.TEST"
	if view := service.Accounts(ctx)[0]; !view.On || view.Error != nil {
		t.Errorf("case: %+v", view)
	}
}
