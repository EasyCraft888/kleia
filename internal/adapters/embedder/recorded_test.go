package embedder_test

import (
	"context"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// Real responses of llama-server (b12620, Granite Q8_0), the server of
// the Kleia toolkit's embeddings (ADR 0065), recorded in testdata/recorded;
// every provider endpoint speaks the same protocol. No request is billed:
// record against a llama-server you run yourself (the toolkit's embeddings
// service, or llama-server --embeddings --api-key <key>):
//
//	KLEIA_RECORD=1 KLEIA_TEST_EMBEDDINGS_URL=http://127.0.0.1:8080/v1 KLEIA_TEST_EMBEDDINGS_KEY=<key> \
//	  go test ./internal/adapters/embedder -run Recorded
//
// Without KLEIA_RECORD the cassettes are replayed with no network and no
// server.

// The model of the cassettes: the GGUF the toolkit serves.
const (
	recordedModel      = "granite-embedding-311m-multilingual-r2-q8_0"
	recordedDimensions = 768
)

var recordedTexts = []string{
	"Le comité se réunit lundi pour le budget",
	"The committee meets on Monday about the budget",
	"Recette de la tarte aux pommes",
}

// recordedTarget returns the target and client of a cassette: the real
// server while recording, anything while replaying.
func recordedTarget(t *testing.T, name, key string) (embedder.Target, *embedder.Client) {
	t.Helper()
	path := filepath.Join("testdata", "recorded", name+".cassette")
	target := embedder.Target{BaseURL: "http://replay.invalid/v1", Model: recordedModel, Dimensions: recordedDimensions}
	if cassette.Recording() {
		url := os.Getenv("KLEIA_TEST_EMBEDDINGS_URL")
		if url == "" {
			t.Skip("KLEIA_TEST_EMBEDDINGS_URL names no server: recording impossible")
		}
		target.BaseURL, target.APIKey = url, os.Getenv("KLEIA_TEST_EMBEDDINGS_KEY")
		if key != "" {
			target.APIKey = key
		}
	} else if _, err := os.Stat(path); err != nil {
		t.Skipf("cassette %s missing: record with %s=1", path, cassette.RecordEnv)
	}
	return target, &embedder.Client{HTTP: &http.Client{Transport: &cassette.Transport{Path: path}}}
}

func cosine(left, right []float32) float64 {
	var dot float64
	for i := range left {
		dot += float64(left[i]) * float64(right[i])
	}
	return dot
}

func TestRecordedEmbeddings(t *testing.T) {
	target, client := recordedTarget(t, "llamaserver_embeddings", "")
	vectors, err := client.Embed(context.Background(), target, recordedTexts)
	if err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 3 || len(vectors[0]) != 768 {
		t.Fatalf("%d vectors of %d values", len(vectors), len(vectors[0]))
	}
	for _, vector := range vectors {
		if similarity := cosine(vector, vector); math.Abs(similarity-1) > 1e-4 {
			t.Errorf("norm² %f", similarity)
		}
	}
	// French and English of the same sentence are closer than an unrelated
	// text: the model is multilingual.
	same, other := cosine(vectors[0], vectors[1]), cosine(vectors[0], vectors[2])
	if same <= other {
		t.Errorf("similarity %.3f (translation) <= %.3f (unrelated)", same, other)
	}
}

func TestRecordedUnauthorized(t *testing.T) {
	target, client := recordedTarget(t, "llamaserver_unauthorized", "wrong-key")
	if _, err := client.Embed(context.Background(), target, recordedTexts[:1]); !errors.Is(err, ports.ErrEmbeddingUnauthorized) {
		t.Fatalf("wrong key: %v", err)
	}
}
