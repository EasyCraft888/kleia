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
	at := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	s := yamlconfig.Defaults()
	s.Documents = ports.DocumentAnalysisSettings{
		Routes:      map[ports.DocumentType][]string{ports.DocumentPDF: {"cloud", "reader"}},
		ConsentedAt: map[string]time.Time{"cloud": at},
	}
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 {
		t.Fatalf("problems %v\n%s", problems, data)
	}
	d := got.Documents
	if !slices.Equal(d.Routes[ports.DocumentPDF], []string{"cloud", "reader"}) || len(d.Routes) != len(ports.DocumentTypes()) ||
		len(d.Routes[ports.DocumentOffice]) != 0 || !d.ConsentedAt["cloud"].Equal(at) {
		t.Fatalf("documents %+v\n%s", d, data)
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
	s := yamlconfig.Defaults()
	s.Documents.Routes = map[ports.DocumentType][]string{}
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Documents.Routes == nil || len(got.Documents.Table()[ports.DocumentPDF]) != 0 {
		t.Errorf("%v %+v\n%s", problems, got.Documents, data)
	}
}

func TestDocumentsValidation(t *testing.T) {
	for name, c := range map[string]struct{ yaml, mention string }{
		"unknown type": {"documents:\n  routes:\n    scans: [reader]\n", "scans"},
		"empty id":     {"documents:\n  routes:\n    pdf: ['']\n", "pdf[0]"},
		"listed twice": {"documents:\n  routes:\n    pdf: [a, a]\n", "twice"},
		"bad date":     {"documents:\n  consented:\n    cloud: yesterday\n", "consented.cloud"},
	} {
		_, problems := yamlconfig.Parse([]byte("version: 1\n" + c.yaml))
		if len(problems) != 1 || !strings.Contains(problems[0], c.mention) {
			t.Errorf("%s: problems %v, want one naming %q", name, problems, c.mention)
		}
	}
}
