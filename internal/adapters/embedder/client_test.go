package embedder_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// openAIServer answers /v1/embeddings like OpenAI: vectors [i+1, 0, 0, 0]
// (not unit, in reverse order of their index), or the status it is told.
type openAIServer struct {
	*httptest.Server
	mu      sync.Mutex
	status  int
	dims    int
	short   bool
	batches [][]string
	auth    []string
}

func newOpenAI() *openAIServer {
	s := &openAIServer{dims: 4}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		s.mu.Lock()
		s.batches = append(s.batches, req.Input)
		s.auth = append(s.auth, r.Header.Get("Authorization"))
		status, dims, short := s.status, s.dims, s.short
		s.mu.Unlock()
		if r.URL.Path != "/v1/embeddings" {
			http.NotFound(w, r)
			return
		}
		if status != 0 {
			http.Error(w, `{"error":{"message":"nope"}}`, status)
			return
		}
		type item struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		var data []item
		for i := len(req.Input) - 1; i >= 0; i-- {
			v := make([]float32, dims)
			v[0] = float32(i + 1)
			data = append(data, item{Index: i, Embedding: v})
		}
		if short {
			data = data[1:]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	return s
}

func target(s *openAIServer) embedder.Target {
	return embedder.Target{BaseURL: s.URL + "/v1/", APIKey: "k", Model: "m", Dimensions: 4}
}

func TestClientBatchesOrdersAndNormalises(t *testing.T) {
	s := newOpenAI()
	defer s.Close()
	c := &embedder.Client{Batch: 2}
	vectors, err := c.Embed(context.Background(), target(s), []string{"a", "b", "c", "d", "e"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.batches) != 3 || len(s.batches[2]) != 1 || s.auth[0] != "Bearer k" {
		t.Fatalf("batches %v, auth %v", s.batches, s.auth)
	}
	if len(vectors) != 5 {
		t.Fatalf("%d vectors", len(vectors))
	}
	for _, v := range vectors {
		if math.Abs(float64(v[0])-1) > 1e-6 {
			t.Fatalf("not a unit vector: %v", v)
		}
	}
	if v, err := (&embedder.Client{}).Embed(context.Background(), target(s), nil); err != nil || len(v) != 0 {
		t.Fatalf("empty: %v %v", v, err)
	}
}

func TestClientMapsFailures(t *testing.T) {
	s := newOpenAI()
	defer s.Close()
	c := &embedder.Client{}
	for status, want := range map[int]error{
		http.StatusUnauthorized: ports.ErrEmbeddingUnauthorized, http.StatusForbidden: ports.ErrEmbeddingUnauthorized,
		http.StatusTooManyRequests: ports.ErrEmbeddingRateLimited, http.StatusInternalServerError: ports.ErrEmbeddingUnavailable,
	} {
		s.status = status
		if _, err := c.Embed(context.Background(), target(s), []string{"a"}); !errors.Is(err, want) {
			t.Errorf("%d: %v", status, err)
		}
	}
	s.status = 0
	s.short = true
	if _, err := c.Embed(context.Background(), target(s), []string{"a", "b"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("missing vector: %v", err)
	}
	s.short = false
	s.dims = 3
	if _, err := c.Embed(context.Background(), target(s), []string{"a"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("other dimensions: %v", err)
	}
	bad := embedder.Target{BaseURL: s.URL + "/other", Dimensions: 4}
	if _, err := c.Embed(context.Background(), bad, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("404: %v", err)
	}
	garbage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{")) }))
	defer garbage.Close()
	if _, err := c.Embed(context.Background(), embedder.Target{BaseURL: garbage.URL}, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("garbage: %v", err)
	}
	garbage.Close()
	if _, err := c.Embed(context.Background(), embedder.Target{BaseURL: garbage.URL}, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("no server: %v", err)
	}
	if _, err := c.Embed(context.Background(), embedder.Target{BaseURL: "::"}, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("bad URL: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Embed(ctx, target(s), []string{"a"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestCodes(t *testing.T) {
	for err, want := range map[error]errcode.Code{
		embedder.ErrRuntimeMissing:     errcode.KnowledgeRuntimeMissing,
		embedder.ErrModelDownload:      errcode.KnowledgeModelDownloadFailed,
		ports.ErrEmbeddingUnauthorized: errcode.KnowledgeEmbedderUnauthorized,
		ports.ErrEmbeddingRateLimited:  errcode.KnowledgeEmbedderRateLimited,
		ports.ErrEmbeddingUnavailable:  errcode.KnowledgeEmbedderUnavailable,
		context.Canceled:               errcode.Cancelled,
		llamaserver.ErrStartFailed:     errcode.KnowledgeEmbedderUnavailable,
		embedmodel.ErrCorrupted:        errcode.KnowledgeEmbedderUnavailable,
	} {
		if got := embedder.Code(err); got != want {
			t.Errorf("%v: %s, want %s", err, got, want)
		}
	}
}
