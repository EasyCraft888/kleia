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
func TimeToProto(instant time.Time) *timestamppb.Timestamp {
	if instant.IsZero() {
		return nil
	}
	return timestamppb.New(instant)
}

// TimeFromProto converts a time, in UTC; nil is zero.
func TimeFromProto(timestamp *timestamppb.Timestamp) time.Time {
	if timestamp == nil {
		return time.Time{}
	}
	return timestamp.AsTime().UTC()
}

// ModelToProto converts an embedding model.
func ModelToProto(model ports.EmbeddingModel) *toolkitpb.EmbeddingModel {
	return &toolkitpb.EmbeddingModel{Id: model.ID, Dimensions: int32(model.Dimensions)} //nolint:gosec // a model's size fits
}

// ModelFromProto converts an embedding model; nil is the zero model.
func ModelFromProto(message *toolkitpb.EmbeddingModel) ports.EmbeddingModel {
	return ports.EmbeddingModel{ID: message.GetId(), Dimensions: int(message.GetDimensions())}
}

// RefToProto converts a source's reference.
func RefToProto(reference ports.KnowledgeRef) *toolkitpb.KnowledgeRef {
	return &toolkitpb.KnowledgeRef{Kind: reference.Kind, Ref: reference.Ref}
}

// RefFromProto converts a source's reference.
func RefFromProto(message *toolkitpb.KnowledgeRef) ports.KnowledgeRef {
	return ports.KnowledgeRef{Kind: message.GetKind(), Ref: message.GetRef()}
}

// UpsertSourceToProto converts the source an Upsert writes: its reference
// and fingerprint, the server sets the rest.
func UpsertSourceToProto(source ports.KnowledgeSource) *toolkitpb.UpsertSource {
	return &toolkitpb.UpsertSource{Ref: RefToProto(source.KnowledgeRef), Fingerprint: source.Fingerprint}
}

// UpsertSourceFromProto converts the source an Upsert writes.
func UpsertSourceFromProto(message *toolkitpb.UpsertSource) ports.KnowledgeSource {
	return ports.KnowledgeSource{KnowledgeRef: RefFromProto(message.GetRef()), Fingerprint: message.GetFingerprint()}
}

// SourcesToProto converts the listed sources.
func SourcesToProto(sources []ports.KnowledgeSource) []*toolkitpb.KnowledgeSource {
	out := make([]*toolkitpb.KnowledgeSource, len(sources))
	for i, source := range sources {
		out[i] = &toolkitpb.KnowledgeSource{
			Ref: RefToProto(source.KnowledgeRef), Fingerprint: source.Fingerprint,
			Chunks: int32(source.Chunks), IndexedAt: TimeToProto(source.IndexedAt), //nolint:gosec // a chunk count fits
		}
	}
	return out
}

// SourcesFromProto converts the listed sources.
func SourcesFromProto(messages []*toolkitpb.KnowledgeSource) []ports.KnowledgeSource {
	out := make([]ports.KnowledgeSource, len(messages))
	for i, source := range messages {
		out[i] = ports.KnowledgeSource{
			KnowledgeRef: RefFromProto(source.GetRef()), Fingerprint: source.GetFingerprint(),
			Chunks: int(source.GetChunks()), IndexedAt: TimeFromProto(source.GetIndexedAt()),
		}
	}
	return out
}

// MetaToProto converts a chunk's metadata.
func MetaToProto(metadata ports.KnowledgeMeta) *toolkitpb.KnowledgeMeta {
	return &toolkitpb.KnowledgeMeta{
		Account: metadata.Account, Folders: metadata.Folders, Sender: metadata.Sender, SenderDomain: metadata.SenderDomain,
		Date: TimeToProto(metadata.Date), Page: int32(metadata.Page), Chapter: metadata.Chapter, Project: metadata.Project, //nolint:gosec // a page number fits
	}
}

// MetaFromProto converts a chunk's metadata.
func MetaFromProto(message *toolkitpb.KnowledgeMeta) ports.KnowledgeMeta {
	return ports.KnowledgeMeta{
		Account: message.GetAccount(), Folders: message.GetFolders(), Sender: message.GetSender(), SenderDomain: message.GetSenderDomain(),
		Date: TimeFromProto(message.GetDate()), Page: int(message.GetPage()), Chapter: message.GetChapter(), Project: message.GetProject(),
	}
}

// ChunkToProto converts a chunk.
func ChunkToProto(chunk ports.KnowledgeChunk) *toolkitpb.KnowledgeChunk {
	return &toolkitpb.KnowledgeChunk{Text: chunk.Text, Vector: chunk.Vector, Meta: MetaToProto(chunk.Meta)}
}

// ChunksFromProto converts chunks.
func ChunksFromProto(messages []*toolkitpb.KnowledgeChunk) []ports.KnowledgeChunk {
	out := make([]ports.KnowledgeChunk, len(messages))
	for i, chunk := range messages {
		out[i] = ports.KnowledgeChunk{Text: chunk.GetText(), Vector: chunk.GetVector(), Meta: MetaFromProto(chunk.GetMeta())}
	}
	return out
}

// QueryToProto converts a search.
func QueryToProto(query ports.KnowledgeQuery) *toolkitpb.KnowledgeQuery {
	out := &toolkitpb.KnowledgeQuery{Text: query.Text, Vector: query.Vector, Limit: int32(query.Limit)} //nolint:gosec // a limit fits
	if filter := query.Filter; filter != nil {
		out.Filter = &toolkitpb.KnowledgeFilter{From: TimeToProto(filter.From), To: TimeToProto(filter.To)}
		for _, clause := range filter.Clauses {
			wireClause := &toolkitpb.KnowledgeClause{Kind: clause.Kind, Refs: clause.Refs, ExceptRefs: clause.ExceptRefs, Since: TimeToProto(clause.Since)}
			for _, match := range clause.Meta {
				wireClause.Meta = append(wireClause.Meta, &toolkitpb.KnowledgeMatch{Field: match.Field, Values: match.Values, Not: match.Not})
			}
			out.Filter.Clauses = append(out.Filter.Clauses, wireClause)
		}
	}
	return out
}

// QueryFromProto converts a search.
func QueryFromProto(message *toolkitpb.KnowledgeQuery) ports.KnowledgeQuery {
	out := ports.KnowledgeQuery{Text: message.GetText(), Vector: message.GetVector(), Limit: int(message.GetLimit())}
	if filter := message.GetFilter(); filter != nil {
		out.Filter = &ports.KnowledgeFilter{From: TimeFromProto(filter.GetFrom()), To: TimeFromProto(filter.GetTo())}
		for _, wireClause := range filter.GetClauses() {
			clause := ports.KnowledgeClause{
				Kind: wireClause.GetKind(), Refs: wireClause.GetRefs(), ExceptRefs: wireClause.GetExceptRefs(), Since: TimeFromProto(wireClause.GetSince()),
			}
			for _, match := range wireClause.GetMeta() {
				clause.Meta = append(clause.Meta, ports.KnowledgeMatch{Field: match.GetField(), Values: match.GetValues(), Not: match.GetNot()})
			}
			out.Filter.Clauses = append(out.Filter.Clauses, clause)
		}
	}
	return out
}

// HitsToProto converts search results.
func HitsToProto(hits []ports.KnowledgeHit) []*toolkitpb.KnowledgeHit {
	out := make([]*toolkitpb.KnowledgeHit, len(hits))
	for i, hit := range hits {
		out[i] = &toolkitpb.KnowledgeHit{
			Ref: RefToProto(hit.KnowledgeRef), Chunk: int32(hit.Chunk), Text: hit.Text, //nolint:gosec // a chunk position fits
			Meta: MetaToProto(hit.Meta), Score: hit.Score,
		}
	}
	return out
}

// HitsFromProto converts search results.
func HitsFromProto(messages []*toolkitpb.KnowledgeHit) []ports.KnowledgeHit {
	out := make([]ports.KnowledgeHit, len(messages))
	for i, hit := range messages {
		out[i] = ports.KnowledgeHit{
			KnowledgeRef: RefFromProto(hit.GetRef()), Chunk: int(hit.GetChunk()), Text: hit.GetText(),
			Meta: MetaFromProto(hit.GetMeta()), Score: hit.GetScore(),
		}
	}
	return out
}
