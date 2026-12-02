package ports_test

import (
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func TestDocumentAnalysisZeroHasNoReader(t *testing.T) {
	var settings ports.DocumentAnalysisSettings
	if settings.Chosen() {
		t.Error("the zero settings choose a reader, want none")
	}
	settings.Provider = ports.KleiaToolkit
	if !settings.Chosen() {
		t.Error("the toolkit chosen is not a choice")
	}
}

func TestDocumentAnalysisCloneIsIndependent(t *testing.T) {
	original := ports.Settings{Documents: ports.DocumentAnalysisSettings{
		Provider:    ports.KleiaToolkit,
		ConsentedAt: map[string]time.Time{"a": time.Unix(1, 0)},
	}}
	clone := original.Clone()
	clone.Documents.ConsentedAt["b"] = time.Unix(2, 0)
	if len(original.Documents.ConsentedAt) != 1 || clone.Documents.Provider != ports.KleiaToolkit {
		t.Errorf("Clone shares the documents, or loses the choice: %+v, %+v", original.Documents, clone.Documents)
	}
	if (ports.Settings{}).Clone().Documents.ConsentedAt != nil {
		t.Error("the clone of the zero settings holds a map")
	}
}
