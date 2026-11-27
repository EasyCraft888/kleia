package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

type readOnlyKeychain struct{ emptyKeychain }

func (readOnlyKeychain) Set(context.Context, ports.SecretRef, string) error { return nil }

func TestCalendarCandidatesAreTheGmailAndOutlookAccounts(t *testing.T) {
	s := ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {Accounts: map[string]ports.AccountConfig{
		"perso": {Kind: email.KindGmail, Config: json.RawMessage(`{"address":"a@gmail.test"}`)},
		"work":  {Kind: email.KindOutlook, Config: json.RawMessage(`{"address":"a@contoso.test","clientId":"app","tenant":"contoso.test"}`)},
	}}}}
	got := calendarCandidates(s, true)
	if len(got) != 2 || got[0] != (calendar.Identity{MailAccount: "perso", Kind: calendar.KindGoogle, Address: "a@gmail.test"}) ||
		got[1] != (calendar.Identity{MailAccount: "work", Kind: calendar.KindMicrosoft, Address: "a@contoso.test", ClientID: "app", Tenant: "contoso.test"}) {
		t.Errorf("candidates %+v", got)
	}
	if got := calendarCandidates(s, false); len(got) != 1 || got[0].Kind != calendar.KindMicrosoft {
		t.Errorf("without Kleia's Google client: %+v", got)
	}
}

func TestCalendarDepsOpenEveryKind(t *testing.T) {
	d := calendarDeps(func() ports.Settings { return ports.Settings{} }, readOnlyKeychain{}, oauth.NewCache(), func(string) error { return nil })
	acc := calendar.Account{ID: "work", Kind: calendar.KindMicrosoft, OAuth: &calendar.OAuthAccount{ClientID: "app", RefreshToken: "module/calendar/accounts/work/refreshtoken"}}
	if _, err := d.Open[calendar.KindMicrosoft](acc); err != nil {
		t.Errorf("microsoft: %v", err)
	}
	if _, err := d.OpenEditor[calendar.KindMicrosoft](acc); err != nil {
		t.Errorf("microsoft editor: %v", err)
	}
	for kind, open := range d.Open {
		if !calendar.OAuthKind(kind) {
			continue
		}
		if _, err := open(calendar.Account{Kind: kind}); !errors.Is(err, calendar.ErrInvalidAccount) {
			t.Errorf("%s without OAuth: %v", kind, err)
		}
	}
	for kind, open := range d.OpenEditor {
		if !calendar.OAuthKind(kind) {
			continue
		}
		if _, err := open(calendar.Account{Kind: kind}); !errors.Is(err, calendar.ErrInvalidAccount) {
			t.Errorf("%s editor without OAuth: %v", kind, err)
		}
	}
	google := calendar.Account{ID: "perso", Kind: calendar.KindGoogle, OAuth: &calendar.OAuthAccount{RefreshToken: "module/calendar/accounts/perso/refreshtoken"}}
	if _, err := d.Open[calendar.KindGoogle](google); googleClientID == "" && !errors.Is(err, calendar.ErrInvalidAccount) {
		t.Errorf("google without Kleia's client: %v", err)
	}
	if d.Connect[calendar.KindGoogle] == nil || d.Connect[calendar.KindMicrosoft] == nil || d.Connected() != nil || d.Now().IsZero() || d.Zone() == nil {
		t.Error("deps")
	}
	if p := microsoftCalendarProvider(""); len(p.Scopes) != 3 || p.Scopes[2] != "Calendars.ReadWrite" {
		t.Errorf("microsoft scopes %v", p.Scopes)
	}
	if p := googleCalendarProvider(); len(p.Scopes) != 2 {
		t.Errorf("google scopes %v", p.Scopes)
	}
}

func TestUserZone(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")
	if z := userZone(); z.String() != "Asia/Tokyo" {
		t.Errorf("TZ: %s", z)
	}
	t.Setenv("TZ", "Nowhere/Else")
	if z := userZone(); z == nil {
		t.Error("no zone")
	}
	if loc, ok := zoneOfLink("/var/db/timezone/zoneinfo/Europe/Paris"); !ok || loc.String() != "Europe/Paris" {
		t.Errorf("link: %v %v", loc, ok)
	}
	for _, bad := range []string{"/etc/elsewhere", "/usr/share/zoneinfo/Not/AZone"} {
		if _, ok := zoneOfLink(bad); ok {
			t.Errorf("%s", bad)
		}
	}
	if loc, ok := zoneOfWindowsName("Romance Standard Time\x00"); !ok || loc.String() != "Europe/Paris" {
		t.Errorf("registry: %v %v", loc, ok)
	}
	if _, ok := zoneOfWindowsName("Mars Standard Time"); ok {
		t.Error("an unknown Windows zone")
	}
}
