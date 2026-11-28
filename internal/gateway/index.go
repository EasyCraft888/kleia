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
func ParseInstallation(s string) (Installation, error) {
	if !canonicalUUID(s) {
		return "", rejected(ErrInvalidInstallation)
	}
	return Installation(s), nil
}

func canonicalUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return false
			}
		}
	}
	return true
}

// collectionFor is the collection of an identity's installation:
// "<base>-<installation>" for DefaultIdentity, "<base>-<identity>-<installation>"
// otherwise.
func collectionFor(base string, id Identity, inst Installation) string {
	if id == DefaultIdentity {
		return base + "-" + string(inst)
	}
	return base + "-" + string(id) + "-" + string(inst)
}

// indexKey is what an index is cached by.
type indexKey struct {
	id   Identity
	inst Installation
}

// IndexFor is the index of the caller's identity (from ctx) and
// installation, opened once by the Index upstream and kept for the
// gateway's life; a failure to open it is not kept. With no Index
// upstream, ErrNotConfigured.
func (g *Gateway) IndexFor(ctx context.Context, inst Installation) (Index, error) {
	if g.up.Index == nil {
		return nil, notConfigured(ports.CapabilityVectorStore)
	}
	id, ok := IdentityFrom(ctx)
	if !ok {
		return nil, ErrUnauthenticated
	}
	k := indexKey{id: id, inst: inst}
	g.indexMu.Lock()
	defer g.indexMu.Unlock()
	if x, ok := g.indexes[k]; ok {
		return x, nil
	}
	x, err := g.up.Index(collectionFor(g.up.Collection, id, inst))
	if err != nil {
		return nil, fmt.Errorf("gateway: open the index: %w", err)
	}
	if g.indexes == nil {
		g.indexes = map[indexKey]Index{}
	}
	g.indexes[k] = x
	return x, nil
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
	src    *ports.KnowledgeSource
	chunks []ports.KnowledgeChunk
	size   int
}

// BeginUpsert opens an Upsert on the caller's index.
func (g *Gateway) BeginUpsert(ctx context.Context, inst Installation) (*Upsert, error) {
	x, err := g.IndexFor(ctx, inst)
	if err != nil {
		return nil, err
	}
	return &Upsert{index: x}, nil
}

// Source sets the source written: once, before any chunk.
func (u *Upsert) Source(src ports.KnowledgeSource) error {
	if u.src != nil {
		return rejected(errors.New("gateway: upsert: a second source"))
	}
	if len(u.chunks) > 0 {
		return rejected(errors.New("gateway: upsert: chunks before the source"))
	}
	u.src = &src
	return nil
}

// Chunks adds a batch of chunks, of size bytes as encoded: after the
// source, at most MaxUpsertBatchBytes, and MaxUpsertBytes in all.
func (u *Upsert) Chunks(chunks []ports.KnowledgeChunk, size int) error {
	switch {
	case u.src == nil:
		return rejected(errors.New("gateway: upsert: chunks before the source"))
	case size > MaxUpsertBatchBytes:
		return rejected(fmt.Errorf("gateway: upsert: a batch of %d bytes", size))
	case u.size+size > MaxUpsertBytes:
		return rejected(fmt.Errorf("gateway: upsert: more than %d bytes", MaxUpsertBytes))
	}
	u.size += size
	u.chunks = append(u.chunks, chunks...)
	return nil
}

// Commit writes the source and its chunks, once. A stream with no source
// is refused.
func (u *Upsert) Commit(ctx context.Context) error {
	if u.src == nil {
		return rejected(errors.New("gateway: upsert: no source"))
	}
	if err := u.index.Upsert(ctx, *u.src, u.chunks); err != nil {
		return fmt.Errorf("gateway: upsert: %w", err)
	}
	return nil
}

// rejected is cause coded knowledge.store_rejected: a request the gateway
// refuses.
func rejected(cause error) error {
	return errcode.Wrap(errcode.KnowledgeStoreRejected, cause)
}
