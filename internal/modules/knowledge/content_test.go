package knowledge_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

func sha(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// An index built before Kleia's own content and the mail shared one seam
// holds the fingerprints the providers and the mail feed gave: the same
// content, listed again, is not embedded again.
func TestAnIndexOfTheEarlierFingerprintsIsNotEmbeddedAgain(t *testing.T) {
	ctx := context.Background()
	model := ports.EmbeddingModel{ID: "fake", Dimensions: 16}
	emb := embeddertest.New(model)
	index := newMemIndex()
	if _, err := index.SetModel(ctx, model); err != nil {
		t.Fatal(err)
	}
	notes := newMemNotes()
	note, _ := notes.Create(ctx, "Call the notary", "Ask about the deed.", "")
	mems := &memMemories{}
	mem, _ := mems.SaveMemory(ctx, ports.Memory{Text: "Claire prefers Monday"})
	convs := newMemConversations()
	_ = convs.Save(ctx, pastConversation("c1"))
	mail := &fakeFeed{listing: ports.KnowledgeListing{Items: []ports.KnowledgeItem{item("work:1", "work")}}}
	earlier := map[ports.KnowledgeRef]string{
		// What the providers stored: the SHA-256 of the text indexed.
		{Kind: ports.KnowledgeNote, Ref: note.ID}:       sha("Call the notary\n\nAsk about the deed."),
		{Kind: ports.KnowledgeMemory, Ref: string(mem)}: sha("Claire prefers Monday"),
		{Kind: ports.KnowledgeConversation, Ref: "c1"}:  sha("Find a hotel in Lisbon\n\nThe Memmo Alfama is quiet.\n\nBook it\n\nBooked."),
		// What the mail feed stored: the SHA-256 of the frozen projection
		// of the item, {"ref":"work:1","account":"work","folders":["INBOX"],
		// "sender":"","senderDomain":"","date":0,"page":0,"chapter":""}.
		{Kind: ports.KnowledgeEmail, Ref: "work:1"}: "ee008824a6172781dec6a8f7eecf8397c209a408f2866d470b8b768f230361a9",
	}
	for ref, fp := range earlier {
		if err := index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ref, Fingerprint: fp}, nil); err != nil {
			t.Fatal(err)
		}
	}
	index.upserts = nil
	ix := knowledge.New(knowledge.Deps{
		Index:    index,
		Embedder: func() (ports.Embedder, error) { return emb, nil },
		Sources:  func() []scope.FileSource { return nil },
		Scopes: func() []ports.KnowledgeScope {
			s := includes(ports.KnowledgeNote, ports.KnowledgeConversation, ports.KnowledgeMemory)()
			s[0].Sources = append(s[0].Sources, ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: "work"})
			return s
		},
		Content: []ports.KnowledgeFeed{
			knowledge.Notes(notes),
			knowledge.Conversations(convs, time.Hour, func() time.Time { return lunch.AddDate(0, 0, 1) }),
			knowledge.Memory(mems),
		},
		Feeds: []ports.KnowledgeFeed{mail},
	})
	if err := ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if emb.Embedded() != 0 || len(index.upserts) != 0 || len(mail.reads) != 0 {
		t.Fatalf("%d chunks embedded again, %v stored again, %v read again", emb.Embedded(), index.upserts, mail.reads)
	}
	if p := ix.Progress(); p.Files != 3 || p.Done != 3 || len(p.Accounts) != 1 || p.Accounts[0].Done != 1 {
		t.Errorf("progress %+v", p)
	}
}

// Kleia's own content is indexed before the files, counted with them; the
// mail after the files, counted by account.
func TestContentBeforeTheFilesAndTheMailAfter(t *testing.T) {
	e := newNotesEnv(t, nil)
	ctx := context.Background()
	n, _ := e.notes.Create(ctx, "Groceries", "Milk.", "")
	mail := &fakeFeed{
		listing: ports.KnowledgeListing{Items: []ports.KnowledgeItem{item("work:1", "work")}},
		texts:   map[string]string{"work:1": "The pelican budget."},
	}
	ix := knowledge.New(knowledge.Deps{
		Index: e.index, Protected: []string{e.data},
		Embedder: func() (ports.Embedder, error) { return e.embedder, nil },
		Sources:  func() []scope.FileSource { return files(e.sources) },
		Scopes: func() []ports.KnowledgeScope {
			s := includes(ports.KnowledgeNote)()
			s[0].Sources = append(s[0].Sources, ports.KnowledgeScopeSource{Kind: ports.KnowledgeEmail, Ref: "work"})
			return s
		},
		Content: []ports.KnowledgeFeed{knowledge.Notes(e.notes)},
		Feeds:   []ports.KnowledgeFeed{mail},
	})
	if err := ix.Run(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{n.ID, e.path("Notes/budget.md"), e.path("Notes/sub/trip.txt"), e.path("plan.txt"), "work:1"}
	if !slices.Equal(e.index.upserts, want) {
		t.Errorf("stored in the order %v, want %v", e.index.upserts, want)
	}
	if p := ix.Progress(); p.Files != 4 || p.Done != 4 || len(p.Accounts) != 1 || p.Accounts[0].Total != 1 || p.Accounts[0].Done != 1 {
		t.Errorf("progress %+v", p)
	}
}
