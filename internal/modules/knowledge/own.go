package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"

	"github.com/easycraft/kleia/internal/ports"
)

// own is a feed of Kleia's own content, which is not a file: the notes,
// the conversations and the memory (ADR 0066, 0068). It lists every item
// of its kind while a source includes the kind, whatever its rules, and
// reads the items one at a time.
type own struct {
	kind string
	// list returns every item to index, with its fingerprint.
	list func(ctx context.Context) ([]ports.KnowledgeItem, error)
	// read returns the sections of an item; an item gone since list is an
	// error, and the read goes on without it.
	read func(ctx context.Context, ref string) ([]ports.KnowledgeSection, error)
}

var _ ports.KnowledgeFeed = own{}

func (o own) Kind() string { return o.kind }

// List lists nothing while no scope includes the kind: the pass forgets
// what it indexed. A store that cannot be listed holds what is indexed,
// until a pass that can.
func (o own) List(ctx context.Context, sources []ports.KnowledgeScopeSource, indexed []ports.KnowledgeSource) (ports.KnowledgeListing, error) {
	if len(sources) == 0 {
		return ports.KnowledgeListing{}, nil
	}
	items, err := o.list(ctx)
	if err != nil {
		slog.Warn("knowledge: list", "kind", o.kind, "err", err)
		held := make([]string, 0, len(indexed))
		for _, s := range indexed {
			held = append(held, s.Ref)
		}
		return ports.KnowledgeListing{Held: held}, nil
	}
	return ports.KnowledgeListing{Items: items}, nil
}

// Read reads the items of refs in order; an item that cannot be read is
// skipped.
func (o own) Read(ctx context.Context, refs []string, each func(ref string, sections []ports.KnowledgeSection) error) ([]ports.KnowledgeFeedFailure, error) {
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("knowledge: %w", err)
		}
		sections, err := o.read(ctx, ref)
		if err != nil {
			slog.Warn("knowledge: read", "kind", o.kind, "ref", ref, "err", err)
			continue
		}
		if err := each(ref, sections); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// Fingerprint is the fingerprint of an indexed text: its SHA-256.
func Fingerprint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
