package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/calapp"
	"github.com/easycraft/kleia/internal/modules/calendar/calapp/calapptest"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

func TestCalendarDepsOfferTheCalendarAppsDetected(t *testing.T) {
	d := calendarDeps(func() ports.Settings { return ports.Settings{} }, readOnlyKeychain{}, oauth.NewCache(), func(string) error { return nil })
	for _, kind := range []string{calendar.KindAppleCalendar, calendar.KindOutlookClassic} {
		if d.Open[kind] == nil || d.OpenEditor[kind] == nil || d.Connect[kind] == nil || d.Available[kind] == nil {
			t.Errorf("%s not wired", kind)
		}
		if d.Available[kind]() != calapp.Detect()[kind] {
			t.Errorf("%s: not detected", kind)
		}
	}
	app := calapptest.New(calendar.KindOutlookClassic)
	app.AddAccount(calapptest.Account{ID: "00AB", Address: "alice@corp.test"})
	detected := map[string]bool{calendar.KindOutlookClassic: true}
	withCalendarApps(&d, map[string]calapp.Bridge{calendar.KindOutlookClassic: app, calendar.KindAppleCalendar: app}, func() map[string]bool { return detected })
	if !calendar.KindAvailable(d)(calendar.KindOutlookClassic) || calendar.KindAvailable(d)(calendar.KindAppleCalendar) {
		t.Error("the kinds offered are not those detected")
	}
	ids, err := d.Connect[calendar.KindOutlookClassic](context.Background(), calendar.ConnectRequest{})
	if err != nil || len(ids) != 1 || ids[0].Address != "alice@corp.test" {
		t.Errorf("connect %+v, %v", ids, err)
	}
	acc := calendar.Account{Kind: calendar.KindAppleCalendar, Config: json.RawMessage(`{"address":"Calendar"}`)}
	if _, err := d.Open[calendar.KindAppleCalendar](acc); !errors.Is(err, calendar.ErrAppUnavailable) {
		t.Errorf("an app not detected: %v", err)
	}
}
