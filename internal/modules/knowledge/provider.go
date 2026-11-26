package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/ports"
)

// Provider is a kind of Kleia's own content the indexer reads, which is not
// a file: the notes, then the conversations and the memory (ADR 0066). A
// pass lists its items, embeds those whose fingerprint changed and forgets
// the indexed ones it no longer lists.
type Provider interface {
	// Kind is the kind of the items (ports.KnowledgeNote…).
	Kind() string
	// List returns every item to index, with its fingerprint.
	List(ctx context.Context) ([]Item, error)
	// Read returns the sections of an item; an item gone since List is an
	// error, and the pass goes on without it.
	Read(ctx context.Context, ref string) ([]Section, error)
}

// Item is an item of a provider: its reference and the fingerprint of the
// text it indexes.
type Item struct {
	Ref         string
	Fingerprint string
	// Later: the item is still changing (a conversation going on); the
	// pass leaves it as it is indexed, or not indexed, and reads no
	// fingerprint.
	Later bool
}

// Section is a part of an item, chunked on its own; its chunks carry its
// metadata.
type Section struct {
	Text string
	Meta ports.KnowledgeMeta
}

// Fingerprint is the fingerprint of an indexed text: its SHA-256.
func Fingerprint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// WhileIncluded is p, listing nothing while no scope of settings includes
// its kind: a pass then forgets what it indexed.
func WhileIncluded(settings func() ports.KnowledgeSettings, p Provider) Provider {
	return included{Provider: p, settings: settings}
}

type included struct {
	Provider
	settings func() ports.KnowledgeSettings
}

func (i included) List(ctx context.Context) ([]Item, error) {
	if !scope.Includes(i.settings(), i.Kind()) {
		return nil, nil
	}
	return i.Provider.List(ctx) //nolint:wrapcheck // a pass-through: the indexer wraps
}

// pending is an item of a provider the pass reads.
type pending struct {
	provider Provider
	Item
	indexed bool // its fingerprint is the indexed one
}

// listProviders lists the items of every provider and forgets the indexed
// ones no longer listed. A provider that cannot list is left as it is
// indexed, until a pass that can.
func (ix *Indexer) listProviders(ctx context.Context, indexed []ports.KnowledgeSource) ([]pending, error) {
	// What was deleted before this pass lists is not listed.
	ix.write.Lock()
	ix.deleted = nil
	ix.write.Unlock()
	var out []pending
	for _, p := range ix.deps.Providers {
		items, err := p.List(ctx)
		if err != nil {
			slog.Warn("knowledge: provider", "kind", p.Kind(), "err", err)
			continue
		}
		listed := map[string]string{}
		for _, it := range items {
			listed[it.Ref] = it.Fingerprint
		}
		fingerprints := map[string]string{}
		for _, s := range indexed {
			if s.Kind != p.Kind() {
				continue
			}
			if _, ok := listed[s.Ref]; !ok {
				if err := ix.deps.Index.Forget(ctx, s.KnowledgeRef); err != nil {
					return nil, fmt.Errorf("knowledge: forget %s %s: %w", s.Kind, s.Ref, err)
				}
				continue
			}
			fingerprints[s.Ref] = s.Fingerprint
		}
		for _, it := range items {
			out = append(out, pending{provider: p, Item: it, indexed: it.Later || fingerprints[it.Ref] == it.Fingerprint})
		}
	}
	return out, nil
}

// provide embeds and stores the items whose fingerprint changed, counting
// each in p.
func (ix *Indexer) provide(ctx context.Context, emb ports.Embedder, items []pending, p *Progress) error {
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("knowledge: %w", err)
		}
		if it.indexed {
			p.Done++
			continue
		}
		sections, err := it.provider.Read(ctx, it.Ref)
		if err != nil {
			slog.Warn("knowledge: provider", "kind", it.provider.Kind(), "ref", it.Ref, "err", err)
			p.Done++
			continue
		}
		var texts []string
		var metas []ports.KnowledgeMeta
		for _, s := range sections {
			for _, c := range Chunk(s.Text) {
				texts = append(texts, c)
				metas = append(metas, s.Meta)
			}
		}
		chunks, err := ix.embed(ctx, emb, texts)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("knowledge: %w", err) // what the old settings produced is not stored
		}
		for i := range chunks {
			chunks[i].Meta = metas[i]
		}
		if err := ix.store(ctx, ports.KnowledgeSource{
			KnowledgeRef: ports.KnowledgeRef{Kind: it.provider.Kind(), Ref: it.Ref}, Fingerprint: it.Fingerprint,
		}, chunks); err != nil {
			return err
		}
		p.Done++
		ix.set(*p)
	}
	return nil
}

// store stores an item, unless it was deleted since the pass listed it.
func (ix *Indexer) store(ctx context.Context, src ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	ix.write.Lock()
	defer ix.write.Unlock()
	if ix.deleted[src.KnowledgeRef] {
		return nil
	}
	if err := ix.deps.Index.Upsert(ctx, src, chunks); err != nil {
		return fmt.Errorf("knowledge: store %s %s: %w", src.Kind, src.Ref, err)
	}
	return nil
}

// Deleted tells the indexer an item of a provider was deleted, before its
// chunks are forgotten: the running pass, which may have listed it, does
// not store it again.
func (ix *Indexer) Deleted(ref ports.KnowledgeRef) {
	ix.write.Lock()
	defer ix.write.Unlock()
	if ix.deleted == nil {
		ix.deleted = map[ports.KnowledgeRef]bool{}
	}
	ix.deleted[ref] = true
}
