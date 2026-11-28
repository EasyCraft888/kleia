package acceptance_test

import (
	"context"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// TestQdrantForeignCollectionSurvives: a collection of the user's under
// Kleia's name, holding points, is never deleted by the index (E38-11).
func TestQdrantForeignCollectionSurvives(t *testing.T) {
	fake := newQdrantFake("")
	defer func() { _ = fake.close() }()
	if err := fake.createForeign(context.Background(), "kleia"); err != nil {
		t.Fatal(err)
	}

	mark := fake.count()
	idx, err := openQdrantIndex(qdrantRig{url: fake.url(), dial: fake.dialOptions(), now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	_, err = idx.SetModel(context.Background(), ports.EmbeddingModel{ID: "fake-embedder", Dimensions: 64})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeStoreForeignCollection || c.Params["collection"] != "kleia" {
		t.Fatalf("error %v, want %s collection=kleia", err, errcode.KnowledgeStoreForeignCollection)
	}
	c := fake.collection("kleia")
	if c == nil || len(c.points) != 1 || len(c.dense) != 1 {
		t.Fatalf("the user's collection is changed: %+v", c)
	}
	for _, r := range fake.since(mark) {
		if !qdrantReads[r.method] {
			t.Fatalf("the index wrote to the user's collection: %s %s", r.method, r.body)
		}
	}
}
