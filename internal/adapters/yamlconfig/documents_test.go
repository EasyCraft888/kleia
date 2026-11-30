package yamlconfig_test

import (
	"slices"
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
		Routes:      map[ports.DocumentType][]string{ports.DocumentPDF: {"cloud", "reader"}},
		ConsentedAt: map[string]time.Time{"cloud": when},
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
	if !slices.Equal(settings.Routes[ports.DocumentPDF], []string{"cloud", "reader"}) || len(settings.Routes) != len(ports.DocumentTypes()) ||
		len(settings.Routes[ports.DocumentOffice]) != 0 || !settings.ConsentedAt["cloud"].Equal(when) {
		t.Fatalf("documents %+v\n%s", settings, data)
	}
	// The default table with no consent writes no section.
	data, _ = yamlconfig.Marshal(yamlconfig.Defaults())
	if strings.Contains(string(data), "documents") {
		t.Errorf("default settings:\n%s", data)
	}
}

// A table with no module at all is written, and not read back as the
// default one.
func TestDocumentsEmptyTableStaysEmpty(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.Documents.Routes = map[ports.DocumentType][]string{}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Documents.Routes == nil || len(got.Documents.Table()[ports.DocumentPDF]) != 0 {
		t.Errorf("%v %+v\n%s", problems, got.Documents, data)
	}
}

func TestDocumentsValidation(t *testing.T) {
	for name, testCase := range map[string]struct{ yaml, mention string }{
		"unknown type": {"documents:\n  routes:\n    scans: [reader]\n", "scans"},
		"empty id":     {"documents:\n  routes:\n    pdf: ['']\n", "pdf[0]"},
		"listed twice": {"documents:\n  routes:\n    pdf: [a, a]\n", "twice"},
		"bad date":     {"documents:\n  consented:\n    cloud: yesterday\n", "consented.cloud"},
	} {
		_, problems := yamlconfig.Parse([]byte("version: 1\n" + testCase.yaml))
		if len(problems) != 1 || !strings.Contains(problems[0], testCase.mention) {
			t.Errorf("%s: problems %v, want one naming %q", name, problems, testCase.mention)
		}
	}
}
