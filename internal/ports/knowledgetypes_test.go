package ports_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// The formats the index reads: plain text as it is, documents through the
// router; their union, sorted, is the default of the email attachments.
func TestKnowledgeTypes(t *testing.T) {
	if !ports.KnowledgeTextType("md") || ports.KnowledgeTextType("pdf") || ports.KnowledgeTextType(".md") {
		t.Error("text types")
	}
	if mt, ok := ports.KnowledgeDocumentType("odt"); !ok || mt != "application/vnd.oasis.opendocument.text" {
		t.Errorf("odt %q", mt)
	}
	if _, ok := ports.KnowledgeDocumentType("doc"); ok {
		t.Error("a legacy Office format is read")
	}
	all := ports.KnowledgeIndexedTypes()
	if !slices.IsSorted(all) || !slices.Contains(all, "epub") || !slices.Contains(all, "csv") || slices.Contains(all, "html") {
		t.Errorf("indexed types %v", all)
	}
	for media, want := range map[string]string{"application/pdf": "pdf", "text/plain": "txt", "text/markdown": "md", "image/png": ""} {
		if got, ok := ports.KnowledgeTypeOfMedia(media); got != want || ok != (want != "") {
			t.Errorf("%s: %q %v", media, got, ok)
		}
	}
	limits := ports.KnowledgeAttachmentLimits{}.WithDefaults()
	if limits.MaxBytes != 10<<20 || !slices.Equal(limits.Types, all) {
		t.Errorf("defaults %+v", limits)
	}
	set := ports.KnowledgeAttachmentLimits{MaxBytes: 1, Types: []string{"pdf"}}.WithDefaults()
	if set.MaxBytes != 1 || !slices.Equal(set.Types, []string{"pdf"}) {
		t.Errorf("set %+v", set)
	}
}
