package ports

import (
	"context"
	"errors"
)

// Embedder is the embedding port (E16): it turns texts into vectors whose
// distance reflects their meaning. The default implementation runs a model
// locally; an OpenAI-compatible provider is the user's choice
// (ADR 0014).
type Embedder interface {
	// Model names the model behind the embedder and the size of its
	// vectors. Vectors of two different models are never compared: a
	// change of model means a full reindex.
	Model() EmbeddingModel
	// Embed returns one vector of Model().Dimensions values per text, in
	// the order of the texts. The purpose lets the embedder add the
	// model's query or document prompt. An empty batch returns no vector
	// and no error.
	Embed(ctx context.Context, purpose EmbedPurpose, texts []string) ([][]float32, error)
}

// EmbeddingModel identifies an embedding model and the size of its vectors.
type EmbeddingModel struct {
	ID         string
	Dimensions int
}

// EmbedPurpose says what a text is embedded for. Some models expect a
// different prompt for a search query and for an indexed document.
type EmbedPurpose int

const (
	// EmbedDocument is a text stored in the index.
	EmbedDocument EmbedPurpose = iota
	// EmbedQuery is a search query compared with the index.
	EmbedQuery
)

// String names the purpose, for logs and error messages.
func (p EmbedPurpose) String() string {
	switch p {
	case EmbedDocument:
		return "document"
	case EmbedQuery:
		return "query"
	}
	return "unknown"
}

// Failures of an embedder. Adapters wrap them; callers test them with
// errors.Is, never an adapter's own error.
var (
	// ErrEmbeddingUnauthorized: the provider refused the key (401, 403).
	ErrEmbeddingUnauthorized = errors.New("embedding: unauthorized")
	// ErrEmbeddingRateLimited: the provider's rate limit is reached (429).
	ErrEmbeddingRateLimited = errors.New("embedding: rate limited")
	// ErrEmbeddingUnavailable: the embedder cannot answer (the local
	// runtime does not start, the model is missing, a network failure, any
	// other non-2xx status or an unreadable response).
	ErrEmbeddingUnavailable = errors.New("embedding: unavailable")
	// ErrEmbeddingMismatch: the embedder answered, but not one vector of
	// the announced dimensions per text.
	ErrEmbeddingMismatch = errors.New("embedding: unexpected vectors")
)
