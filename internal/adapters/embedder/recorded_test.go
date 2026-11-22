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
	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// Real responses of the embedded llama-server (b12620, Granite Q8_0),
// recorded in testdata/recorded; the provider endpoint speaks the same
// protocol. No request is billed:
//
//	task llama:fetch
//	KLEIA_RECORD=1 KLEIA_TEST_MODEL=/path/to/granite.gguf go test ./internal/adapters/embedder -run Recorded
//
// Without KLEIA_RECORD the cassettes are replayed with no network and no
// server.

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
	target := embedder.Target{BaseURL: "http://replay.invalid/v1", Model: embedmodel.Granite.ID, Dimensions: embedmodel.Granite.Dimensions}
	if cassette.Recording() {
		model := os.Getenv("KLEIA_TEST_MODEL")
		if model == "" {
			t.Skip("KLEIA_TEST_MODEL names no model: recording impossible")
		}
		exe, err := llamaserver.Install(llamaserver.Payload(), t.TempDir())
		if err != nil {
			t.Skipf("no embedded runtime (task llama:fetch): %v", err)
		}
		self, _ := os.Executable()
		s := llamaserver.New(llamaserver.Options{
			Executable: func() (string, error) { return exe, nil }, Supervisor: self,
			Args: []string{"--model", model, "--ctx-size", "8192", "--batch-size", "2048", "--ubatch-size", "2048"},
		})
		t.Cleanup(func() { _ = s.Close() })
		ep, release, err := s.Acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		target.BaseURL = ep.BaseURL + "/v1"
		target.APIKey = ep.APIKey
		if key != "" {
			target.APIKey = key
		}
	} else if _, err := os.Stat(path); err != nil {
		t.Skipf("cassette %s missing: record with %s=1", path, cassette.RecordEnv)
	}
	return target, &embedder.Client{HTTP: &http.Client{Transport: &cassette.Transport{Path: path}}}
}

func cosine(a, b []float32) float64 {
	var dot float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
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
	for _, v := range vectors {
		if n := cosine(v, v); math.Abs(n-1) > 1e-4 {
			t.Errorf("norm² %f", n)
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
