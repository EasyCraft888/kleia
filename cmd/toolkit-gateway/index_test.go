package main

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/gateway"
)

func TestTheIndexUpstreamFollowsTheEnvironment(t *testing.T) {
	if x, err := indexUpstream(gateway.Config{}); x != nil || err != nil {
		t.Errorf("no Qdrant: %v, %v", x, err)
	}
	if _, err := indexUpstream(gateway.Config{QdrantURL: "http://qdrant:6334/path"}); err == nil {
		t.Error("an address with a path accepted")
	}
	x, err := indexUpstream(gateway.Config{QdrantURL: "http://qdrant:6334", QdrantAPIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"kleia-a", "kleia-b"} {
		if _, err := x.open(c); err != nil {
			t.Fatalf("%s: %v", c, err)
		}
	}
	if len(x.opened) != 2 {
		t.Errorf("opened %d", len(x.opened))
	}
	x.close()
	if len(x.opened) != 0 {
		t.Error("not closed")
	}
	var none *indexes
	none.close()
	if key, err := envSecret("k").Get(context.Background(), qdrantKeyRef); key != "k" || err != nil {
		t.Errorf("key %q, %v", key, err)
	}
}
