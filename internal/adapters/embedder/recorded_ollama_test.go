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
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// Real responses of Ollama (nomic-embed-text, 768 dimensions), a provider
// of the catalog, recorded in testdata/recorded through the provider
// embedder as Kleia configures it. Ollama runs on the machine, so no
// request is billed:
//
//	ollama pull nomic-embed-text
//	KLEIA_RECORD=1 go test ./internal/adapters/embedder -run RecordedOllama

const ollamaModel = "nomic-embed-text"

var ollamaTexts = []string{
	"The committee meets on Monday about the budget",
	"Budget meeting with the committee on Monday",
	"Apple pie recipe",
}

// ollamaEmbedder is the embedder Kleia builds for the Ollama provider,
// recording or replaying the cassette name.
func ollamaEmbedder(t *testing.T, name, model string, dimensions int) *embedder.Provider {
	t.Helper()
	path := filepath.Join("testdata", "recorded", name+".cassette")
	if !cassette.Recording() {
		if _, err := os.Stat(path); err != nil {
			t.Skipf("cassette %s missing: record with %s=1", path, cassette.RecordEnv)
		}
	}
	provider, err := embedder.NewProvider(embedder.ProviderOptions{
		Provider: ports.ProviderConfig{ID: "ollama", Kind: "openai", BaseURL: openai.OllamaURL, Local: true},
		Model:    model, Dimensions: dimensions,
		Client: &embedder.Client{HTTP: &http.Client{Transport: &cassette.Transport{Path: path}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func TestRecordedOllamaEmbeddings(t *testing.T) {
	provider := ollamaEmbedder(t, "ollama_embeddings", ollamaModel, 768)
	if got := provider.Model(); got.ID != "ollama/"+ollamaModel {
		t.Errorf("model %q", got.ID)
	}
	vectors, err := provider.Embed(context.Background(), ports.EmbedDocument, ollamaTexts)
	if err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 3 || len(vectors[0]) != 768 {
		t.Fatalf("%d vectors of %d values", len(vectors), len(vectors[0]))
	}
	for _, vector := range vectors {
		if similarity := cosine(vector, vector); math.Abs(similarity-1) > 1e-3 {
			t.Errorf("norm² %f", similarity)
		}
	}
	same, other := cosine(vectors[0], vectors[1]), cosine(vectors[0], vectors[2])
	if same <= other {
		t.Errorf("similarity %.3f (paraphrase) <= %.3f (unrelated)", same, other)
	}
}

// A dimension set wrong in the settings is caught on the first answer.
func TestRecordedOllamaWrongDimensions(t *testing.T) {
	if cassette.Recording() {
		t.Skip("replays ollama_embeddings")
	}
	provider := ollamaEmbedder(t, "ollama_embeddings", ollamaModel, 1024)
	if _, err := provider.Embed(context.Background(), ports.EmbedDocument, ollamaTexts); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Fatalf("1024 dimensions for a 768 model: %v", err)
	}
}

func TestRecordedOllamaUnknownModel(t *testing.T) {
	provider := ollamaEmbedder(t, "ollama_unknown_model", "no-such-embedding-model", 768)
	if _, err := provider.Embed(context.Background(), ports.EmbedDocument, ollamaTexts[:1]); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Fatalf("unknown model: %v", err)
	}
}
