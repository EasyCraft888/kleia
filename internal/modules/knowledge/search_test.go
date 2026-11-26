package knowledge_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

func indexed(t *testing.T) (*memIndex, *embeddertest.Embedder) {
	t.Helper()
	idx := newMemIndex()
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 32})
	ctx := context.Background()
	_, _ = idx.SetModel(ctx, emb.Model())
	for ref, texts := range map[string][]string{
		"/notes/budget.md": {"Quarterly budget review", "Travel expenses"},
		"/notes/lyon.txt":  {"Trip to Lyon in March"},
	} {
		vectors, _ := emb.Embed(ctx, ports.EmbedDocument, texts)
		var chunks []ports.KnowledgeChunk
		for i, tx := range texts {
			chunks = append(chunks, ports.KnowledgeChunk{Text: tx, Vector: vectors[i]})
		}
		_ = idx.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: ref}}, chunks)
	}
	return idx, emb
}

// everything is a scope holding the folder of the indexed files.
func everything(context.Context) (ports.KnowledgeScope, error) {
	return ports.KnowledgeScope{ID: "default", Name: "Default", Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeFile, Ref: "/notes"}}}, nil
}

func run(t *testing.T, h command.Handler, args string) (command.Output, error) {
	t.Helper()
	return h.Run(context.Background(), json.RawMessage(args))
}

func TestSearchReturnsPassagesWithTheirSource(t *testing.T) {
	idx, emb := indexed(t)
	h := knowledge.NewSearch(knowledge.SearchDeps{Index: idx, Embedder: func() (ports.Embedder, error) { return emb, nil }, Scope: everything})
	if s := h.Spec(); s.Name != "knowledge.search" || len(s.InputSchema) == 0 {
		t.Fatalf("spec %+v", s)
	}
	if e := h.Effects(); e.Impact != command.ReadOnly || e.Output != command.Untrusted {
		t.Fatalf("effects %+v", e)
	}
	out, err := run(t, h, `{"query":"  quarterly   budget ","limit":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "1. /notes/budget.md (passage 1)\nQuarterly budget review" {
		t.Fatalf("text %q", out.Text)
	}
	var data knowledge.Results
	if err := json.Unmarshal(out.Data, &data); err != nil || data.Query != "quarterly budget" || len(data.Results) != 1 ||
		data.Results[0].Source != "/notes/budget.md" || data.Results[0].Kind != "file" || data.KeywordOnly {
		t.Fatalf("data %s %v", out.Data, err)
	}
	if c := emb.Calls(); c[len(c)-1].Purpose != ports.EmbedQuery {
		t.Error("the query was not embedded as a query")
	}
	out, _ = run(t, h, `{"query":"zebra"}`)
	if out.Text != "No passage matches zebra." {
		t.Errorf("no match: %q", out.Text)
	}
}

// An email passage carries the account it is from and its source, the
// reference email.read opens (E24-5, ADR 0068 § Opening a result); a file
// passage names no account.
func TestSearchEmailPassageCarriesItsAccount(t *testing.T) {
	idx, emb := indexed(t)
	ctx := context.Background()
	text := "The pelican budget is approved."
	vectors, _ := emb.Embed(ctx, ports.EmbedDocument, []string{text})
	mail := ports.KnowledgeRef{Kind: ports.KnowledgeEmail, Ref: "work:v1.1.1.SU5CT1g"}
	_ = idx.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: mail},
		[]ports.KnowledgeChunk{{Text: text, Vector: vectors[0], Meta: ports.KnowledgeMeta{Account: "work"}}})
	inbox := func(ctx context.Context) (ports.KnowledgeScope, error) {
		s, _ := everything(ctx)
		s.Sources = append(s.Sources, ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: "work"})
		return s, nil
	}
	h := knowledge.NewSearch(knowledge.SearchDeps{Index: idx, Embedder: func() (ports.Embedder, error) { return emb, nil }, Scope: inbox})
	if d := h.Spec().Description; !strings.Contains(d, "email.read") || !strings.Contains(d, "source") {
		t.Errorf("the description does not say an email passage opens with email.read and its source: %q", d)
	}
	out, err := run(t, h, `{"query":"pelican budget","limit":20}`)
	if err != nil {
		t.Fatal(err)
	}
	var data knowledge.Results
	if err := json.Unmarshal(out.Data, &data); err != nil {
		t.Fatal(err)
	}
	var email, file bool
	for _, r := range data.Results {
		switch r.Kind {
		case ports.KnowledgeEmail:
			email = r.Account == "work" && r.Source == mail.Ref
		case ports.KnowledgeFile:
			file = r.Account == ""
		}
	}
	if !email || !file {
		t.Fatalf("data %s", out.Data)
	}
	if strings.Contains(string(out.Data), `"account":""`) {
		t.Errorf("a file passage names an account: %s", out.Data)
	}
}

func TestSearchFallsBackToKeywords(t *testing.T) {
	idx, emb := indexed(t)
	emb.Fail(ports.ErrEmbeddingUnavailable)
	h := knowledge.NewSearch(knowledge.SearchDeps{Index: idx, Embedder: func() (ports.Embedder, error) { return emb, nil }, Scope: everything})
	out, err := run(t, h, `{"query":"budget"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Text, "(Keyword search only") {
		t.Errorf("text %q", out.Text)
	}
	h = knowledge.NewSearch(knowledge.SearchDeps{Index: idx, Embedder: func() (ports.Embedder, error) { return nil, errBroken }, Scope: everything})
	if _, err := run(t, h, `{"query":"budget"}`); err != nil {
		t.Fatal(err)
	}
	other := embeddertest.New(ports.EmbeddingModel{ID: "other", Dimensions: 8})
	mismatch := &mismatchIndex{idx}
	h = knowledge.NewSearch(knowledge.SearchDeps{Index: mismatch, Embedder: func() (ports.Embedder, error) { return other, nil }, Scope: everything})
	if out, err := run(t, h, `{"query":"budget"}`); err != nil || !strings.Contains(out.Text, "Keyword search only") {
		t.Fatalf("mismatch: %q %v", out.Text, err)
	}
}

// With no embedder chosen the search is not configured: the passages an
// earlier model left in the index are not searched (E38-17).
func TestSearchWithoutEmbedderIsNotConfigured(t *testing.T) {
	idx, _ := indexed(t)
	none := func() (ports.Embedder, error) {
		return nil, fmt.Errorf("embedder: %w", errcode.New(errcode.EmbeddingNotConfigured))
	}
	h := knowledge.NewSearch(knowledge.SearchDeps{Index: idx, Embedder: none})
	_, err := run(t, h, `{"query":"budget"}`)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.EmbeddingNotConfigured {
		t.Fatalf("no embedder: %v", err)
	}
}

// mismatchIndex refuses vectors, as an index rebuilt for another model.
type mismatchIndex struct{ *memIndex }

func (m *mismatchIndex) Search(ctx context.Context, q ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	if q.Vector != nil {
		return nil, ports.ErrKnowledgeModelMismatch
	}
	return m.memIndex.Search(ctx, q)
}

func TestSearchArgumentsAndFailures(t *testing.T) {
	idx, emb := indexed(t)
	h := knowledge.NewSearch(knowledge.SearchDeps{Index: idx, Embedder: func() (ports.Embedder, error) { return emb, nil }, Scope: everything})
	for _, args := range []string{`{"query":"   "}`, `{"query":3}`, `[`} {
		if _, err := run(t, h, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%s: %v", args, err)
		}
	}
	idx.fail = errBroken
	if _, err := run(t, h, `{"query":"budget"}`); err == nil || err.Error() != "the knowledge search is unavailable" {
		t.Errorf("broken index: %v", err)
	}
	idx.fail = errcode.Wrap(errcode.KnowledgeStoreUnreachable, errors.New("qdrant: dial tcp 10.0.0.7:6333: refused"))
	if _, err := run(t, h, `{"query":"budget"}`); err == nil || err.Error() != "knowledge.store_unreachable" {
		t.Errorf("unreachable store: %v, want its code and not its error", err)
	}
	idx.fail = errBroken
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.Run(ctx, json.RawMessage(`{"query":"budget"}`)); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	empty := knowledge.NewSearch(knowledge.SearchDeps{Index: newMemIndex(), Embedder: func() (ports.Embedder, error) { return emb, nil }, Scope: everything})
	if out, err := run(t, empty, `{"query":"budget"}`); err != nil || !strings.HasPrefix(out.Text, "Nothing is indexed yet") {
		t.Errorf("empty index: %q %v", out.Text, err)
	}
}

func TestManifestAndDefaults(t *testing.T) {
	if m := knowledge.Manifest(); m.ID != "knowledge" || !m.EnabledByDefault {
		t.Errorf("manifest %+v", m)
	}
	if d := knowledge.Defaults(); len(d) != 1 || d[0].Pattern != "knowledge.search" || d[0].Level != ports.LevelAuto {
		t.Errorf("defaults %+v", d)
	}
}
