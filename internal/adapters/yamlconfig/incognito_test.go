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
	for name, doc := range map[string]string{"no section": "version: 1\n", "empty section": "incognito: {}\n"} {
		s, problems := yamlconfig.Parse([]byte(doc))
		if len(problems) != 0 || s.Incognito != allOn {
			t.Errorf("%s: %v %+v", name, problems, s.Incognito)
		}
	}
}

func TestIncognitoPartialSection(t *testing.T) {
	s, problems := yamlconfig.Parse([]byte("incognito:\n  history: false\n"))
	want := ports.IncognitoSettings{AuditLog: true, History: false, Logs: true}
	if len(problems) != 0 || s.Incognito != want {
		t.Errorf("%v %+v", problems, s.Incognito)
	}
}

func TestIncognitoRoundTrip(t *testing.T) {
	s := yamlconfig.Defaults()
	data, err := yamlconfig.Marshal(s)
	if err != nil || strings.Contains(string(data), "incognito") {
		t.Fatalf("defaults write no section: %v\n%s", err, data)
	}
	s.Incognito = ports.IncognitoSettings{AuditLog: false, History: true, Logs: false}
	data, err = yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Incognito != s.Incognito {
		t.Fatalf("%v %+v\n%s", problems, got.Incognito, data)
	}
}

func TestIncognitoValidation(t *testing.T) {
	for name, doc := range map[string]string{
		"unknown key":   "incognito:\n  journal: false\n",
		"not a boolean": "incognito:\n  logs: maybe\n",
	} {
		if _, problems := yamlconfig.Parse([]byte(doc)); len(problems) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}
