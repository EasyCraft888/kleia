package knowledge_test

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// memIndex is an in-memory ports.KnowledgeIndex: the module's tests cannot
// import the SQLite adapter (the acceptance scenarios run the real one).
type memIndex struct {
	mu      sync.Mutex
	model   ports.EmbeddingModel
	sources map[ports.KnowledgeRef]ports.KnowledgeSource
	chunks  map[ports.KnowledgeRef][]ports.KnowledgeChunk
	upserts []string
	fail    error
}

func newMemIndex() *memIndex {
	return &memIndex{sources: map[ports.KnowledgeRef]ports.KnowledgeSource{}, chunks: map[ports.KnowledgeRef][]ports.KnowledgeChunk{}}
}

func (m *memIndex) SetModel(_ context.Context, model ports.EmbeddingModel) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return false, m.fail
	}
	if m.model == model {
		return false, nil
	}
	m.model = model
	m.sources = map[ports.KnowledgeRef]ports.KnowledgeSource{}
	m.chunks = map[ports.KnowledgeRef][]ports.KnowledgeChunk{}
	return true, nil
}

func (m *memIndex) Model(context.Context) (ports.EmbeddingModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.model, nil
}

func (m *memIndex) Upsert(_ context.Context, src ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range chunks {
		if len(c.Vector) != m.model.Dimensions {
			return ports.ErrKnowledgeModelMismatch
		}
	}
	src.Chunks = len(chunks)
	m.sources[src.KnowledgeRef] = src
	m.chunks[src.KnowledgeRef] = chunks
	m.upserts = append(m.upserts, src.Ref)
	return nil
}

func (m *memIndex) Search(_ context.Context, q ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	var hits []ports.KnowledgeHit
	for ref, chunks := range m.chunks {
		for i, c := range chunks {
			if q.Filter != nil && !q.Filter.Matches(ref, c.Meta) {
				continue
			}
			var score float64
			if q.Vector != nil {
				score = embeddertest.Cosine(q.Vector, c.Vector)
			}
			for _, w := range embeddertest.Words(q.Text) {
				if slices.Contains(embeddertest.Words(c.Text), w) {
					score++
				}
			}
			if score > 0.5 {
				hits = append(hits, ports.KnowledgeHit{KnowledgeRef: ref, Chunk: i, Text: c.Text, Score: score, Meta: c.Meta})
			}
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	limit := q.Limit
	if limit <= 0 {
		limit = ports.KnowledgeDefaultResults
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func (m *memIndex) Forget(_ context.Context, ref ports.KnowledgeRef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sources, ref)
	delete(m.chunks, ref)
	return nil
}

func (m *memIndex) Sources(context.Context) ([]ports.KnowledgeSource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	var out []ports.KnowledgeSource
	for _, s := range m.sources {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ref < out[j].Ref })
	return out, nil
}

func (m *memIndex) refs() []string {
	sources, _ := m.Sources(context.Background())
	var out []string
	for _, s := range sources {
		out = append(out, s.Ref)
	}
	return out
}

func (m *memIndex) text(ref string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var parts []string
	for _, c := range m.chunks[ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: ref}] {
		parts = append(parts, c.Text)
	}
	return strings.Join(parts, "|")
}

var errBroken = errors.New("broken")

// includes is a scope that includes kinds, every item of each.
func includes(kinds ...string) func() []ports.KnowledgeScope {
	return func() []ports.KnowledgeScope {
		s := ports.KnowledgeScope{ID: "default"}
		for _, k := range kinds {
			s.Sources = append(s.Sources, ports.KnowledgeScopeSource{Kind: k})
		}
		return []ports.KnowledgeScope{s}
	}
}
