package acceptance_test

import (
	"bytes"
	"context"
	"net/http"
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
	put := func(path, body string) {
		t.Helper()
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPut, fake.url()+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := fake.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("PUT %s: %s", path, resp.Status)
		}
	}
	put("/collections/kleia", `{"vectors":{"image":{"size":4,"distance":"Dot"}}}`)
	put("/collections/kleia/points", `{"points":[{"id":1,"vector":{"image":[1,0,0,0]},"payload":{"name":"holiday"}}]}`)

	mark := fake.count()
	idx, err := openQdrantIndex(qdrantRig{url: fake.url(), client: fake.srv.Client(), now: time.Now})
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
		if r.method == http.MethodDelete || r.method == http.MethodPut {
			t.Fatalf("the index wrote to the user's collection: %s %s", r.method, r.path)
		}
	}
}
