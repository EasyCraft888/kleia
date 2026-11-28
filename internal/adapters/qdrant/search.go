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
func searchQuery(collection string, q ports.KnowledgeQuery, limit, candidates int) *pb.QueryPoints {
	n := uint64(candidates) //nolint:gosec // candidates is at least minCandidate
	var prefetch []*pb.PrefetchQuery
	if len(q.Vector) > 0 {
		prefetch = append(prefetch, &pb.PrefetchQuery{Query: pb.NewQueryDense(q.Vector), Using: ptr(denseVector), Limit: &n})
	}
	if s := bm25Vector(q.Text); len(s.Indices) > 0 {
		prefetch = append(prefetch, &pb.PrefetchQuery{Query: pb.NewQuerySparse(s.Indices, s.Values), Using: ptr(sparseName), Limit: &n})
	}
	if q.Filter != nil {
		// On each prefetch: the candidates of both lists are inside the
		// filter before they are fused.
		f := searchFilter(*q.Filter)
		for _, p := range prefetch {
			p.Filter = f
		}
	}
	l := uint64(limit) //nolint:gosec // limit is at least one
	out := &pb.QueryPoints{CollectionName: collection, Limit: &l, WithPayload: pb.NewWithPayloadInclude(hitFields...)}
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

func ptr[T any](v T) *T { return &v }

// searchFilter is a filter as Qdrant reads it: chunk points, matching one
// of the clauses (should), in the date range. A filter with no clause
// matches nothing: a should of none would match everything, so it becomes
// a condition no point meets.
func searchFilter(f ports.KnowledgeFilter) *pb.Filter {
	clauses := make([]*pb.Condition, 0, len(f.Clauses))
	for _, c := range f.Clauses {
		clauses = append(clauses, pb.NewFilterAsCondition(clauseFilter(c)))
	}
	must := []*pb.Condition{is("type", typeChunk)}
	if len(clauses) == 0 {
		must = append(must, never())
	} else {
		must = append(must, pb.NewFilterAsCondition(&pb.Filter{Should: clauses}))
	}
	if !f.From.IsZero() || !f.To.IsZero() {
		bounds := &pb.Range{}
		if !f.From.IsZero() {
			bounds.Gte = ptr(float64(ceilUnix(f.From)))
		}
		if !f.To.IsZero() {
			bounds.Lte = ptr(float64(f.To.Unix()))
		}
		must = append(must, pb.NewRange("date", bounds))
	}
	return &pb.Filter{Must: must}
}

// clauseFilter is one clause of a filter: a kind, its references in or
// out, its metadata, and its own date bound.
func clauseFilter(c ports.KnowledgeClause) *pb.Filter {
	must := []*pb.Condition{is("kind", c.Kind)}
	if len(c.Refs) > 0 {
		must = append(must, isAny("ref", c.Refs))
	}
	var mustNot []*pb.Condition
	if len(c.ExceptRefs) > 0 {
		mustNot = append(mustNot, isAny("ref", c.ExceptRefs))
	}
	for _, m := range c.Meta {
		switch {
		case !metaFields[m.Field]:
			must = append(must, never()) // an unknown field is never met
		case m.Not:
			mustNot = append(mustNot, isAny(m.Field, m.Values))
		default:
			must = append(must, isAny(m.Field, m.Values))
		}
	}
	if !c.Since.IsZero() {
		must = append(must, pb.NewRange("date", &pb.Range{Gte: ptr(float64(ceilUnix(c.Since)))}))
	}
	return &pb.Filter{Must: must, MustNot: mustNot}
}

// never is a condition no point meets: an id among none.
func never() *pb.Condition { return pb.NewHasID() }

// ceilUnix is the first whole second at or after t: the dates of the
// chunks are whole seconds.
func ceilUnix(t time.Time) int64 {
	if t.Nanosecond() > 0 {
		return t.Unix() + 1
	}
	return t.Unix()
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
func (x *Index) Search(ctx context.Context, q ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	limit, candidates := searchLimits(q.Limit)
	if len(q.Vector) > 0 {
		m, err := x.currentModel(ctx)
		if err != nil {
			return nil, err
		}
		if m.Dimensions == 0 {
			return nil, nil // nothing indexed yet
		}
		if len(q.Vector) != m.Dimensions {
			return nil, fmt.Errorf("qdrant: query of %d values, the model %s has %d: %w",
				len(q.Vector), m.ID, m.Dimensions, ports.ErrKnowledgeModelMismatch)
		}
	}
	in := searchQuery(x.collection, q, limit, candidates)
	if in == nil {
		return nil, nil
	}
	res, err := invoke(ctx, x, "points.query", func(c context.Context) (*pb.QueryResponse, error) {
		return x.points.Query(c, in)
	})
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, x.heal(err)
	}
	hits := make([]ports.KnowledgeHit, 0, len(res.GetResult()))
	for _, p := range res.GetResult() {
		hits = append(hits, hitOf(p))
	}
	return hits, nil
}

// hitOf reads a scored chunk point.
func hitOf(p *pb.ScoredPoint) ports.KnowledgeHit {
	v := p.GetPayload()
	h := ports.KnowledgeHit{
		KnowledgeRef: ports.KnowledgeRef{Kind: v["kind"].GetStringValue(), Ref: v["ref"].GetStringValue()},
		Chunk:        int(v["ord"].GetIntegerValue()), Text: v["text"].GetStringValue(), Score: float64(p.GetScore()),
		Meta: ports.KnowledgeMeta{
			Account: v["account"].GetStringValue(), Folders: folders(v["folder"]), Sender: v["sender"].GetStringValue(),
			SenderDomain: v["sender_domain"].GetStringValue(), Page: int(v["page"].GetIntegerValue()),
			Chapter: v["chapter"].GetStringValue(), Project: v["project"].GetStringValue(),
		},
	}
	if d, ok := v["date"].GetKind().(*pb.Value_IntegerValue); ok {
		h.Meta.Date = time.Unix(d.IntegerValue, 0).UTC()
	}
	return h
}

// folders reads the folder payload of a chunk: a list, or the one string
// of a point written before folders were multi-valued (ADR 0068). Values
// that are not strings are skipped.
func folders(v *pb.Value) []string {
	if one := v.GetStringValue(); one != "" {
		return []string{one}
	}
	list := v.GetListValue().GetValues()
	if len(list) == 0 {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, f := range list {
		if s, ok := f.GetKind().(*pb.Value_StringValue); ok {
			out = append(out, s.StringValue)
		}
	}
	return out
}
