package gateway

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The semantic index of the gateway (ADR 0084 § Index): Kleia's own index
// API over the Index upstream, one index per computer. Each installation
// of Kleia sends its id; the collection is derived from the caller's
// identity and that id, never named by the client.

// Index is the semantic index of one collection: the port, plus the
// read-only Check of the store's connection test.
type Index interface {
	ports.KnowledgeIndex
	// Check tests the index, reading only.
	Check(ctx context.Context) error
}

// Installation is the id of one installation of Kleia: a canonical
// lowercase UUID. It separates computers, not users: it is no credential.
type Installation string

// ErrInvalidInstallation means a call carries no installation id, several,
// or one that is not a canonical lowercase UUID. It travels as
// knowledge.store_rejected.
var ErrInvalidInstallation = errors.New("gateway: invalid installation id")

// ParseInstallation reads an installation id: a UUID written as 36
// lowercase hexadecimal characters and hyphens (8-4-4-4-12).
func ParseInstallation(raw string) (Installation, error) {
	if !canonicalUUID(raw) {
		return "", rejected(ErrInvalidInstallation)
	}
	return Installation(raw), nil
}

func canonicalUUID(raw string) bool {
	if len(raw) != 36 {
		return false
	}
	for i := range len(raw) {
		character := raw[i]
		switch i {
		case 8, 13, 18, 23:
			if character != '-' {
				return false
			}
		default:
			if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
				return false
			}
		}
	}
	return true
}

// collectionFor is the collection of an identity's installation:
// "<base>-<installation>" for DefaultIdentity, "<base>-<identity>-<installation>"
// otherwise.
func collectionFor(base string, id Identity, installation Installation) string {
	if id == DefaultIdentity {
		return base + "-" + string(installation)
	}
	return base + "-" + string(id) + "-" + string(installation)
}

// indexKey is what an index is cached by.
type indexKey struct {
	id           Identity
	installation Installation
}

// IndexFor is the index of the caller's identity (from ctx) and
// installation, opened once by the Index upstream and kept for the
// gateway's life; a failure to open it is not kept. With no Index
// upstream, ErrNotConfigured.
func (gateway *Gateway) IndexFor(ctx context.Context, installation Installation) (Index, error) {
	if gateway.upstreams.Index == nil {
		return nil, notConfigured(ports.CapabilityVectorStore)
	}
	id, ok := IdentityFrom(ctx)
	if !ok {
		return nil, ErrUnauthenticated
	}
	key := indexKey{id: id, installation: installation}
	gateway.indexMu.Lock()
	defer gateway.indexMu.Unlock()
	if index, ok := gateway.indexes[key]; ok {
		return index, nil
	}
	index, err := gateway.upstreams.Index(collectionFor(gateway.upstreams.Collection, id, installation))
	if err != nil {
		return nil, fmt.Errorf("gateway: open the index: %w", err)
	}
	if gateway.indexes == nil {
		gateway.indexes = map[indexKey]Index{}
	}
	gateway.indexes[key] = index
	return index, nil
}

// Limits of an Upsert stream.
const (
	// MaxUpsertBatchBytes bounds one batch of chunks, as encoded.
	MaxUpsertBatchBytes = 4 << 20
	// MaxUpsertBytes bounds the chunks of one source, as encoded.
	MaxUpsertBytes = 64 << 20
)

// Upsert gathers the parts of an Upsert stream: the source first and once,
// then batches of chunks in their order. Commit writes them all at once;
// an Upsert never committed writes nothing.
type Upsert struct {
	index  Index
	source *ports.KnowledgeSource
	chunks []ports.KnowledgeChunk
	size   int
}

// BeginUpsert opens an Upsert on the caller's index.
func (gateway *Gateway) BeginUpsert(ctx context.Context, installation Installation) (*Upsert, error) {
	index, err := gateway.IndexFor(ctx, installation)
	if err != nil {
		return nil, err
	}
	return &Upsert{index: index}, nil
}

// Source sets the source written: once, before any chunk.
func (upsert *Upsert) Source(source ports.KnowledgeSource) error {
	if upsert.source != nil {
		return rejected(errors.New("gateway: upsert: a second source"))
	}
	if len(upsert.chunks) > 0 {
		return rejected(errors.New("gateway: upsert: chunks before the source"))
	}
	upsert.source = &source
	return nil
}

// Chunks adds a batch of chunks, of size bytes as encoded: after the
// source, at most MaxUpsertBatchBytes, and MaxUpsertBytes in all.
func (upsert *Upsert) Chunks(chunks []ports.KnowledgeChunk, size int) error {
	switch {
	case upsert.source == nil:
		return rejected(errors.New("gateway: upsert: chunks before the source"))
	case size > MaxUpsertBatchBytes:
		return rejected(fmt.Errorf("gateway: upsert: a batch of %d bytes", size))
	case upsert.size+size > MaxUpsertBytes:
		return rejected(fmt.Errorf("gateway: upsert: more than %d bytes", MaxUpsertBytes))
	}
	upsert.size += size
	upsert.chunks = append(upsert.chunks, chunks...)
	return nil
}

// Commit writes the source and its chunks, once. A stream with no source
// is refused.
func (upsert *Upsert) Commit(ctx context.Context) error {
	if upsert.source == nil {
		return rejected(errors.New("gateway: upsert: no source"))
	}
	if err := upsert.index.Upsert(ctx, *upsert.source, upsert.chunks); err != nil {
		return fmt.Errorf("gateway: upsert: %w", err)
	}
	return nil
}

// rejected is cause coded knowledge.store_rejected: a request the gateway
// refuses.
func rejected(cause error) error {
	return errcode.Wrap(errcode.KnowledgeStoreRejected, cause)
}
