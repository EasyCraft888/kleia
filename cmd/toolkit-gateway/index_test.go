package main

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/gateway"
)

func TestTheIndexUpstreamFollowsTheEnvironment(t *testing.T) {
	if indexes, err := indexUpstream(gateway.Config{}); indexes != nil || err != nil {
		t.Errorf("no Qdrant: %v, %v", indexes, err)
	}
	if _, err := indexUpstream(gateway.Config{QdrantURL: "http://qdrant:6334/path"}); err == nil {
		t.Error("an address with a path accepted")
	}
	upstream, err := indexUpstream(gateway.Config{QdrantURL: "http://qdrant:6334", QdrantAPIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	for _, collection := range []string{"kleia-a", "kleia-b"} {
		if _, err := upstream.open(collection); err != nil {
			t.Fatalf("%s: %v", collection, err)
		}
	}
	if len(upstream.opened) != 2 {
		t.Errorf("opened %d", len(upstream.opened))
	}
	upstream.close()
	if len(upstream.opened) != 0 {
		t.Error("not closed")
	}
	var none *indexes
	none.close()
	if key, err := environmentSecret("k").Get(context.Background(), qdrantKeyRef); key != "k" || err != nil {
		t.Errorf("key %q, %v", key, err)
	}
}
