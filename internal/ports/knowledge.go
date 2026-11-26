package ports

import (
	"context"
	"errors"
	"time"
)

// KnowledgeIndex is the semantic search index (E16): text chunks of the
// user's sources with their vectors, searched by meaning and by keyword. It
// is derived data, rebuilt from the sources at will (ADR 0014).
//
// Every vector of the index comes from one embedding model, set by
// SetModel. The index has its own store, apart from the conversations.
type KnowledgeIndex interface {
	// SetModel declares the model of the vectors to come. When it differs
	// from the model of the indexed chunks, the index is emptied and
	// rebuild is true: vectors of two models are never compared, so every
	// source must be embedded again.
	SetModel(ctx context.Context, m EmbeddingModel) (rebuild bool, err error)
	// Model returns the model of the index, zero before the first SetModel.
	Model(ctx context.Context) (EmbeddingModel, error)
	// Upsert replaces every chunk of a source with chunks, whose vectors
	// come from the index's model (ErrKnowledgeModelMismatch otherwise). A
	// source with no chunk is recorded with its fingerprint, so an empty
	// file is not read again until it changes.
	Upsert(ctx context.Context, src KnowledgeSource, chunks []KnowledgeChunk) error
	// Search returns at most q.Limit chunks, the most relevant first,
	// merging the nearest vectors and the best keyword matches.
	Search(ctx context.Context, q KnowledgeQuery) ([]KnowledgeHit, error)
	// Forget removes a source with all its chunks and vectors. Forgetting
	// an unknown source is not an error.
	Forget(ctx context.Context, ref KnowledgeRef) error
	// Sources lists the indexed sources, by kind then reference.
	Sources(ctx context.Context) ([]KnowledgeSource, error)
}

// KnowledgeRef identifies a source of the index: its kind ("file" today;
// notes, emails and memories later) and its reference within the kind (an
// absolute path for a file).
type KnowledgeRef struct {
	Kind string
	Ref  string
}

// Kinds of knowledge sources.
const (
	KnowledgeFile = "file"
)

// KnowledgeSource is an indexed source.
type KnowledgeSource struct {
	KnowledgeRef
	// Fingerprint is the content's fingerprint when it was indexed: a
	// source whose fingerprint did not change is not embedded again.
	Fingerprint string
	// Chunks is the number of chunks of the source (read back only).
	Chunks    int
	IndexedAt time.Time
}

// KnowledgeChunk is a piece of a source and its vector.
type KnowledgeChunk struct {
	Text   string
	Vector []float32
}

// KnowledgeQuery is a search of the index. Text feeds the keyword search;
// Vector, the query's embedding, feeds the vector search. Either may be
// empty. Limit <= 0 asks for KnowledgeDefaultResults; above
// KnowledgeMaxResults it is capped.
type KnowledgeQuery struct {
	Text   string
	Vector []float32
	Limit  int
}

// KnowledgeHit is a chunk found by a search.
type KnowledgeHit struct {
	KnowledgeRef
	// Chunk is the position of the chunk in its source, from 0.
	Chunk int
	Text  string
	// Score is the fused relevance: higher is better, only comparable
	// within one search.
	Score float64
}

// Bounds of the number of results of a knowledge search.
const (
	KnowledgeDefaultResults = 8
	KnowledgeMaxResults     = 50
)

// Failures of the knowledge index.
var (
	// ErrKnowledgeModelMismatch: the vectors given do not come from the
	// index's model (no model set, another model, or other dimensions).
	ErrKnowledgeModelMismatch = errors.New("knowledge: vectors of another model")
	// ErrKnowledgeStoreUnreachable: a remote store did not answer, failed
	// or answered something unreadable (E38-11).
	ErrKnowledgeStoreUnreachable = errors.New("knowledge: store unreachable")
	// ErrKnowledgeStoreUnauthorized: a remote store refused the key.
	ErrKnowledgeStoreUnauthorized = errors.New("knowledge: store refused the key")
	// ErrKnowledgeStoreKey: the key of a remote store could not be read
	// (missing, empty, for another address, or the keychain unavailable).
	ErrKnowledgeStoreKey = errors.New("knowledge: store key unavailable")
)
