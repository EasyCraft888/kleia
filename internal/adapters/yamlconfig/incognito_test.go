package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

var allOn = ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}

func TestIncognitoDefaults(t *testing.T) {
	if got := yamlconfig.Defaults().Incognito; got != allOn {
		t.Errorf("defaults %+v", got)
	}
	for name, document := range map[string]string{"no section": "version: 1\n", "empty section": "incognito: {}\n"} {
		settings, problems := yamlconfig.Parse([]byte(document))
		if len(problems) != 0 || settings.Incognito != allOn {
			t.Errorf("%s: %v %+v", name, problems, settings.Incognito)
		}
	}
}

func TestIncognitoPartialSection(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("incognito:\n  history: false\n"))
	want := ports.IncognitoSettings{AuditLog: true, History: false, Logs: true}
	if len(problems) != 0 || settings.Incognito != want {
		t.Errorf("%v %+v", problems, settings.Incognito)
	}
}

func TestIncognitoRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	data, err := yamlconfig.Marshal(settings)
	if err != nil || strings.Contains(string(data), "incognito") {
		t.Fatalf("defaults write no section: %v\n%s", err, data)
	}
	settings.Incognito = ports.IncognitoSettings{AuditLog: false, History: true, Logs: false}
	data, err = yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Incognito != settings.Incognito {
		t.Fatalf("%v %+v\n%s", problems, got.Incognito, data)
	}
}

func TestIncognitoValidation(t *testing.T) {
	for name, document := range map[string]string{
		"unknown key":   "incognito:\n  journal: false\n",
		"not a boolean": "incognito:\n  logs: maybe\n",
	} {
		if _, problems := yamlconfig.Parse([]byte(document)); len(problems) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}
