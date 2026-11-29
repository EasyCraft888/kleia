package wire

import (
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// The semantic index's conversions (index.proto, ADR 0084 § Index). A zero
// time is an unset Timestamp; times come back in UTC. A filter's presence
// is kept: nil searches everything, a filter with no clause matches
// nothing (ADR 0064).

// TimeToProto converts a time; zero is nil.
func TimeToProto(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// TimeFromProto converts a time, in UTC; nil is zero.
func TimeFromProto(t *timestamppb.Timestamp) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.AsTime().UTC()
}

// ModelToProto converts an embedding model.
func ModelToProto(m ports.EmbeddingModel) *toolkitpb.EmbeddingModel {
	return &toolkitpb.EmbeddingModel{Id: m.ID, Dimensions: int32(m.Dimensions)} //nolint:gosec // a model's size fits
}

// ModelFromProto converts an embedding model; nil is the zero model.
func ModelFromProto(m *toolkitpb.EmbeddingModel) ports.EmbeddingModel {
	return ports.EmbeddingModel{ID: m.GetId(), Dimensions: int(m.GetDimensions())}
}

// RefToProto converts a source's reference.
func RefToProto(r ports.KnowledgeRef) *toolkitpb.KnowledgeRef {
	return &toolkitpb.KnowledgeRef{Kind: r.Kind, Ref: r.Ref}
}

// RefFromProto converts a source's reference.
func RefFromProto(r *toolkitpb.KnowledgeRef) ports.KnowledgeRef {
	return ports.KnowledgeRef{Kind: r.GetKind(), Ref: r.GetRef()}
}

// UpsertSourceToProto converts the source an Upsert writes: its reference
// and fingerprint, the server sets the rest.
func UpsertSourceToProto(s ports.KnowledgeSource) *toolkitpb.UpsertSource {
	return &toolkitpb.UpsertSource{Ref: RefToProto(s.KnowledgeRef), Fingerprint: s.Fingerprint}
}

// UpsertSourceFromProto converts the source an Upsert writes.
func UpsertSourceFromProto(s *toolkitpb.UpsertSource) ports.KnowledgeSource {
	return ports.KnowledgeSource{KnowledgeRef: RefFromProto(s.GetRef()), Fingerprint: s.GetFingerprint()}
}

// SourcesToProto converts the listed sources.
func SourcesToProto(ss []ports.KnowledgeSource) []*toolkitpb.KnowledgeSource {
	out := make([]*toolkitpb.KnowledgeSource, len(ss))
	for i, s := range ss {
		out[i] = &toolkitpb.KnowledgeSource{
			Ref: RefToProto(s.KnowledgeRef), Fingerprint: s.Fingerprint,
			Chunks: int32(s.Chunks), IndexedAt: TimeToProto(s.IndexedAt), //nolint:gosec // a chunk count fits
		}
	}
	return out
}

// SourcesFromProto converts the listed sources.
func SourcesFromProto(ss []*toolkitpb.KnowledgeSource) []ports.KnowledgeSource {
	out := make([]ports.KnowledgeSource, len(ss))
	for i, s := range ss {
		out[i] = ports.KnowledgeSource{
			KnowledgeRef: RefFromProto(s.GetRef()), Fingerprint: s.GetFingerprint(),
			Chunks: int(s.GetChunks()), IndexedAt: TimeFromProto(s.GetIndexedAt()),
		}
	}
	return out
}

// MetaToProto converts a chunk's metadata.
func MetaToProto(m ports.KnowledgeMeta) *toolkitpb.KnowledgeMeta {
	return &toolkitpb.KnowledgeMeta{
		Account: m.Account, Folders: m.Folders, Sender: m.Sender, SenderDomain: m.SenderDomain,
		Date: TimeToProto(m.Date), Page: int32(m.Page), Chapter: m.Chapter, Project: m.Project, //nolint:gosec // a page number fits
	}
}

// MetaFromProto converts a chunk's metadata.
func MetaFromProto(m *toolkitpb.KnowledgeMeta) ports.KnowledgeMeta {
	return ports.KnowledgeMeta{
		Account: m.GetAccount(), Folders: m.GetFolders(), Sender: m.GetSender(), SenderDomain: m.GetSenderDomain(),
		Date: TimeFromProto(m.GetDate()), Page: int(m.GetPage()), Chapter: m.GetChapter(), Project: m.GetProject(),
	}
}

// ChunkToProto converts a chunk.
func ChunkToProto(c ports.KnowledgeChunk) *toolkitpb.KnowledgeChunk {
	return &toolkitpb.KnowledgeChunk{Text: c.Text, Vector: c.Vector, Meta: MetaToProto(c.Meta)}
}

// ChunksFromProto converts chunks.
func ChunksFromProto(cs []*toolkitpb.KnowledgeChunk) []ports.KnowledgeChunk {
	out := make([]ports.KnowledgeChunk, len(cs))
	for i, c := range cs {
		out[i] = ports.KnowledgeChunk{Text: c.GetText(), Vector: c.GetVector(), Meta: MetaFromProto(c.GetMeta())}
	}
	return out
}

// QueryToProto converts a search.
func QueryToProto(q ports.KnowledgeQuery) *toolkitpb.KnowledgeQuery {
	out := &toolkitpb.KnowledgeQuery{Text: q.Text, Vector: q.Vector, Limit: int32(q.Limit)} //nolint:gosec // a limit fits
	if f := q.Filter; f != nil {
		out.Filter = &toolkitpb.KnowledgeFilter{From: TimeToProto(f.From), To: TimeToProto(f.To)}
		for _, c := range f.Clauses {
			pc := &toolkitpb.KnowledgeClause{Kind: c.Kind, Refs: c.Refs, ExceptRefs: c.ExceptRefs, Since: TimeToProto(c.Since)}
			for _, m := range c.Meta {
				pc.Meta = append(pc.Meta, &toolkitpb.KnowledgeMatch{Field: m.Field, Values: m.Values, Not: m.Not})
			}
			out.Filter.Clauses = append(out.Filter.Clauses, pc)
		}
	}
	return out
}

// QueryFromProto converts a search.
func QueryFromProto(q *toolkitpb.KnowledgeQuery) ports.KnowledgeQuery {
	out := ports.KnowledgeQuery{Text: q.GetText(), Vector: q.GetVector(), Limit: int(q.GetLimit())}
	if f := q.GetFilter(); f != nil {
		out.Filter = &ports.KnowledgeFilter{From: TimeFromProto(f.GetFrom()), To: TimeFromProto(f.GetTo())}
		for _, c := range f.GetClauses() {
			clause := ports.KnowledgeClause{
				Kind: c.GetKind(), Refs: c.GetRefs(), ExceptRefs: c.GetExceptRefs(), Since: TimeFromProto(c.GetSince()),
			}
			for _, m := range c.GetMeta() {
				clause.Meta = append(clause.Meta, ports.KnowledgeMatch{Field: m.GetField(), Values: m.GetValues(), Not: m.GetNot()})
			}
			out.Filter.Clauses = append(out.Filter.Clauses, clause)
		}
	}
	return out
}

// HitsToProto converts search results.
func HitsToProto(hs []ports.KnowledgeHit) []*toolkitpb.KnowledgeHit {
	out := make([]*toolkitpb.KnowledgeHit, len(hs))
	for i, h := range hs {
		out[i] = &toolkitpb.KnowledgeHit{
			Ref: RefToProto(h.KnowledgeRef), Chunk: int32(h.Chunk), Text: h.Text, //nolint:gosec // a chunk position fits
			Meta: MetaToProto(h.Meta), Score: h.Score,
		}
	}
	return out
}

// HitsFromProto converts search results.
func HitsFromProto(hs []*toolkitpb.KnowledgeHit) []ports.KnowledgeHit {
	out := make([]ports.KnowledgeHit, len(hs))
	for i, h := range hs {
		out[i] = ports.KnowledgeHit{
			KnowledgeRef: RefFromProto(h.GetRef()), Chunk: int(h.GetChunk()), Text: h.GetText(),
			Meta: MetaFromProto(h.GetMeta()), Score: h.GetScore(),
		}
	}
	return out
}
