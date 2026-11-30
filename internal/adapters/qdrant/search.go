package qdrant

import (
	"context"
	"errors"
	"fmt"
	"time"

	pb "github.com/qdrant/go-client/qdrant"

	"github.com/easycraft/kleia/internal/ports"
)

// searchLimits are the number of results and of candidates per list of a
// search, as the SQLite index takes them.
func searchLimits(asked int) (limit, candidates int) {
	limit = asked
	if limit <= 0 {
		limit = ports.KnowledgeDefaultResults
	}
	limit = min(limit, ports.KnowledgeMaxResults)
	return limit, max(4*limit, minCandidate)
}

// hitFields are the payload fields a search reads.
var hitFields = []string{"kind", "ref", "ord", "text", "account", "folder", "sender", "sender_domain", "date", "page", "chapter", "project"}

// searchQuery is the search's one Query request: the vector and the words
// prefetched and fused by RRF, or the one of them the query has. nil when
// the query has neither.
func searchQuery(collection string, query ports.KnowledgeQuery, limit, candidates int) *pb.QueryPoints {
	prefetchLimit := uint64(candidates) //nolint:gosec // candidates is at least minCandidate
	var prefetch []*pb.PrefetchQuery
	if len(query.Vector) > 0 {
		prefetch = append(prefetch, &pb.PrefetchQuery{Query: pb.NewQueryDense(query.Vector), Using: pointerTo(denseVector), Limit: &prefetchLimit})
	}
	if sparse := bm25Vector(query.Text); len(sparse.Indices) > 0 {
		prefetch = append(prefetch, &pb.PrefetchQuery{Query: pb.NewQuerySparse(sparse.Indices, sparse.Values), Using: pointerTo(sparseName), Limit: &prefetchLimit})
	}
	if query.Filter != nil {
		// On each prefetch: the candidates of both lists are inside the
		// filter before they are fused.
		filter := searchFilter(*query.Filter)
		for _, stage := range prefetch {
			stage.Filter = filter
		}
	}
	pointLimit := uint64(limit) //nolint:gosec // limit is at least one
	out := &pb.QueryPoints{CollectionName: collection, Limit: &pointLimit, WithPayload: pb.NewWithPayloadInclude(hitFields...)}
	switch len(prefetch) {
	case 0:
		return nil
	case 1:
		out.Query, out.Using, out.Filter = prefetch[0].Query, prefetch[0].Using, prefetch[0].Filter
	default:
		out.Prefetch, out.Query = prefetch, pb.NewQueryFusion(pb.Fusion_RRF)
	}
	return out
}

func pointerTo[T any](value T) *T { return &value }

// searchFilter is a filter as Qdrant reads it: chunk points, matching one
// of the clauses (should), in the date range. A filter with no clause
// matches nothing: a should of none would match everything, so it becomes
// a condition no point meets.
func searchFilter(filter ports.KnowledgeFilter) *pb.Filter {
	clauses := make([]*pb.Condition, 0, len(filter.Clauses))
	for _, clause := range filter.Clauses {
		clauses = append(clauses, pb.NewFilterAsCondition(clauseFilter(clause)))
	}
	must := []*pb.Condition{matchKeyword("type", typeChunk)}
	if len(clauses) == 0 {
		must = append(must, never())
	} else {
		must = append(must, pb.NewFilterAsCondition(&pb.Filter{Should: clauses}))
	}
	if !filter.From.IsZero() || !filter.To.IsZero() {
		bounds := &pb.Range{}
		if !filter.From.IsZero() {
			bounds.Gte = pointerTo(float64(ceilUnix(filter.From)))
		}
		if !filter.To.IsZero() {
			bounds.Lte = pointerTo(float64(filter.To.Unix()))
		}
		must = append(must, pb.NewRange("date", bounds))
	}
	return &pb.Filter{Must: must}
}

// clauseFilter is one clause of a filter: a kind, its references in or
// out, its metadata, and its own date bound.
func clauseFilter(clause ports.KnowledgeClause) *pb.Filter {
	must := []*pb.Condition{matchKeyword("kind", clause.Kind)}
	if len(clause.Refs) > 0 {
		must = append(must, isAny("ref", clause.Refs))
	}
	var mustNot []*pb.Condition
	if len(clause.ExceptRefs) > 0 {
		mustNot = append(mustNot, isAny("ref", clause.ExceptRefs))
	}
	for _, match := range clause.Meta {
		switch {
		case !metaFields[match.Field]:
			must = append(must, never()) // an unknown field is never met
		case match.Not:
			mustNot = append(mustNot, isAny(match.Field, match.Values))
		default:
			must = append(must, isAny(match.Field, match.Values))
		}
	}
	if !clause.Since.IsZero() {
		must = append(must, pb.NewRange("date", &pb.Range{Gte: pointerTo(float64(ceilUnix(clause.Since)))}))
	}
	return &pb.Filter{Must: must, MustNot: mustNot}
}

// never is a condition no point meets: an id among none.
func never() *pb.Condition { return pb.NewHasID() }

// ceilUnix is the first whole second at or after instant: the dates of the
// chunks are whole seconds.
func ceilUnix(instant time.Time) int64 {
	if instant.Nanosecond() > 0 {
		return instant.Unix() + 1
	}
	return instant.Unix()
}

// metaFields are the metadata fields a filter may read.
var metaFields = map[string]bool{
	ports.KnowledgeFieldAccount: true, ports.KnowledgeFieldFolder: true, ports.KnowledgeFieldSender: true,
	ports.KnowledgeFieldSenderDomain: true, ports.KnowledgeFieldProject: true,
}

// isAny matches a field among values. An empty set matches nothing, as
// Qdrant's match any of none does.
func isAny(key string, values []string) *pb.Condition {
	return pb.NewMatchKeywords(key, values...)
}

// Search sends one query to the server.
func (index *Index) Search(ctx context.Context, query ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	limit, candidates := searchLimits(query.Limit)
	if len(query.Vector) > 0 {
		model, err := index.currentModel(ctx)
		if err != nil {
			return nil, err
		}
		if model.Dimensions == 0 {
			return nil, nil // nothing indexed yet
		}
		if len(query.Vector) != model.Dimensions {
			return nil, fmt.Errorf("qdrant: query of %d values, the model %s has %d: %w",
				len(query.Vector), model.ID, model.Dimensions, ports.ErrKnowledgeModelMismatch)
		}
	}
	request := searchQuery(index.collection, query, limit, candidates)
	if request == nil {
		return nil, nil
	}
	response, err := invoke(ctx, index, "points.query", func(callCtx context.Context) (*pb.QueryResponse, error) {
		return index.points.Query(callCtx, request)
	})
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, index.heal(err)
	}
	hits := make([]ports.KnowledgeHit, 0, len(response.GetResult()))
	for _, point := range response.GetResult() {
		hits = append(hits, hitOf(point))
	}
	return hits, nil
}

// hitOf reads a scored chunk point.
func hitOf(point *pb.ScoredPoint) ports.KnowledgeHit {
	payload := point.GetPayload()
	hit := ports.KnowledgeHit{
		KnowledgeRef: ports.KnowledgeRef{Kind: payload["kind"].GetStringValue(), Ref: payload["ref"].GetStringValue()},
		Chunk:        int(payload["ord"].GetIntegerValue()), Text: payload["text"].GetStringValue(), Score: float64(point.GetScore()),
		Meta: ports.KnowledgeMeta{
			Account: payload["account"].GetStringValue(), Folders: folders(payload["folder"]), Sender: payload["sender"].GetStringValue(),
			SenderDomain: payload["sender_domain"].GetStringValue(), Page: int(payload["page"].GetIntegerValue()),
			Chapter: payload["chapter"].GetStringValue(), Project: payload["project"].GetStringValue(),
		},
	}
	if date, ok := payload["date"].GetKind().(*pb.Value_IntegerValue); ok {
		hit.Meta.Date = time.Unix(date.IntegerValue, 0).UTC()
	}
	return hit
}

// folders reads the folder payload of a chunk: a list, or the one string
// of a point written before folders were multi-valued (ADR 0068). Values
// that are not strings are skipped.
func folders(value *pb.Value) []string {
	if one := value.GetStringValue(); one != "" {
		return []string{one}
	}
	list := value.GetListValue().GetValues()
	if len(list) == 0 {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, folder := range list {
		if name, ok := folder.GetKind().(*pb.Value_StringValue); ok {
			out = append(out, name.StringValue)
		}
	}
	return out
}
