package yamlconfig_test

import (
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestKnowledgeRoundTrip(t *testing.T) {
	root := t.TempDir()
	settings := yamlconfig.Defaults()
	settings.Providers = []ports.ProviderConfig{{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1"}}
	settings.Knowledge = ports.KnowledgeSettings{
		DefaultScope: "default",
		Scopes: []ports.KnowledgeScope{
			{ID: "default", Name: "Default", Sources: []ports.KnowledgeScopeSource{
				{Kind: "file", Ref: filepath.Join(root, "Notes"), Exclude: []ports.KnowledgeRule{{Dimension: "path", Value: filepath.Join(root, "Notes", "private")}}},
				{Kind: "file", Ref: filepath.Join(root, "plan.md")},
			}},
			{ID: "work", Name: "Work", Sources: []ports.KnowledgeScopeSource{
				{Kind: "email", Ref: "pro", Include: []ports.KnowledgeRule{{Dimension: "folder", Value: "INBOX"}, {Dimension: "since", Value: "2026-01-01"}},
					Exclude: []ports.KnowledgeRule{{Dimension: "sender", Value: "news@shop.example"}}},
				{Kind: "memory"},
			}},
		},
		Embedder: ports.KnowledgeEmbedder{
			CapabilityChoice: ports.CapabilityChoice{Provider: "openai", Model: "text-embedding-3-small"}, Dimensions: 1536,
			ConsentedAt: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC),
		},
	}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 {
		t.Fatalf("problems %v\n%s", problems, data)
	}
	gotEmbedder, embedder := got.Knowledge.Embedder, settings.Knowledge.Embedder
	if !reflect.DeepEqual(got.Knowledge.Scopes, settings.Knowledge.Scopes) || got.Knowledge.DefaultScope != "default" || gotEmbedder.CapabilityChoice != embedder.CapabilityChoice ||
		gotEmbedder.Dimensions != embedder.Dimensions || !gotEmbedder.ConsentedAt.Equal(embedder.ConsentedAt) {
		t.Fatalf("knowledge %+v", got.Knowledge)
	}
	// The defaults write no knowledge section.
	data, _ = yamlconfig.Marshal(yamlconfig.Defaults())
	if strings.Contains(string(data), "knowledge") {
		t.Errorf("default settings:\n%s", data)
	}
	clone := got.Clone()
	clone.Knowledge.Scopes[0].Sources[0].Exclude[0].Value = "/changed"
	clone.Knowledge.Scopes[1].Name = "Changed"
	if got.Knowledge.Scopes[0].Sources[0].Exclude[0].Value == "/changed" || got.Knowledge.Scopes[1].Name == "Changed" {
		t.Error("Clone shares the scopes")
	}
}

func TestKnowledgeValidation(t *testing.T) {
	for name, yaml := range map[string]string{
		"relative source":  "knowledge:\n  sources: [notes]\n",
		"empty source":     "knowledge:\n  sources: ['']\n",
		"unknown provider": "knowledge:\n  embedder: {provider: gone, model: m, dimensions: 4}\n",
		"no model":         "providers:\n  - {id: openai, kind: openai, base_url: 'https://x/v1'}\nknowledge:\n  embedder: {provider: openai, dimensions: 4}\n",
		"consent date":     "providers:\n  - {id: openai, kind: openai, base_url: 'https://x/v1'}\nknowledge:\n  embedder: {provider: openai, model: m, dimensions: 4, consented_at: yesterday}\n",
		"store kind":       "knowledge:\n  store: {kind: milvus, url: 'http://x'}\n",
		"store address":    "knowledge:\n  store: {kind: qdrant, url: 'ftp://x'}\n",
		"store key":        "knowledge:\n  store: {kind: qdrant, url: 'http://x', api_key: 'QD secret 4711'}\n",
		"store consent":    "knowledge:\n  store: {kind: qdrant, url: 'http://x', consented_at: yesterday}\n",
		"no default scope": "knowledge:\n  scopes: [{id: a, name: A}]\n",
		"unknown default":  "knowledge:\n  default_scope: b\n  scopes: [{id: a, name: A}]\n",
		"duplicate id":     "knowledge:\n  default_scope: a\n  scopes: [{id: a, name: A}, {id: a, name: B}]\n",
		"empty name":       "knowledge:\n  default_scope: a\n  scopes: [{id: a, name: ''}]\n",
		"unknown kind":     "knowledge:\n  default_scope: a\n  scopes: [{id: a, name: A, sources: [{kind: fax, ref: x}]}]\n",
		"sources + scopes": "knowledge:\n  sources: [/x]\n  default_scope: a\n  scopes: [{id: a, name: A}]\n",
	} {
		if _, problems := yamlconfig.Parse([]byte("version: 1\n" + yaml)); len(problems) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
	if runtime.GOOS == "windows" {
		return // "/a" is not an absolute path there
	}
	settings, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  sources: [/a/../b]\n"))
	if len(problems) != 0 || settings.Knowledge.Scopes[0].Sources[0].Ref != "/b" || settings.Knowledge.Embedder.Chosen() {
		t.Errorf("%v %+v", problems, settings.Knowledge)
	}
	_, problems = yamlconfig.Parse([]byte("version: 1\nknowledge:\n  sources: [notes]\n"))
	if len(problems) != 1 || !strings.Contains(problems[0], "knowledge.invalid_source") {
		t.Errorf("a relative source is told by its code: %v", problems)
	}
}

// A file written before E38-17 may hold the idle delay of the removed
// embedded embedder: it loads, and is written back without it.
func TestKnowledgeIdleSecondsIsIgnored(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  idle_seconds: 90\n"))
	if len(problems) != 0 {
		t.Fatalf("problems %v", problems)
	}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "idle_seconds") || strings.Contains(string(data), "knowledge") {
		t.Errorf("written back:\n%s", data)
	}
}

// A file written before E38-10 has no consent date: it is read unchanged,
// and written back without one.
func TestKnowledgeEmbedderWithoutConsent(t *testing.T) {
	yaml := "version: 1\nproviders:\n  - {id: lmstudio, kind: openai, base_url: 'http://localhost:1234/v1'}\n" +
		"knowledge:\n  embedder: {provider: lmstudio, model: nomic, dimensions: 768}\n"
	settings, problems := yamlconfig.Parse([]byte(yaml))
	embedder := settings.Knowledge.Embedder
	if len(problems) != 0 || embedder.Provider != "lmstudio" || embedder.Model != "nomic" || embedder.Dimensions != 768 || !embedder.ConsentedAt.IsZero() {
		t.Fatalf("%v %+v", problems, embedder)
	}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "consented_at") {
		t.Errorf("a consent date was written:\n%s", data)
	}
}

// The Kleia toolkit is chosen by its endpoint kind, not a provider of the
// list, and its model may be left empty (ADR 0065, E38-14); its dimensions
// stay required.
func TestKnowledgeEmbedderOnTheToolkit(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  embedder: {provider: kleia_toolkit, dimensions: 768}\n"))
	if embedder := settings.Knowledge.Embedder; len(problems) != 0 || embedder.Provider != ports.KleiaToolkit || embedder.Model != "" || embedder.Dimensions != 768 {
		t.Fatalf("%v %+v", problems, embedder)
	}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if back, problems := yamlconfig.Parse(data); len(problems) != 0 || back.Knowledge.Embedder != settings.Knowledge.Embedder {
		t.Errorf("%v %+v\n%s", problems, back.Knowledge.Embedder, data)
	}
	if _, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  embedder: {provider: kleia_toolkit}\n")); len(problems) != 1 {
		t.Errorf("no dimensions: %v", problems)
	}
}

// The vector store (E38-12): its key stays a reference, the collection
// defaults to "kleia", and a file without the section is the local index.
func TestKnowledgeStoreRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.Knowledge.Store = ports.KnowledgeStore{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KnowledgeStoreQdrant},
		URL:              "https://qdrant.example.com:6333", APIKey: "provider/qdrant", APIKeyFor: "https://qdrant.example.com:6333",
		Collection: "notes", Trusted: true,
		ConsentedAt: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC),
	}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 {
		t.Fatalf("problems %v\n%s", problems, data)
	}
	store := got.Knowledge.Store
	if store.CapabilityChoice != settings.Knowledge.Store.CapabilityChoice || store.URL != settings.Knowledge.Store.URL || store.APIKey != "provider/qdrant" ||
		store.APIKeyFor != "https://qdrant.example.com:6333" ||
		store.Collection != "notes" || !store.Trusted || !store.ConsentedAt.Equal(settings.Knowledge.Store.ConsentedAt) {
		t.Fatalf("store %+v\n%s", store, data)
	}
	got, problems = yamlconfig.Parse([]byte("version: 1\nknowledge:\n  store: {kind: qdrant, url: 'http://localhost:6333'}\n"))
	if len(problems) != 0 || got.Knowledge.Store.Collection != "kleia" {
		t.Fatalf("%v %+v", problems, got.Knowledge.Store)
	}
	// The local index with a key kept for later writes only the reference.
	local := yamlconfig.Defaults()
	local.Knowledge.Store = ports.KnowledgeStore{APIKey: "provider/qdrant", URL: "ignored"}
	data, _ = yamlconfig.Marshal(local)
	if !strings.Contains(string(data), "api_key: provider/qdrant") || strings.Contains(string(data), "ignored") || strings.Contains(string(data), "kind") {
		t.Fatalf("local store:\n%s", data)
	}
	if got, problems := yamlconfig.Parse(data); len(problems) != 0 || !got.Knowledge.Store.Local() || got.Knowledge.Store.APIKey != "provider/qdrant" {
		t.Fatalf("%v %+v", problems, got.Knowledge.Store)
	}
}

// The limits of an indexed document (ADR 0066) are in MiB, absent when they
// are the default; anything but a positive whole number is a problem.
func TestKnowledgeDocumentLimits(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.Knowledge.MaxDocumentBytes, settings.Knowledge.MaxExtractedTextBytes = 64<<20, 8<<20
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "max_document_mib: 64") || !strings.Contains(string(data), "max_extracted_text_mib: 8") {
		t.Fatalf("file:\n%s", data)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Knowledge.MaxDocumentBytes != 64<<20 || got.Knowledge.MaxExtractedTextBytes != 8<<20 {
		t.Fatalf("knowledge %+v, problems %v", got.Knowledge, problems)
	}
	got, problems = yamlconfig.Parse([]byte("version: 1\nknowledge:\n  max_document_mib: 0\n  max_extracted_text_mib: -2\n"))
	if len(problems) != 2 || got.Knowledge.MaxDocumentBytes != 0 || got.Knowledge.MaxExtractedTextBytes != 0 {
		t.Fatalf("knowledge %+v, problems %v", got.Knowledge, problems)
	}
}

// The limits of the attachments of the indexed mail (ADR 0068) are absent
// when they are the default: 10 MiB, every format the index reads. A size
// that is not a positive whole number, or a type the index does not read,
// is a problem with its knowledge.* code.
func TestKnowledgeEmailAttachmentLimits(t *testing.T) {
	got, problems := yamlconfig.Parse([]byte("version: 1\n"))
	defaults := got.Knowledge.EmailAttachments.WithDefaults()
	if len(problems) != 0 || got.Knowledge.EmailAttachments.MaxBytes != 0 || got.Knowledge.EmailAttachments.Types != nil ||
		defaults.MaxBytes != 10<<20 || !slices.Equal(defaults.Types, ports.KnowledgeIndexedTypes()) {
		t.Fatalf("defaults %+v, problems %v", got.Knowledge.EmailAttachments, problems)
	}
	for _, want := range []string{"pdf", "docx", "xlsx", "pptx", "odt", "ods", "odp", "epub", "txt", "md", "csv"} {
		if !slices.Contains(defaults.Types, want) {
			t.Errorf("the default types miss %s", want)
		}
	}
	if data, err := yamlconfig.Marshal(got); err != nil || strings.Contains(string(data), "email_attachments") {
		t.Fatalf("defaults written: %s %v", data, err)
	}

	settings := yamlconfig.Defaults()
	settings.Knowledge.EmailAttachments = ports.KnowledgeAttachmentLimits{MaxBytes: 4 << 20, Types: []string{"pdf", "txt"}}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "email_attachments:") || !strings.Contains(string(data), "max_mib: 4") {
		t.Fatalf("file:\n%s", data)
	}
	got, problems = yamlconfig.Parse(data)
	if len(problems) != 0 || got.Knowledge.EmailAttachments.MaxBytes != 4<<20 || !slices.Equal(got.Knowledge.EmailAttachments.Types, []string{"pdf", "txt"}) {
		t.Fatalf("knowledge %+v, problems %v", got.Knowledge.EmailAttachments, problems)
	}

	for yaml, code := range map[string]string{
		"max_mib: 0":        "knowledge.invalid_attachment_size",
		"types: [pdf, exe]": "knowledge.unknown_attachment_type",
		"types: [PDF]":      "knowledge.unknown_attachment_type",
		"types: []":         "knowledge.unknown_attachment_type",
		"types: [pdf, pdf]": "",
		"max_mib: -1\n    ": "knowledge.invalid_attachment_size",
	} {
		got, problems := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  email_attachments:\n    " + yaml + "\n"))
		switch {
		case code == "" && len(problems) != 0:
			t.Errorf("%q: problems %v", yaml, problems)
		case code != "" && (len(problems) != 1 || !strings.Contains(problems[0], code)):
			t.Errorf("%q: problems %v", yaml, problems)
		case code != "" && (got.Knowledge.EmailAttachments.MaxBytes != 0 || got.Knowledge.EmailAttachments.Types != nil):
			t.Errorf("%q: refused but kept %+v", yaml, got.Knowledge.EmailAttachments)
		}
	}
	if got, _ := yamlconfig.Parse([]byte("version: 1\nknowledge:\n  email_attachments:\n    types: [pdf, pdf]\n")); !slices.Equal(got.Knowledge.EmailAttachments.Types, []string{"pdf"}) {
		t.Errorf("types %v", got.Knowledge.EmailAttachments.Types)
	}
}

func TestKnowledgeStoreOfTheToolkitKeepsOnlyItsConsent(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.Knowledge.Store = ports.KnowledgeStore{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit},
		ConsentedAt:      time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC),
	}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "url:") || strings.Contains(string(data), "collection:") {
		t.Errorf("the toolkit's store writes an address or a collection:\n%s", data)
	}
	got, problems := yamlconfig.Parse(data)
	if store := got.Knowledge.Store; len(problems) != 0 || store.Provider != ports.KleiaToolkit || !store.ConsentedAt.Equal(settings.Knowledge.Store.ConsentedAt) {
		t.Fatalf("%v %+v\n%s", problems, store, data)
	}
	got, problems = yamlconfig.Parse([]byte("version: 1\nknowledge:\n  store: {kind: kleia_toolkit, url: 'http://x', collection: c, trusted: true}\n"))
	if store := got.Knowledge.Store; len(problems) != 0 || store.URL != "" || store.Collection != "" || store.Trusted || !store.ConsentedAt.IsZero() {
		t.Errorf("the toolkit's store read %v %+v", problems, store)
	}
	if _, problems = yamlconfig.Parse([]byte("version: 1\nknowledge:\n  store: {kind: kleia_toolkit, consented_at: yesterday}\n")); len(problems) == 0 {
		t.Error("a bad consent date accepted")
	}
}
