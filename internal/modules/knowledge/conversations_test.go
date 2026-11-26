package knowledge_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// memConversations is an in-memory ports.ConversationStore, with only what
// the feed and the decorator use.
type memConversations struct {
	ports.ConversationStore
	mu    sync.Mutex
	convs map[ports.ConversationID]ports.Conversation
}

func newMemConversations() *memConversations {
	return &memConversations{convs: map[ports.ConversationID]ports.Conversation{}}
}

func (m *memConversations) Save(_ context.Context, c ports.Conversation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.convs[c.ID] = c
	return nil
}

func (m *memConversations) Load(_ context.Context, id ports.ConversationID) (ports.Conversation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.convs[id]
	if !ok {
		return c, ports.ErrConversationNotFound
	}
	return c, nil
}

func (m *memConversations) List(context.Context) ([]ports.ConversationSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ports.ConversationSummary
	for _, c := range m.convs {
		out = append(out, ports.ConversationSummary{ID: c.ID, Title: c.Title, Incognito: c.Incognito, UpdatedAt: c.UpdatedAt})
	}
	slices.SortFunc(out, func(a, b ports.ConversationSummary) int { return a.UpdatedAt.Compare(b.UpdatedAt) })
	return out, nil
}

func (m *memConversations) Delete(_ context.Context, id ports.ConversationID) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.convs[id]; !ok {
		return nil, ports.ErrConversationNotFound
	}
	delete(m.convs, id)
	return []string{"orphan"}, nil
}

var lunch = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func text(s string) []ports.Part { return []ports.Part{ports.TextPart{Text: s}} }

// pastConversation is a conversation quiet since lunch: two exchanges, a
// tool call and its result, an attachment and a summary in between.
func pastConversation(id string) ports.Conversation {
	return ports.Conversation{
		ID: ports.ConversationID(id), Title: "Lisbon",
		Summary: &ports.Summary{Text: "SUMMARY of older messages", Covers: 1},
		Messages: []ports.Message{
			{Role: ports.RoleAssistant, Parts: text("Hello, how can I help?"), At: lunch},
			{Role: ports.RoleUser, Parts: append(text("Find a hotel in Lisbon"),
				ports.AttachmentPart{ID: "att-1", Name: "ATTACHED.pdf", MediaType: "application/pdf"}), At: lunch},
			{Role: ports.RoleAssistant, Parts: []ports.Part{
				ports.ToolCallPart{ID: "t-1", Name: "web.search", Args: json.RawMessage(`{"q":"TOOLCALL"}`)},
			}, At: lunch.Add(time.Second)},
			{Role: ports.RoleTool, Origin: ports.OriginExternal, Parts: []ports.Part{
				ports.ToolResultPart{CallID: "t-1", Content: "TOOLRESULT availability"},
			}, At: lunch.Add(2 * time.Second)},
			{Role: ports.RoleAssistant, Parts: text("The Memmo Alfama is quiet."), At: lunch.Add(3 * time.Second)},
			{Role: ports.RoleUser, Parts: text("Book it"), At: lunch.Add(time.Hour)},
			{Role: ports.RoleAssistant, Parts: text("Booked."), At: lunch.Add(time.Hour + time.Second)},
		},
		CreatedAt: lunch, UpdatedAt: lunch.Add(time.Hour + time.Second),
	}
}

func TestAConversationIsAnExchangeOfTextPerSection(t *testing.T) {
	store := newMemConversations()
	ctx := context.Background()
	_ = store.Save(ctx, pastConversation("c1"))
	p := knowledge.Conversations(store, time.Hour, func() time.Time { return lunch.AddDate(0, 0, 1) })
	if p.Kind() != ports.KnowledgeConversation {
		t.Fatalf("kind %s", p.Kind())
	}
	read := map[string][]ports.KnowledgeSection{}
	each := func(ref string, sections []ports.KnowledgeSection) error {
		read[ref] = sections
		return nil
	}
	if _, err := p.Read(ctx, []string{"c1", "gone"}, each); err != nil {
		t.Fatal(err)
	}
	sections := read["c1"]
	want := []ports.KnowledgeSection{
		{Text: "Find a hotel in Lisbon\n\nThe Memmo Alfama is quiet.", Meta: ports.KnowledgeMeta{Date: lunch}},
		{Text: "Book it\n\nBooked.", Meta: ports.KnowledgeMeta{Date: lunch.Add(time.Hour)}},
	}
	if len(sections) != len(want) {
		t.Fatalf("sections %+v", sections)
	}
	for i := range want {
		if sections[i].Text != want[i].Text || !sections[i].Meta.Date.Equal(want[i].Meta.Date) {
			t.Errorf("section %d: %+v, want %+v", i, sections[i], want[i])
		}
	}
	listing, err := p.List(ctx, []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeConversation}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	items := listing.Items
	fp := knowledge.Fingerprint(want[0].Text + "\n\n" + want[1].Text)
	if len(items) != 1 || items[0].Ref != "c1" || items[0].Fingerprint != fp || items[0].Later {
		t.Fatalf("items %+v", items)
	}
	if _, ok := read["gone"]; ok || len(read) != 1 {
		t.Errorf("a conversation gone was read: %+v", read)
	}
	// No scope includes the conversations: nothing is listed.
	if listing, err := p.List(ctx, nil, nil); err != nil || len(listing.Items) != 0 {
		t.Errorf("listed without a source: %+v, %v", listing, err)
	}
}

func TestOnlyQuietConversationsNotIncognitoAreIndexed(t *testing.T) {
	store := newMemConversations()
	ctx := context.Background()
	now := lunch.AddDate(0, 0, 1)
	quiet := pastConversation("quiet")
	live := pastConversation("live")
	live.UpdatedAt = now.Add(-time.Minute)
	// Created with incognito on and kept by the History switch off.
	incognito := pastConversation("incognito")
	incognito.Incognito = true
	empty := ports.Conversation{ID: "empty", UpdatedAt: lunch}
	for _, c := range []ports.Conversation{quiet, live, incognito, empty} {
		_ = store.Save(ctx, c)
	}
	index := newMemIndex()
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 32})
	ix := knowledge.New(knowledge.Deps{
		Index:    index,
		Embedder: func() (ports.Embedder, error) { return emb, nil },
		Sources:  func() []scope.FileSource { return nil },
		Scopes:   includes(ports.KnowledgeConversation),
		Content:  []ports.KnowledgeFeed{knowledge.Conversations(store, time.Hour, func() time.Time { return now })},
	})
	if err := ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if got := index.holds(ports.KnowledgeConversation); !slices.Equal(got, []string{"quiet"}) {
		t.Fatalf("conversations indexed %v", got)
	}
	// Once indexed, a conversation going on again stays as it is indexed
	// until it is quiet: neither forgotten nor embedded again.
	quiet.Messages = append(quiet.Messages, ports.Message{Role: ports.RoleUser, Parts: text("And a taxi?"), At: now})
	quiet.UpdatedAt = now
	_ = store.Save(ctx, quiet)
	before := emb.Embedded()
	_ = ix.Run(ctx)
	if got := index.holds(ports.KnowledgeConversation); !slices.Equal(got, []string{"quiet"}) || emb.Embedded() != before {
		t.Fatalf("conversations indexed %v, %d chunks embedded", got, emb.Embedded()-before)
	}
	// An incognito conversation read anyway gives nothing.
	var sections []ports.KnowledgeSection
	calls := 0
	if _, err := knowledge.Conversations(store, 0, time.Now).Read(ctx, []string{"incognito"}, func(_ string, s []ports.KnowledgeSection) error {
		calls++
		sections = s
		return nil
	}); err != nil || calls != 1 || len(sections) != 0 {
		t.Fatalf("incognito sections %+v (%d reads), %v", sections, calls, err)
	}
}

func TestAConversationDeletedThroughKleiaLeavesTheIndexAndASaveAsksNoPass(t *testing.T) {
	store := newMemConversations()
	index := newMemIndex()
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 32})
	now := lunch.AddDate(0, 0, 1)
	var mu sync.Mutex
	passes := 0 // the passes that ended
	ix := knowledge.New(knowledge.Deps{
		Index:    index,
		Embedder: func() (ports.Embedder, error) { return emb, nil },
		Sources:  func() []scope.FileSource { return nil },
		Scopes:   includes(ports.KnowledgeConversation),
		Content:  []ports.KnowledgeFeed{knowledge.Conversations(store, time.Hour, func() time.Time { return now })},
		Rescan:   time.Hour,
		Changed: func(p knowledge.Progress) {
			if p.State == knowledge.Idle {
				mu.Lock()
				passes++
				mu.Unlock()
			}
		},
	})
	ended := func() int { mu.Lock(); defer mu.Unlock(); return passes }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	convs := knowledge.IndexedConversations(store, ix, index)
	ix.Start(ctx)
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("%s: conversations indexed %v", what, index.holds(ports.KnowledgeConversation))
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait("first pass", func() bool { return ended() == 1 })

	// A save asks for no pass: the conversation waits for the periodic one.
	if err := convs.Save(ctx, pastConversation("c1")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := index.holds(ports.KnowledgeConversation); len(got) != 0 || ended() != 1 {
		t.Fatalf("a save started a pass: %v", got)
	}
	ix.Nudge()
	wait("nudged", func() bool { return len(index.holds(ports.KnowledgeConversation)) == 1 })

	orphans, err := convs.Delete(ctx, "c1")
	if err != nil || !slices.Equal(orphans, []string{"orphan"}) {
		t.Fatalf("delete: %v, %v", orphans, err)
	}
	if got := index.holds(ports.KnowledgeConversation); len(got) != 0 {
		t.Fatalf("a deleted conversation is still indexed: %v", got)
	}
	if _, err := convs.Delete(ctx, "gone"); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Errorf("delete: %v", err)
	}
}

// A search never returns the conversation it runs in (ADR 0066), and shows
// the day of a conversation's passage.
func TestSearchLeavesOutTheCurrentConversation(t *testing.T) {
	idx := newMemIndex()
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 32})
	ctx := context.Background()
	_, _ = idx.SetModel(ctx, emb.Model())
	for ref, at := range map[string]time.Time{"current": lunch, "past": lunch.AddDate(0, 0, -1)} {
		vectors, _ := emb.Embed(ctx, ports.EmbedDocument, []string{"hotel in Lisbon"})
		_ = idx.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeConversation, Ref: ref}},
			[]ports.KnowledgeChunk{{Text: "hotel in Lisbon", Vector: vectors[0], Meta: ports.KnowledgeMeta{Date: at}}})
	}
	h := knowledge.NewSearch(knowledge.SearchDeps{
		Index: idx, Embedder: func() (ports.Embedder, error) { return emb, nil },
		Scope: func(context.Context) (ports.KnowledgeScope, error) {
			return ports.KnowledgeScope{ID: "default", Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeConversation}}}, nil
		},
	})
	var rules []string
	for _, r := range knowledge.Defaults() {
		rules = append(rules, r.Pattern, string(r.Level))
	}
	env := commandtest.NewEnv(t, command.Deps{}, rules...)
	res, err := env.Wrap(t, h).Execute(ctx, command.Invocation{Conversation: "current"}, json.RawMessage(`{"query":"hotel in Lisbon"}`))
	if err != nil {
		t.Fatal(err)
	}
	var data knowledge.Results
	if err := json.Unmarshal(res.Output.Data, &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Results) != 1 || data.Results[0].Source != "past" || data.Results[0].Date != "2026-11-19" {
		t.Fatalf("results %+v", data.Results)
	}
	if res.Output.Text != "1. past (conversation, passage 1, 2026-11-19)\nhotel in Lisbon" {
		t.Fatalf("the model reads %q", res.Output.Text)
	}
}

// failingLoad fails to load one conversation, as a damaged row would.
type failingLoad struct {
	*memConversations
	bad ports.ConversationID
}

func (f failingLoad) Load(ctx context.Context, id ports.ConversationID) (ports.Conversation, error) {
	if id == f.bad {
		return ports.Conversation{}, errors.New("disk")
	}
	return f.memConversations.Load(ctx, id)
}

// A conversation that cannot be read is left as it is indexed, not
// forgotten as if it were deleted.
func TestAConversationThatCannotBeReadStaysIndexed(t *testing.T) {
	store := newMemConversations()
	ctx := context.Background()
	now := lunch.AddDate(0, 0, 1)
	_ = store.Save(ctx, pastConversation("lisbon"))
	index := newMemIndex()
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 32})
	run := func(convs ports.ConversationStore) {
		t.Helper()
		ix := knowledge.New(knowledge.Deps{
			Index:    index,
			Embedder: func() (ports.Embedder, error) { return emb, nil },
			Sources:  func() []scope.FileSource { return nil },
			Scopes:   includes(ports.KnowledgeConversation),
			Content:  []ports.KnowledgeFeed{knowledge.Conversations(convs, time.Hour, func() time.Time { return now })},
		})
		if err := ix.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run(store)
	before := emb.Embedded()
	run(failingLoad{memConversations: store, bad: "lisbon"})
	if got := index.holds(ports.KnowledgeConversation); !slices.Equal(got, []string{"lisbon"}) {
		t.Fatalf("conversations indexed %v, want lisbon kept", got)
	}
	run(store)
	if emb.Embedded() != before {
		t.Fatalf("%d chunks embedded again after a failed read", emb.Embedded()-before)
	}
}
