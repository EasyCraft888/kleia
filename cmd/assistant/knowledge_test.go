package main

import (
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// The documents the indexer could not index are retried only when what
// they read with changed: the routing table, a consent, a limit (ADR 0066).
func TestDocumentInputsChangeWithTheRoutesTheConsentsAndTheLimits(t *testing.T) {
	k := &knowledgeEngine{}
	base := ports.Settings{Documents: ports.DocumentAnalysisSettings{
		Routes:      map[ports.DocumentType][]string{ports.DocumentPDF: {"cloud", ports.KleiaToolkit}},
		ConsentedAt: map[string]time.Time{},
	}}
	k.rememberDocuments(base.Clone())

	unrelated := base.Clone()
	unrelated.Knowledge.Embedder = ports.KnowledgeEmbedder{CapabilityChoice: ports.CapabilityChoice{Provider: "ollama"}}
	if k.rememberDocuments(unrelated) {
		t.Error("the embedder changed: the documents read the same, want no retry")
	}
	consented := unrelated.Clone()
	consented.Documents.ConsentedAt["cloud"] = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	if !k.rememberDocuments(consented) {
		t.Error("a consent given: want a retry")
	}
	again := consented.Clone()
	again.Documents.ConsentedAt["cloud"] = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	if k.rememberDocuments(again) {
		t.Error("the same consent dated again: want no retry")
	}
	routed := again.Clone()
	routed.Documents.Routes[ports.DocumentPDF] = []string{ports.KleiaToolkit, "cloud"}
	if !k.rememberDocuments(routed) {
		t.Error("the order of the route changed: want a retry")
	}
	limited := routed.Clone()
	limited.Knowledge.MaxExtractedTextBytes = 8 << 20
	if !k.rememberDocuments(limited) {
		t.Error("a limit changed: want a retry")
	}
	if k.rememberDocuments(limited.Clone()) {
		t.Error("the same settings saved again: want no retry")
	}
}
