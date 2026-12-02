package yamlconfig_test

import (
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestDocumentsRoundTrip(t *testing.T) {
	when := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	written := yamlconfig.Defaults()
	written.Documents = ports.DocumentAnalysisSettings{
		Provider:    ports.KleiaToolkit,
		ConsentedAt: map[string]time.Time{ports.KleiaToolkit: when},
	}
	data, err := yamlconfig.Marshal(written)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 {
		t.Fatalf("problems %v\n%s", problems, data)
	}
	settings := got.Documents
	if settings.Provider != ports.KleiaToolkit || !settings.ConsentedAt[ports.KleiaToolkit].Equal(when) || len(settings.ConsentedAt) != 1 {
		t.Fatalf("documents %+v\n%s", settings, data)
	}
	// The toolkit chosen on this computer writes no consent.
	written.Documents.ConsentedAt = nil
	data, _ = yamlconfig.Marshal(written)
	if got, problems := yamlconfig.Parse(data); len(problems) != 0 || got.Documents.Provider != ports.KleiaToolkit || strings.Contains(string(data), "consented") {
		t.Errorf("problems %v, documents %+v\n%s", problems, got.Documents, data)
	}
	// Settings with no reader and no consent write no section.
	data, _ = yamlconfig.Marshal(yamlconfig.Defaults())
	if strings.Contains(string(data), "documents") {
		t.Errorf("default settings:\n%s", data)
	}
}

func TestDocumentsValidation(t *testing.T) {
	for name, testCase := range map[string]struct{ yaml, mention string }{
		"unknown provider": {"documents:\n  provider: cloud_ocr\n", "documents.provider"},
		"bad date":         {"documents:\n  consented:\n    kleia_toolkit: yesterday\n", "consented.kleia_toolkit"},
	} {
		_, problems := yamlconfig.Parse([]byte("version: 1\n" + testCase.yaml))
		if len(problems) != 1 || !strings.Contains(problems[0], testCase.mention) {
			t.Errorf("%s: problems %v, want one naming %q", name, problems, testCase.mention)
		}
	}
}
