package knowledge_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// fakeFeed lists what it is told, and reads texts by reference.
type fakeFeed struct {
	listing ports.KnowledgeListing
	listErr error
	texts   map[string]string
	readErr map[string]error
	sources []ports.KnowledgeScopeSource
	indexed []ports.KnowledgeSource
	reads   []string
	onRead  func()
}

func (*fakeFeed) Kind() string { return ports.KnowledgeEmail }

func (f *fakeFeed) List(_ context.Context, sources []ports.KnowledgeScopeSource, indexed []ports.KnowledgeSource) (ports.KnowledgeListing, error) {
	f.sources, f.indexed = sources, indexed
	return f.listing, f.listErr
}

// Read reads as the email feed does: a read error is the failure of the
// ref's account (before its ":"), whose other refs are left.
func (f *fakeFeed) Read(ctx context.Context, refs []string, each func(ref string, sections []ports.KnowledgeSection) error) ([]ports.KnowledgeFeedFailure, error) {
	var failures []ports.KnowledgeFeedFailure
	failed := map[string]bool{}
	for _, ref := range refs {
		account, _, _ := strings.Cut(ref, ":")
		if failed[account] {
			continue
		}
		f.reads = append(f.reads, ref)
		if f.onRead != nil {
			f.onRead()
		}
		if err := ctx.Err(); err != nil {
			return failures, err
		}
		if err := f.readErr[ref]; err != nil {
			failed[account] = true
			failures = append(failures, ports.KnowledgeFeedFailure{Account: account, Err: err})
			continue
		}
		if err := each(ref, []ports.KnowledgeSection{{Text: f.texts[ref]}}); err != nil {
			return failures, err
		}
	}
	return failures, nil
}

func item(ref, account string) ports.KnowledgeItem {
	return ports.KnowledgeItem{Ref: ref, Meta: ports.KnowledgeMeta{Account: account, Folders: []string{"INBOX"}}}
}

func feedIndexer(index *memIndex, f *fakeFeed) *knowledge.Indexer {
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 16})
	return knowledge.New(knowledge.Deps{
		Index:    index,
		Embedder: func() (ports.Embedder, error) { return emb, nil },
		Sources:  func() []scope.FileSource { return nil },
		Scopes: func() []ports.KnowledgeScope {
			return []ports.KnowledgeScope{{ID: "d", Name: "D", Sources: []ports.KnowledgeScopeSource{
				{Kind: ports.KnowledgeFile, Ref: "/notes"}, {Kind: ports.KnowledgeEmail, Ref: "work"}, {Kind: ports.KnowledgeEmail, Ref: "home"},
			}}}
		},
		Feeds: []ports.KnowledgeFeed{f},
	})
}

func TestFeedPassIndexesForgetsAndHolds(t *testing.T) {
	ctx := context.Background()
	index := newMemIndex()
	f := &fakeFeed{
		listing: ports.KnowledgeListing{
			Items: []ports.KnowledgeItem{item("work:1", "work"), item("work:2", "work"), item("home:3", "home")},
			Held:  []string{"gone-but-held:9"},
			Failures: []ports.KnowledgeFeedFailure{
				{Account: "mac", Err: errcode.New(errcode.EmailIndexingUnsupported, "account", "mac")},
				{Account: "odd", Err: errors.New("uncoded")},
			},
		},
		texts:   map[string]string{"work:1": "The pelican budget.", "work:2": "The otter lunch.", "home:3": "The hedgehog cake."},
		readErr: map[string]error{"home:3": errcode.New(errcode.EmailAuthFailed, "account", "home")},
	}
	ix := feedIndexer(index, f)
	if _, err := index.SetModel(ctx, ports.EmbeddingModel{ID: "fake", Dimensions: 16}); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"stale:5", "gone-but-held:9"} {
		if err := index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeEmail, Ref: ref}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.sources) != 2 || len(f.indexed) != 2 {
		t.Errorf("the feed was given the sources %+v and the indexed %+v", f.sources, f.indexed)
	}
	if got := index.refs(); !slices.Equal(got, []string{"gone-but-held:9", "work:1", "work:2"}) {
		t.Errorf("index %v", got)
	}
	if c := index.chunks[ports.KnowledgeRef{Kind: ports.KnowledgeEmail, Ref: "work:1"}]; len(c) != 1 || c[0].Meta.Account != "work" {
		t.Errorf("chunks %+v", c)
	}
	p := ix.Progress()
	want := []knowledge.Failure{
		{Kind: "email", Account: "mac", Code: errcode.EmailIndexingUnsupported},
		{Kind: "email", Account: "odd", Code: errcode.Internal},
		{Kind: "email", Account: "home", Code: errcode.EmailAuthFailed},
	}
	if p.State != knowledge.Idle || p.Error != "" || !slices.Equal(p.Failures, want) {
		t.Errorf("progress %+v", p)
	}
	accounts := []knowledge.AccountProgress{{Kind: "email", Account: "work", Total: 2, Done: 2}, {Kind: "email", Account: "home", Total: 1}}
	if !slices.Equal(p.Accounts, accounts) {
		t.Errorf("accounts %+v", p.Accounts)
	}

	// A second pass reads nothing it holds; the account that failed is
	// read again.
	f.reads = nil
	delete(f.readErr, "home:3")
	if err := ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.reads, []string{"home:3"}) {
		t.Errorf("second pass read %v", f.reads)
	}
	// Another folder is other metadata: the mail is read again.
	f.reads = nil
	f.listing.Items[0].Meta.Folders = []string{"INBOX", "Work"}
	if err := ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.reads, []string{"work:1"}) {
		t.Errorf("third pass read %v", f.reads)
	}
	// The same folders in another order are the same metadata; a new
	// version of the mail (an edited draft) is read again.
	f.reads = nil
	f.listing.Items[0].Meta.Folders = []string{"Work", "INBOX"}
	f.listing.Items[1].Version = "v2"
	if err := ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.reads, []string{"work:2"}) {
		t.Errorf("fourth pass read %v", f.reads)
	}
}

func TestFeedPassSkipsTheOtherMailOfAnAccountThatFailed(t *testing.T) {
	f := &fakeFeed{
		listing: ports.KnowledgeListing{Items: []ports.KnowledgeItem{item("work:1", "work"), item("work:2", "work")}},
		readErr: map[string]error{"work:1": errcode.New(errcode.EmailUnreachable, "account", "work")},
	}
	ix := feedIndexer(newMemIndex(), f)
	if err := ix.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.reads, []string{"work:1"}) || len(ix.Progress().Failures) != 1 {
		t.Errorf("reads %v, progress %+v", f.reads, ix.Progress())
	}
}

func TestFeedListingFailureFailsThePass(t *testing.T) {
	f := &fakeFeed{listErr: errors.New("broken")}
	ix := feedIndexer(newMemIndex(), f)
	if err := ix.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("error %v", err)
	}
	if p := ix.Progress(); p.State != knowledge.Failed {
		t.Errorf("progress %+v", p)
	}
}

func TestFeedPassStoppedBetweenTwoMails(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeFeed{
		listing: ports.KnowledgeListing{Items: []ports.KnowledgeItem{item("work:1", "work"), item("work:2", "work")}},
		texts:   map[string]string{"work:1": "one", "work:2": "two"},
	}
	index := newMemIndex()
	ix := feedIndexer(index, f)
	f.onRead = func() { f.onRead = cancel } // the second read stops the pass
	if err := ix.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
	if got := index.refs(); !slices.Equal(got, []string{"work:1"}) || ix.Progress().State != knowledge.Idle {
		t.Errorf("index %v, progress %+v", got, ix.Progress())
	}
}

func TestFeedReadStoppedByTheCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeFeed{
		listing: ports.KnowledgeListing{Items: []ports.KnowledgeItem{item("work:1", "work")}},
		readErr: map[string]error{"work:1": context.Canceled},
	}
	f.onRead = cancel
	ix := feedIndexer(newMemIndex(), f)
	if err := ix.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
	if p := ix.Progress(); p.State != knowledge.Idle || len(p.Failures) != 0 {
		t.Errorf("progress %+v", p)
	}
}

// strayFeed reads an item it did not list.
type strayFeed struct{ fakeFeed }

func (*strayFeed) Read(_ context.Context, _ []string, each func(ref string, sections []ports.KnowledgeSection) error) ([]ports.KnowledgeFeedFailure, error) {
	return nil, each("work:404", []ports.KnowledgeSection{{Text: "stray"}})
}

func TestFeedReadingAnUnlistedItemFailsThePass(t *testing.T) {
	f := &strayFeed{fakeFeed{listing: ports.KnowledgeListing{Items: []ports.KnowledgeItem{item("work:1", "work")}}}}
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 16})
	index := newMemIndex()
	ix := knowledge.New(knowledge.Deps{
		Index: index, Embedder: func() (ports.Embedder, error) { return emb, nil },
		Sources: func() []scope.FileSource { return nil }, Feeds: []ports.KnowledgeFeed{f},
	})
	if err := ix.Run(context.Background()); err == nil || ix.Progress().State != knowledge.Failed || len(index.refs()) != 0 {
		t.Errorf("error %v, progress %+v, index %v", err, ix.Progress(), index.refs())
	}
}
