// Package embedder implements ports.Embedder over the OpenAI-compatible
// /v1/embeddings endpoint (ADR 0014): Local runs the embedded llama-server
// with the downloaded model, the default that needs no configuration;
// Provider calls a provider of the settings, the user's choice. Both share
// Client.
package embedder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultBatch is the number of texts sent per request.
const DefaultBatch = 32

// maxErrorBody bounds the error body kept for the logs.
const maxErrorBody = 4096

// Client sends texts to an OpenAI-compatible /v1/embeddings endpoint, in
// batches, and maps the failures to the port's errors.
type Client struct {
	HTTP  *http.Client // nil: http.DefaultClient
	Batch int          // texts per request; zero: DefaultBatch
}

// Target is where a request goes.
type Target struct {
	BaseURL string // up to /v1, without a trailing slash
	APIKey  string // empty: no authentication
	Model   string
	// Dimensions is the expected size of the vectors: a vector of another
	// size fails with ports.ErrEmbeddingMismatch.
	Dimensions int
}

type embeddingsRequest struct {
	Model          string   `json:"model,omitempty"`
	Input          []string `json:"input"`
	EncodingFormat string   `json:"encoding_format"`
}

type embeddingsResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

// Embed returns one unit vector per text, in order.
func (c *Client) Embed(ctx context.Context, t Target, texts []string) ([][]float32, error) {
	batch := c.Batch
	if batch <= 0 {
		batch = DefaultBatch
	}
	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += batch {
		vectors, err := c.batch(ctx, t, texts[start:min(start+batch, len(texts))])
		if err != nil {
			return nil, err
		}
		out = append(out, vectors...)
	}
	return out, nil
}

func (c *Client) batch(ctx context.Context, t Target, texts []string) ([][]float32, error) {
	body, err := json.Marshal(embeddingsRequest{Model: t.Model, Input: texts, EncodingFormat: "float"})
	if err != nil {
		return nil, fmt.Errorf("embedder: request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(t.BaseURL, "/")+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("embedder: request: %w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if t.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+t.APIKey)
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("embedder: %w", ctx.Err())
		}
		return nil, fmt.Errorf("embedder: %w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, fmt.Errorf("embedder: %s: %w: %s", resp.Status, statusError(resp.StatusCode), bytes.TrimSpace(detail))
	}
	var decoded embeddingsResponse
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return nil, fmt.Errorf("embedder: response: %w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	if len(decoded.Data) != len(texts) {
		return nil, fmt.Errorf("embedder: %d vectors for %d texts: %w", len(decoded.Data), len(texts), ports.ErrEmbeddingMismatch)
	}
	sort.Slice(decoded.Data, func(i, j int) bool { return decoded.Data[i].Index < decoded.Data[j].Index })
	out := make([][]float32, len(texts))
	for i, d := range decoded.Data {
		if d.Index != i || (t.Dimensions > 0 && len(d.Embedding) != t.Dimensions) || len(d.Embedding) == 0 {
			return nil, fmt.Errorf("embedder: vector %d of %d values, want %d: %w", d.Index, len(d.Embedding), t.Dimensions, ports.ErrEmbeddingMismatch)
		}
		out[i] = normalize(d.Embedding)
	}
	return out, nil
}

func statusError(status int) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ports.ErrEmbeddingUnauthorized
	case http.StatusTooManyRequests:
		return ports.ErrEmbeddingRateLimited
	}
	return ports.ErrEmbeddingUnavailable
}

// normalize scales a vector to unit length: the index quantises unit
// vectors. A zero vector is kept.
func normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return v
	}
	n := float32(math.Sqrt(sum))
	for i := range v {
		v[i] /= n
	}
	return v
}

// Code maps an embedding failure to the error code the interface shows.
func Code(err error) errcode.Code {
	switch {
	case errors.Is(err, ErrRuntimeMissing):
		return errcode.KnowledgeRuntimeMissing
	case errors.Is(err, ErrModelDownload):
		return errcode.KnowledgeModelDownloadFailed
	case errors.Is(err, ports.ErrEmbeddingUnauthorized):
		return errcode.KnowledgeEmbedderUnauthorized
	case errors.Is(err, ports.ErrEmbeddingRateLimited):
		return errcode.KnowledgeEmbedderRateLimited
	case errors.Is(err, context.Canceled):
		return errcode.Cancelled
	}
	return errcode.KnowledgeEmbedderUnavailable
}
