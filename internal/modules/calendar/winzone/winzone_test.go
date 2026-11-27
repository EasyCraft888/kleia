package winzone

import (
	"testing"
	"time"
)

func TestEveryZoneOfTheTableLoads(t *testing.T) {
	if len(zones) < 130 {
		t.Fatalf("%d zones", len(zones))
	}
	for w, z := range zones {
		if _, err := time.LoadLocation(z); err != nil {
			t.Errorf("%s → %s: %v", w, z, err)
		}
	}
}

func TestIANA(t *testing.T) {
	for in, want := range map[string]string{
		"W. Europe Standard Time":        "Europe/Berlin",
		"romance standard time":          "Europe/Paris",
		" Pacific Standard Time ":        "America/Los_Angeles",
		"Pacific Standard Time (Mexico)": "America/Tijuana",
		"UTC":                            "Etc/UTC",
		"Europe/Paris":                   "Europe/Paris",
	} {
		if got, ok := IANA(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "Mars Standard Time", "Nowhere/Land"} {
		if got, ok := IANA(in); ok {
			t.Errorf("%q: %q", in, got)
		}
	}
	if loc, ok := Location("Tokyo Standard Time"); !ok || loc.String() != "Asia/Tokyo" {
		t.Errorf("location %v %v", loc, ok)
	}
	if _, ok := Location("Mars Standard Time"); ok {
		t.Error("an unknown zone")
	}
}
