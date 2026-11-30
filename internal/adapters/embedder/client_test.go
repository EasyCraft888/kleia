package embedder_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// openAIServer answers /v1/embeddings like OpenAI: vectors [i+1, 0, 0, 0]
// (not unit, in reverse order of their index), or the status it is told.
type openAIServer struct {
	*httptest.Server
	mu         sync.Mutex
	status     int
	dimensions int
	short      bool
	batches    [][]string
	auth       []string
}

func newOpenAI() *openAIServer {
	server := &openAIServer{dimensions: 4}
	server.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, incoming *http.Request) {
		var request struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(incoming.Body).Decode(&request)
		server.mu.Lock()
		server.batches = append(server.batches, request.Input)
		server.auth = append(server.auth, incoming.Header.Get("Authorization"))
		status, dimensions, short := server.status, server.dimensions, server.short
		server.mu.Unlock()
		if incoming.URL.Path != "/v1/embeddings" {
			http.NotFound(writer, incoming)
			return
		}
		if status != 0 {
			http.Error(writer, `{"error":{"message":"nope"}}`, status)
			return
		}
		type item struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		var data []item
		for i := len(request.Input) - 1; i >= 0; i-- {
			vector := make([]float32, dimensions)
			vector[0] = float32(i + 1)
			data = append(data, item{Index: i, Embedding: vector})
		}
		if short {
			data = data[1:]
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": data})
	}))
	return server
}

func target(server *openAIServer) embedder.Target {
	return embedder.Target{BaseURL: server.URL + "/v1/", APIKey: "k", Model: "m", Dimensions: 4}
}

func TestClientBatchesOrdersAndNormalises(t *testing.T) {
	server := newOpenAI()
	defer server.Close()
	client := &embedder.Client{Batch: 2}
	vectors, err := client.Embed(context.Background(), target(server), []string{"a", "b", "c", "d", "e"})
	if err != nil {
		t.Fatal(err)
	}
	if len(server.batches) != 3 || len(server.batches[2]) != 1 || server.auth[0] != "Bearer k" {
		t.Fatalf("batches %v, auth %v", server.batches, server.auth)
	}
	if len(vectors) != 5 {
		t.Fatalf("%d vectors", len(vectors))
	}
	for _, vector := range vectors {
		if math.Abs(float64(vector[0])-1) > 1e-6 {
			t.Fatalf("not a unit vector: %v", vector)
		}
	}
	if vectors, err := (&embedder.Client{}).Embed(context.Background(), target(server), nil); err != nil || len(vectors) != 0 {
		t.Fatalf("empty: %v %v", vectors, err)
	}
}

func TestClientMapsFailures(t *testing.T) {
	server := newOpenAI()
	defer server.Close()
	client := &embedder.Client{}
	for status, want := range map[int]error{
		http.StatusUnauthorized: ports.ErrEmbeddingUnauthorized, http.StatusForbidden: ports.ErrEmbeddingUnauthorized,
		http.StatusTooManyRequests: ports.ErrEmbeddingRateLimited, http.StatusInternalServerError: ports.ErrEmbeddingUnavailable,
	} {
		server.status = status
		if _, err := client.Embed(context.Background(), target(server), []string{"a"}); !errors.Is(err, want) {
			t.Errorf("%d: %v", status, err)
		}
	}
	server.status = 0
	server.short = true
	if _, err := client.Embed(context.Background(), target(server), []string{"a", "b"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("missing vector: %v", err)
	}
	server.short = false
	server.dimensions = 3
	if _, err := client.Embed(context.Background(), target(server), []string{"a"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("other dimensions: %v", err)
	}
	bad := embedder.Target{BaseURL: server.URL + "/other", Dimensions: 4}
	if _, err := client.Embed(context.Background(), bad, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("404: %v", err)
	}
	garbage := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { _, _ = writer.Write([]byte("{")) }))
	defer garbage.Close()
	if _, err := client.Embed(context.Background(), embedder.Target{BaseURL: garbage.URL}, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("garbage: %v", err)
	}
	garbage.Close()
	if _, err := client.Embed(context.Background(), embedder.Target{BaseURL: garbage.URL}, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("no server: %v", err)
	}
	if _, err := client.Embed(context.Background(), embedder.Target{BaseURL: "::"}, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("bad URL: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Embed(ctx, target(server), []string{"a"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestCodes(t *testing.T) {
	for err, want := range map[error]errcode.Code{
		ports.ErrEmbeddingUnauthorized:   errcode.KnowledgeEmbedderUnauthorized,
		ports.ErrEmbeddingRateLimited:    errcode.KnowledgeEmbedderRateLimited,
		ports.ErrEmbeddingUnavailable:    errcode.KnowledgeEmbedderUnavailable,
		context.Canceled:                 errcode.Cancelled,
		errors.New("connection refused"): errcode.KnowledgeEmbedderUnavailable,
		fmt.Errorf("embedder: %w", errcode.New(errcode.EmbeddingNotConfigured)): errcode.EmbeddingNotConfigured,
	} {
		if got := embedder.Code(err); got != want {
			t.Errorf("%v: %s, want %s", err, got, want)
		}
	}
}
