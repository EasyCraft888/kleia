package ports_test

import (
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func TestDocumentAnalysisZeroIsTheEmptyDefaultTable(t *testing.T) {
	var d ports.DocumentAnalysisSettings
	table := d.Table()
	if table == nil || len(table) != 0 {
		t.Fatalf("zero table %v, want empty: no module for any type", table)
	}
	table[ports.DocumentPDF] = []string{"changed"}
	if len((ports.DocumentAnalysisSettings{}).Table()) != 0 {
		t.Error("the default table is shared")
	}
}

func TestDocumentAnalysisCloneIsIndependent(t *testing.T) {
	orig := ports.Settings{Documents: ports.DocumentAnalysisSettings{
		Routes:      map[ports.DocumentType][]string{ports.DocumentPDF: {"a"}},
		ConsentedAt: map[string]time.Time{"a": time.Unix(1, 0)},
	}}
	c := orig.Clone()
	c.Documents.Routes[ports.DocumentPDF][0] = "b"
	c.Documents.ConsentedAt["b"] = time.Unix(2, 0)
	if orig.Documents.Routes[ports.DocumentPDF][0] != "a" || len(orig.Documents.ConsentedAt) != 1 {
		t.Errorf("Clone shares the documents: %+v", orig.Documents)
	}
	if (ports.Settings{}).Clone().Documents.Routes != nil {
		t.Error("the clone of the default table is no longer the default table")
	}
}
