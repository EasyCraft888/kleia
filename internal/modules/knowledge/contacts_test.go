package knowledge_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// fakeResolver resolves the references it knows; any other is gone.
type fakeResolver struct {
	contacts, groups map[string][]string
	calls            int
}

func (r *fakeResolver) Addresses(_ context.Context, ref string) ([]string, error) {
	r.calls++
	if a, ok := r.contacts[ref]; ok {
		return a, nil
	}
	return nil, errors.New("gone")
}

func (r *fakeResolver) GroupAddresses(_ context.Context, ref string) ([]string, error) {
	r.calls++
	if a, ok := r.groups[ref]; ok {
		return a, nil
	}
	return nil, errors.New("gone")
}

func contactRule(dimension, value string) ports.KnowledgeRule {
	return ports.KnowledgeRule{Dimension: dimension, Value: value}
}

func TestContactRulesRefreshAndScope(t *testing.T) {
	ctx := context.Background()
	r := &fakeResolver{contacts: map[string][]string{"p:ana": {"ana@acme.test"}}, groups: map[string][]string{"p:fam": {"bob@example.test"}}}
	rules := knowledge.NewContactRules(r)
	ana, fam, gone := contactRule("contact", "p:ana"), contactRule("contact_group", "p:fam"), contactRule("contact", "p:gone")
	sources := []ports.KnowledgeScopeSource{
		{Kind: ports.KnowledgeEmail, Ref: "work", Include: []ports.KnowledgeRule{ana, gone}, Exclude: []ports.KnowledgeRule{fam}},
		{Kind: ports.KnowledgeEmail, Ref: "home", Include: []ports.KnowledgeRule{ana, gone}},
	}
	out, missing, err := rules.Refresh(ctx, sources)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(missing, []knowledge.Unresolved{{Account: "work", Rule: gone}, {Account: "home", Rule: gone}}) {
		t.Errorf("missing %+v", missing)
	}
	if !scope.KeepsEmail(out[0], scope.EmailMeta{Sender: "ana@acme.test"}) || scope.KeepsEmail(out[0], scope.EmailMeta{Sender: "bob@example.test"}) {
		t.Errorf("rewritten %+v", out[0])
	}
	if r.calls != 3 {
		t.Errorf("each rule is resolved once a pass: %d calls", r.calls)
	}

	// The search applies what the pass resolved, and resolves a rule it
	// never met.
	r.contacts["p:ana"] = []string{"ana@home.test"}
	r.contacts["p:new"] = []string{"new@example.test"}
	s := rules.Scope(ctx, ports.KnowledgeScope{ID: "d", Name: "D", Sources: []ports.KnowledgeScopeSource{
		{Kind: ports.KnowledgeEmail, Ref: "work", Include: []ports.KnowledgeRule{ana, contactRule("contact", "p:new")}},
		{Kind: ports.KnowledgeFile, Ref: "/notes"},
	}})
	if s.ID != "d" || len(s.Sources) != 2 || !scope.SameSource(s.Sources[1], ports.KnowledgeScopeSource{Kind: ports.KnowledgeFile, Ref: "/notes"}) {
		t.Fatalf("scope %+v", s)
	}
	want := []ports.KnowledgeRule{contactRule("sender", "ana@acme.test"), contactRule("sender", "new@example.test")}
	if !slices.Equal(s.Sources[0].Include, want) {
		t.Errorf("searched %+v", s.Sources[0].Include)
	}

	ctxDone, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := rules.Refresh(ctxDone, sources); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled pass: %v", err)
	}
}

// anyResolver resolves every reference, from any goroutine.
type anyResolver struct{}

func (anyResolver) Addresses(_ context.Context, ref string) ([]string, error) {
	return []string{"a" + strconv.Itoa(len(ref)) + "@acme.test"}, nil
}

func (anyResolver) GroupAddresses(ctx context.Context, ref string) ([]string, error) {
	return anyResolver{}.Addresses(ctx, ref)
}

func TestContactRulesRefreshWhileSearching(t *testing.T) {
	ctx := context.Background()
	rules := knowledge.NewContactRules(anyResolver{})
	var sources []ports.KnowledgeScopeSource
	for i := range 50 {
		sources = append(sources, ports.KnowledgeScopeSource{
			Kind: ports.KnowledgeEmail, Ref: "work", Include: []ports.KnowledgeRule{contactRule("contact", "p:"+strconv.Itoa(i))},
		})
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 50 {
			if _, _, err := rules.Refresh(ctx, sources); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Go(func() {
		for i := range 500 {
			// A rule no pass met: the search adds it to what the pass published.
			rules.Scope(ctx, ports.KnowledgeScope{Sources: []ports.KnowledgeScopeSource{{
				Kind: ports.KnowledgeEmail, Ref: "work", Include: []ports.KnowledgeRule{contactRule("contact", "q:"+strconv.Itoa(i))},
			}}})
		}
	})
	wg.Wait()
}

func TestNoContactRulesResolveNothing(t *testing.T) {
	var rules *knowledge.ContactRules
	src := ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: "work", Include: []ports.KnowledgeRule{contactRule("contact", "p:ana")}}
	out, missing, err := rules.Refresh(context.Background(), []ports.KnowledgeScopeSource{src})
	if err != nil || len(missing) != 1 || scope.KeepsEmail(out[0], scope.EmailMeta{Sender: "ana@acme.test"}) {
		t.Errorf("refresh %+v %+v %v", out, missing, err)
	}
	s := rules.Scope(context.Background(), ports.KnowledgeScope{Sources: []ports.KnowledgeScopeSource{src}})
	if scope.KeepsEmail(s.Sources[0], scope.EmailMeta{Sender: "ana@acme.test"}) {
		t.Errorf("scope %+v", s)
	}
	if s := knowledge.NewContactRules(nil).Scope(context.Background(), ports.KnowledgeScope{Sources: []ports.KnowledgeScopeSource{src}}); scope.KeepsEmail(s.Sources[0], scope.EmailMeta{Sender: "ana@acme.test"}) {
		t.Errorf("no resolver: %+v", s)
	}
}

func TestFeedPassReportsTheContactsThatDoNotResolve(t *testing.T) {
	index := newMemIndex()
	f := &fakeFeed{listing: ports.KnowledgeListing{Items: []ports.KnowledgeItem{item("work:1", "work")}}, texts: map[string]string{"work:1": "pelican"}}
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 16})
	ix := knowledge.New(knowledge.Deps{
		Index:    index,
		Embedder: func() (ports.Embedder, error) { return emb, nil },
		Sources:  func() []scope.FileSource { return nil },
		Scopes: func() []ports.KnowledgeScope {
			return []ports.KnowledgeScope{{ID: "d", Name: "D", Sources: []ports.KnowledgeScopeSource{
				{Kind: ports.KnowledgeEmail, Ref: "work", Include: []ports.KnowledgeRule{contactRule("contact", "p:ana"), contactRule("contact", "p:gone")}},
			}}}
		},
		Feeds:    []ports.KnowledgeFeed{f},
		Contacts: knowledge.NewContactRules(&fakeResolver{contacts: map[string][]string{"p:ana": {"Ana@Acme.test"}}}),
	})
	if err := ix.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []ports.KnowledgeRule{contactRule("sender", "ana@acme.test"), contactRule("contact", "p:gone")}; len(f.sources) != 1 || !slices.Equal(f.sources[0].Include, want) {
		t.Errorf("the feed listed %+v", f.sources)
	}
	p := ix.Progress()
	want := []knowledge.Failure{{Kind: "email", Account: "work", Code: errcode.KnowledgeContactUnresolved, Rule: "p:gone", Dimension: "contact"}}
	if !slices.Equal(p.Failures, want) || p.State != knowledge.Idle {
		t.Errorf("progress %+v", p)
	}
}

func TestSearchOfAContactTaintsAsContacts(t *testing.T) {
	idx, emb := indexed(t)
	ctx := context.Background()
	vectors, _ := emb.Embed(ctx, ports.EmbedDocument, []string{"Ana Lima, CFO at Acme"})
	_ = idx.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeContact, Ref: "people.s:ana"}},
		[]ports.KnowledgeChunk{{Text: "Ana Lima, CFO at Acme", Vector: vectors[0], Meta: ports.KnowledgeMeta{Account: "people"}}})
	h := knowledge.NewSearch(knowledge.SearchDeps{
		Index: idx, Embedder: func() (ports.Embedder, error) { return emb, nil },
		Scope: func(context.Context) (ports.KnowledgeScope, error) {
			return ports.KnowledgeScope{Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeContact, Ref: "people"}, {Kind: ports.KnowledgeFile, Ref: "/notes"}}}, nil
		},
	})
	out, err := run(t, h, `{"query":"Acme"}`)
	if err != nil || !slices.Equal(out.Sources, []ports.TaintSource{ports.SourceContacts}) {
		t.Fatalf("output %+v, %v", out, err)
	}
	out, err = run(t, h, `{"query":"budget","kinds":["file"]}`)
	if err != nil || out.Sources != nil {
		t.Errorf("a search without contact passage: %+v, %v", out.Sources, err)
	}
}
