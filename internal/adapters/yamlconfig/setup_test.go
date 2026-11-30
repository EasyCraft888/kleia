package yamlconfig_test

import (
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestSetupAbsentIsNeverCompleted(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) != 0 || settings.Setup.Completed() {
		t.Fatalf("%v %+v", problems, settings.Setup)
	}
	data, _ := yamlconfig.Marshal(settings)
	if strings.Contains(string(data), "setup") {
		t.Errorf("setup written:\n%s", data)
	}
}

func TestSetupRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.Setup = ports.SetupSettings{CompletedAt: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "completed_at: \"2026-11-26T09:00:00Z\"") {
		t.Errorf("date not written:\n%s", data)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || !got.Setup.CompletedAt.Equal(settings.Setup.CompletedAt) {
		t.Fatalf("%v %+v\n%s", problems, got.Setup, data)
	}
}

func TestSetupInvalidDate(t *testing.T) {
	if _, problems := yamlconfig.Parse([]byte("version: 1\nsetup:\n  completed_at: yesterday\n")); len(problems) == 0 {
		t.Error("accepted")
	}
}
