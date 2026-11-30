// Package embedder implements ports.Embedder over the OpenAI-compatible
// /v1/embeddings endpoint (ADR 0014): Provider calls the provider the user
// chose among the settings' (ADR 0057), through Client; the toolkit
// gateway builds its llama-server upstream with it too (ADR 0084). Select
// hands a choice of the Kleia toolkit to the gateway's client. Kleia embeds
// no embedding runtime (E38-17).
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
func (client *Client) Embed(ctx context.Context, target Target, texts []string) ([][]float32, error) {
	batch := client.Batch
	if batch <= 0 {
		batch = DefaultBatch
	}
	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += batch {
		vectors, err := client.batch(ctx, target, texts[start:min(start+batch, len(texts))])
		if err != nil {
			return nil, err
		}
		out = append(out, vectors...)
	}
	return out, nil
}

func (client *Client) batch(ctx context.Context, target Target, texts []string) ([][]float32, error) {
	body, err := json.Marshal(embeddingsRequest{Model: target.Model, Input: texts, EncodingFormat: "float"})
	if err != nil {
		return nil, fmt.Errorf("embedder: request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(target.BaseURL, "/")+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("embedder: request: %w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	request.Header.Set("Content-Type", "application/json")
	if target.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+target.APIKey)
	}
	httpClient := client.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	response, err := httpClient.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("embedder: %w", ctx.Err())
		}
		return nil, fmt.Errorf("embedder: %w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode/100 != 2 {
		detail, _ := io.ReadAll(io.LimitReader(response.Body, maxErrorBody))
		return nil, fmt.Errorf("embedder: %s: %w: %s", response.Status, statusError(response.StatusCode), bytes.TrimSpace(detail))
	}
	var decoded embeddingsResponse
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		return nil, fmt.Errorf("embedder: response: %w: %w", ports.ErrEmbeddingUnavailable, err)
	}
	if len(decoded.Data) != len(texts) {
		return nil, fmt.Errorf("embedder: %d vectors for %d texts: %w", len(decoded.Data), len(texts), ports.ErrEmbeddingMismatch)
	}
	sort.Slice(decoded.Data, func(left, right int) bool { return decoded.Data[left].Index < decoded.Data[right].Index })
	out := make([][]float32, len(texts))
	for i, item := range decoded.Data {
		if item.Index != i || (target.Dimensions > 0 && len(item.Embedding) != target.Dimensions) || len(item.Embedding) == 0 {
			return nil, fmt.Errorf("embedder: vector %d of %d values, want %d: %w", item.Index, len(item.Embedding), target.Dimensions, ports.ErrEmbeddingMismatch)
		}
		out[i] = normalize(item.Embedding)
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
func normalize(vector []float32) []float32 {
	var sum float64
	for _, component := range vector {
		sum += float64(component) * float64(component)
	}
	if sum == 0 {
		return vector
	}
	norm := float32(math.Sqrt(sum))
	for i := range vector {
		vector[i] /= norm
	}
	return vector
}

// Code maps an embedding failure to the error code the interface shows:
// the code of a coded failure (embedding.not_configured,
// settings.unknown_provider…), otherwise the embedder's.
func Code(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	switch {
	case errors.Is(err, ports.ErrEmbeddingUnauthorized):
		return errcode.KnowledgeEmbedderUnauthorized
	case errors.Is(err, ports.ErrEmbeddingRateLimited):
		return errcode.KnowledgeEmbedderRateLimited
	case errors.Is(err, context.Canceled):
		return errcode.Cancelled
	}
	return errcode.KnowledgeEmbedderUnavailable
}
