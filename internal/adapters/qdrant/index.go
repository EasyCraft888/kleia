// Package qdrant implements ports.KnowledgeIndex on a Qdrant server the
// user hosts or rents (ADR 0058), over Qdrant's REST API with a client of
// its own. It behaves as the SQLite index: the same contract
// (features/knowledge/index.feature, filtered-index.feature) runs against
// both.
//
// The index is one collection, "kleia" by default, holding three kinds of
// points, told apart by their payload's type:
//
//   - one meta point, the model of the vectors (model, dimensions);
//   - one source point per source (kind, ref, fingerprint, indexed_at,
//     chunks), with no vector;
//   - one chunk point per chunk (kind, ref, ord, text, and the metadata its
//     source knows: account, folder — an array of the folders, a string
//     on a point written before ADR 0068 —, sender, sender_domain,
//     date, page, chapter, project), with a dense vector
//     "dense" (cosine, at the model's size) and a sparse vector "bm25"
//     (client-side term counts, weighted by the server's idf modifier).
//
// A search is one Query API call fusing a dense and a sparse prefetch by
// Reciprocal Rank Fusion, the search's filter set on each prefetch
// (ADR 0064). Every failure is a code; nothing is written on
// the user's machine.
package qdrant

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultCollection is the collection of the index when Options names none.
const DefaultCollection = "kleia"

// Names of the collection's vectors.
const (
	denseVector  = "dense"
	sparseName   = "bm25"
	pointsBatch  = 64  // points per upsert request
	scrollPage   = 256 // points per scroll page
	minCandidate = 20  // candidates per list of a hybrid search, at least
)

// Types of points (payload "type").
const (
	typeMeta   = "meta"
	typeSource = "source"
	typeChunk  = "chunk"
)

// Options configure the index.
type Options struct {
	// URL is the server's address, e.g. http://127.0.0.1:6333.
	URL string
	// APIKey is the keychain reference of the server's key; empty for a
	// server without a key. The key is read from Secrets at each request.
	APIKey  ports.SecretRef
	Secrets ports.Secrets
	// Collection is the collection's name; empty is DefaultCollection.
	Collection string
	// HTTP is the client of the requests; nil is a client with a timeout.
	// The index uses a copy of it that follows no redirect.
	HTTP *http.Client
	// Now is the clock of IndexedAt; nil is time.Now.
	Now func() time.Time
}

// Index is the knowledge index on a Qdrant collection.
type Index struct {
	server     string // the server's URL, without a trailing slash
	collection string
	base       string // the collection's URL
	apiKey     ports.SecretRef
	secrets    ports.Secrets
	http       *http.Client
	now        func() time.Time

	mu      sync.Mutex
	model   *ports.EmbeddingModel // the model last read or set; nil: not read yet
	checked bool                  // the server's version was checked
}

var _ ports.KnowledgeIndex = (*Index)(nil)

// defaultTimeout bounds a request when Options gives no client.
const defaultTimeout = 30 * time.Second

// New checks the options and returns the index. It sends no request.
func New(o Options) (*Index, error) {
	u, err := url.Parse(strings.TrimRight(o.URL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("qdrant: server address: %w", errcode.New(errcode.SettingsInvalidURL))
	}
	if o.APIKey != "" && (!o.APIKey.Valid() || o.Secrets == nil) {
		return nil, fmt.Errorf("qdrant: the key reference %q needs a keychain: %w", o.APIKey, errcode.New(errcode.SettingsInvalid))
	}
	collection := o.Collection
	if collection == "" {
		collection = DefaultCollection
	}
	client := o.HTTP
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Index{
		server: u.String(), collection: collection, base: u.String() + "/collections/" + url.PathEscape(collection),
		apiKey: o.APIKey, secrets: o.Secrets, http: noRedirect(client), now: now,
	}, nil
}

// pointID is the id of a point: a UUID derived from what the point is, so
// that writing a source again overwrites the same points. Its first ten
// bytes hash (type, kind, ref), its last six are ord: the chunks of a
// source sort by position, so that the server ranks equal scores in the
// chunks' order, as the SQLite index's rowids do.
func pointID(typ, kind, ref string, ord int) string {
	h := sha256.New()
	for _, s := range []string{typ, kind, ref} {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(s)))
		_, _ = h.Write(n[:])
		_, _ = h.Write([]byte(s))
	}
	var b [16]byte
	copy(b[:10], h.Sum(nil))
	var o [8]byte
	binary.BigEndian.PutUint64(o[:], uint64(ord)) //nolint:gosec // ord is a chunk position, never negative
	copy(b[10:], o[2:])
	b[6] = b[6]&0x0f | 0x80 // version 8: custom (RFC 9562)
	b[8] = b[8]&0x3f | 0x80 // variant RFC 9562
	s := hex.EncodeToString(b[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}

var metaID = pointID(typeMeta, "", "", 0)

// point is a point of an upsert.
type point struct {
	ID      string         `json:"id"`
	Vector  map[string]any `json:"vector"`
	Payload map[string]any `json:"payload"`
}

type match struct {
	Key   string `json:"key"`
	Match struct {
		Value any `json:"value"`
	} `json:"match"`
}

func is(key string, value any) match {
	m := match{Key: key}
	m.Match.Value = value
	return m
}

type filter struct {
	Must []match `json:"must"`
}

func (x *Index) cachedModel() (ports.EmbeddingModel, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.model == nil {
		return ports.EmbeddingModel{}, false
	}
	return *x.model, true
}

func (x *Index) remember(m ports.EmbeddingModel) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.model = &m
}

// Model reads the model of the meta point, zero when there is none.
func (x *Index) Model(ctx context.Context) (ports.EmbeddingModel, error) {
	var p struct {
		Payload struct {
			Model      string `json:"model"`
			Dimensions int    `json:"dimensions"`
		} `json:"payload"`
	}
	err := x.call(ctx, "points.get", http.MethodGet, "/points/"+metaID, nil, &p)
	if errors.Is(err, errNotFound) {
		x.remember(ports.EmbeddingModel{})
		return ports.EmbeddingModel{}, nil
	}
	if err != nil {
		return ports.EmbeddingModel{}, err
	}
	m := ports.EmbeddingModel{ID: p.Payload.Model, Dimensions: p.Payload.Dimensions}
	x.remember(m)
	return m, nil
}

// SetModel keeps the collection for the same model; for another, it
// recreates the collection at the model's size and records the model.
func (x *Index) SetModel(ctx context.Context, m ports.EmbeddingModel) (bool, error) {
	if m.ID == "" || m.Dimensions <= 0 {
		return false, fmt.Errorf("qdrant: knowledge model %+v: %w", m, ports.ErrKnowledgeModelMismatch)
	}
	if err := x.checkVersion(ctx); err != nil {
		return false, err
	}
	current, err := x.Model(ctx)
	if err != nil {
		return false, err
	}
	if current == m {
		return false, nil
	}
	if current == (ports.EmbeddingModel{}) {
		// No model recorded: the collection, if any, may not be Kleia's.
		if err := x.checkOwned(ctx); err != nil {
			return false, err
		}
	}
	if err := x.call(ctx, "collections.delete", http.MethodDelete, "", nil, nil); err != nil && !errors.Is(err, errNotFound) {
		return false, err
	}
	x.remember(ports.EmbeddingModel{})
	create := map[string]any{
		"vectors":        map[string]any{denseVector: map[string]any{"size": m.Dimensions, "distance": "Cosine"}},
		"sparse_vectors": map[string]any{sparseName: map[string]any{"modifier": "idf"}},
	}
	if err := found(x.call(ctx, "collections.create", http.MethodPut, "", create, nil)); err != nil {
		return false, err
	}
	for _, field := range payloadIndexes {
		in := map[string]any{"field_name": field[0], "field_schema": field[1]}
		if err := found(x.call(ctx, "collections.index", http.MethodPut, "/index?wait=true", in, nil)); err != nil {
			return false, err
		}
	}
	meta := point{ID: metaID, Vector: map[string]any{}, Payload: map[string]any{"type": typeMeta, "model": m.ID, "dimensions": m.Dimensions}}
	if err := x.upsert(ctx, []point{meta}); err != nil {
		return false, err
	}
	x.remember(m)
	return true, nil
}

// payloadIndexes are the payload fields a filter reads and their schema:
// the type of point, the source, and the chunk's metadata (ADR 0064). A
// collection created before the metadata has no index on them: Qdrant then
// filters without one.
var payloadIndexes = [][2]string{
	{"type", "keyword"}, {"kind", "keyword"}, {"ref", "keyword"},
	{"account", "keyword"}, {"folder", "keyword"}, {"sender", "keyword"}, {"sender_domain", "keyword"}, {"date", "integer"},
	{"project", "keyword"},
}

// minVersion is the oldest Qdrant the index works with: the Query API, its
// RRF fusion and the idf modifier of sparse vectors come with 1.10.
var minVersion = [2]int{1, 10}

// checkVersion reads the server's version once (GET /); an older server,
// or one that tells no version, is refused.
func (x *Index) checkVersion(ctx context.Context) error {
	x.mu.Lock()
	checked := x.checked
	x.mu.Unlock()
	if checked {
		return nil
	}
	var root struct {
		Version string `json:"version"`
	}
	err := x.send(ctx, "server.version", http.MethodGet, x.server+"/", nil, func(body []byte) error {
		if err := json.Unmarshal(body, &root); err != nil {
			return unreachable(fmt.Errorf("qdrant: version: %w", err))
		}
		if !atLeast(root.Version, minVersion) {
			return rejected(fmt.Errorf("qdrant: version %q, want %d.%d or later", root.Version, minVersion[0], minVersion[1]))
		}
		return nil
	})
	if errors.Is(err, errNotFound) {
		err = rejected(errors.New("qdrant: the server tells no version"))
	}
	if err != nil {
		return err
	}
	x.mu.Lock()
	x.checked = true
	x.mu.Unlock()
	return nil
}

// atLeast tells whether version ("1.12.4", "v1.10.0-dev") is minimum or
// later.
func atLeast(version string, minimum [2]int) bool {
	parts := strings.SplitN(strings.TrimPrefix(version, "v"), ".", 3)
	if len(parts) < 2 {
		return false
	}
	minor := parts[1]
	if i := strings.IndexFunc(minor, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		minor = minor[:i]
	}
	ma, err1 := strconv.Atoi(parts[0])
	mi, err2 := strconv.Atoi(minor)
	if err1 != nil || err2 != nil {
		return false
	}
	return ma > minimum[0] || (ma == minimum[0] && mi >= minimum[1])
}

// Check tests the server for the connection test of the settings (E38-12),
// reading only: its version, the key, and that the collection, if it
// exists, is Kleia's. It never creates nor deletes anything. Absent or of
// Kleia's shape is nil; a collection of another tool is
// knowledge.store_foreign_collection, a refused key store_unauthorized, an
// older server store_rejected, a server down store_unreachable. A failure
// writes one warning to the log, its code only.
func (x *Index) Check(ctx context.Context) error {
	ctx = context.WithValue(ctx, quiet{}, true)
	x.mu.Lock()
	x.checked = false // the server may have changed since the last read
	x.mu.Unlock()
	err := x.checkVersion(ctx)
	if err == nil {
		err = x.checkOwned(ctx)
	}
	if err != nil && ctx.Err() == nil {
		slog.Warn("qdrant: connection test failed", "kind", providerID, "code", codeOf(err))
	}
	return err
}

// checkOwned fails unless the collection is absent, empty or of Kleia's
// shape (the dense vector "dense" and the sparse vector "bm25" only): a
// collection of the user's is never deleted.
func (x *Index) checkOwned(ctx context.Context) error {
	var info struct {
		PointsCount *int `json:"points_count"`
		Config      struct {
			Params struct {
				Vectors       map[string]json.RawMessage `json:"vectors"`
				SparseVectors map[string]json.RawMessage `json:"sparse_vectors"`
			} `json:"params"`
		} `json:"config"`
	}
	err := x.call(ctx, "collections.get", http.MethodGet, "", nil, &info)
	switch {
	case errors.Is(err, errNotFound):
		return nil
	case err != nil:
		return err
	case info.PointsCount != nil && *info.PointsCount == 0:
		return nil
	}
	p := info.Config.Params
	_, dense := p.Vectors[denseVector]
	_, sparse := p.SparseVectors[sparseName]
	if len(p.Vectors) == 1 && dense && len(p.SparseVectors) == 1 && sparse {
		return nil
	}
	return fmt.Errorf("qdrant: the collection is not Kleia's: %w",
		errcode.New(errcode.KnowledgeStoreForeignCollection, "collection", x.collection))
}

func (x *Index) currentModel(ctx context.Context) (ports.EmbeddingModel, error) {
	if m, ok := x.cachedModel(); ok {
		return m, nil
	}
	return x.Model(ctx)
}

// upsert writes points. A collection gone since the model was read has no
// model any more: the vectors are refused, as before any SetModel.
func (x *Index) upsert(ctx context.Context, points []point) error {
	err := x.call(ctx, "points.upsert", http.MethodPut, "/points?wait=true", map[string]any{"points": points}, nil)
	if errors.Is(err, errNotFound) {
		x.remember(ports.EmbeddingModel{})
		return fmt.Errorf("qdrant: the collection is gone: %w", ports.ErrKnowledgeModelMismatch)
	}
	return x.heal(err)
}

// Upsert replaces the points of a source: its chunks first, then its source
// point, whose fingerprint thus says the chunks are all written.
func (x *Index) Upsert(ctx context.Context, src ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	if !ports.KnownKnowledgeKind(src.Kind) {
		return fmt.Errorf("qdrant: knowledge source of kind %q: %w", src.Kind, ports.ErrKnowledgeUnknownKind)
	}
	m, err := x.currentModel(ctx)
	if err != nil {
		return err
	}
	if m.Dimensions == 0 {
		return fmt.Errorf("qdrant: no model set: %w", ports.ErrKnowledgeModelMismatch)
	}
	for i, c := range chunks {
		if len(c.Vector) != m.Dimensions {
			return fmt.Errorf("qdrant: chunk %d has %d values, the model %s has %d: %w",
				i, len(c.Vector), m.ID, m.Dimensions, ports.ErrKnowledgeModelMismatch)
		}
	}
	if err := x.Forget(ctx, src.KnowledgeRef); err != nil {
		return err
	}
	points := make([]point, 0, len(chunks))
	for i, c := range chunks {
		vector := map[string]any{denseVector: c.Vector}
		if s := bm25Vector(c.Text); len(s.Indices) > 0 {
			vector[sparseName] = s
		}
		payload := map[string]any{"type": typeChunk, "kind": src.Kind, "ref": src.Ref, "ord": i, "text": c.Text}
		for field, value := range map[string]string{
			"account": c.Meta.Account, "sender": c.Meta.Sender, "sender_domain": c.Meta.SenderDomain, "project": c.Meta.Project,
		} {
			if value != "" {
				payload[field] = value
			}
		}
		if len(c.Meta.Folders) > 0 {
			payload["folder"] = c.Meta.Folders // an array: a match on it is a match on any of its values
		}
		if !c.Meta.Date.IsZero() {
			payload["date"] = c.Meta.Date.Unix()
		}
		if c.Meta.Page > 0 {
			payload["page"] = c.Meta.Page // shown with the passage, not indexed: never a filter (ADR 0066)
		}
		if c.Meta.Chapter != "" {
			payload["chapter"] = c.Meta.Chapter // shown with the passage, never a filter (ADR 0067)
		}
		points = append(points, point{ID: pointID(typeChunk, src.Kind, src.Ref, i), Vector: vector, Payload: payload})
	}
	for start := 0; start < len(points); start += pointsBatch {
		if err := x.upsert(ctx, points[start:min(start+pointsBatch, len(points))]); err != nil {
			return err
		}
	}
	source := point{ID: pointID(typeSource, src.Kind, src.Ref, 0), Vector: map[string]any{}, Payload: map[string]any{
		"type": typeSource, "kind": src.Kind, "ref": src.Ref, "fingerprint": src.Fingerprint,
		"indexed_at": x.now().UnixNano(), "chunks": len(chunks),
	}}
	return x.upsert(ctx, []point{source})
}

// Forget deletes every point of a source, its source point and its chunks.
func (x *Index) Forget(ctx context.Context, ref ports.KnowledgeRef) error {
	in := map[string]any{"filter": filter{Must: []match{is("kind", ref.Kind), is("ref", ref.Ref)}}}
	err := x.call(ctx, "points.delete", http.MethodPost, "/points/delete?wait=true", in, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return x.heal(err)
}

// Sources scrolls the source points, sorted by kind then reference.
func (x *Index) Sources(ctx context.Context) ([]ports.KnowledgeSource, error) {
	var out []ports.KnowledgeSource
	var offset any
	for {
		in := map[string]any{"filter": filter{Must: []match{is("type", typeSource)}}, "limit": scrollPage, "with_payload": true, "with_vector": false}
		if offset != nil {
			in["offset"] = offset
		}
		var page struct {
			Points []struct {
				Payload struct {
					Kind        string `json:"kind"`
					Ref         string `json:"ref"`
					Fingerprint string `json:"fingerprint"`
					IndexedAt   int64  `json:"indexed_at"`
					Chunks      int    `json:"chunks"`
				} `json:"payload"`
			} `json:"points"`
			Next any `json:"next_page_offset"`
		}
		err := x.call(ctx, "points.scroll", http.MethodPost, "/points/scroll", in, &page)
		if errors.Is(err, errNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		for _, p := range page.Points {
			out = append(out, ports.KnowledgeSource{
				KnowledgeRef: ports.KnowledgeRef{Kind: p.Payload.Kind, Ref: p.Payload.Ref},
				Fingerprint:  p.Payload.Fingerprint, Chunks: p.Payload.Chunks,
				IndexedAt: time.Unix(0, p.Payload.IndexedAt).UTC(),
			})
		}
		if page.Next == nil || len(page.Points) == 0 {
			break
		}
		offset = page.Next
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Ref < out[j].Ref
	})
	return out, nil
}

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

// searchQuery is the body of the search's one Query API request: the
// vector and the words prefetched and fused by RRF, or the one of them the
// query has. nil when the query has neither.
func searchQuery(q ports.KnowledgeQuery, limit, candidates int) map[string]any {
	var prefetch []map[string]any
	if len(q.Vector) > 0 {
		prefetch = append(prefetch, map[string]any{"query": q.Vector, "using": denseVector, "limit": candidates})
	}
	if s := bm25Vector(q.Text); len(s.Indices) > 0 {
		prefetch = append(prefetch, map[string]any{"query": s, "using": sparseName, "limit": candidates})
	}
	if q.Filter != nil {
		// On each prefetch: the candidates of both lists are inside the
		// filter before they are fused.
		f := searchFilter(*q.Filter)
		for _, p := range prefetch {
			p["filter"] = f
		}
	}
	var body map[string]any
	switch len(prefetch) {
	case 0:
		return nil
	case 1:
		body = prefetch[0]
	default:
		body = map[string]any{"prefetch": prefetch, "query": map[string]any{"fusion": "rrf"}}
	}
	body["limit"] = limit
	body["with_payload"] = []string{"kind", "ref", "ord", "text", "account", "folder", "sender", "sender_domain", "date", "page", "chapter", "project"}
	return body
}

// searchFilter is a filter as Qdrant reads it: chunk points, matching one
// of the clauses (should), in the date range. A filter with no clause
// matches nothing: a should of none would match everything, so it becomes
// a condition no point meets.
func searchFilter(f ports.KnowledgeFilter) map[string]any {
	clauses := make([]any, 0, len(f.Clauses))
	for _, c := range f.Clauses {
		must := []any{is("kind", c.Kind)}
		if len(c.Refs) > 0 {
			must = append(must, isAny("ref", c.Refs))
		}
		var mustNot []any
		if len(c.ExceptRefs) > 0 {
			mustNot = append(mustNot, isAny("ref", c.ExceptRefs))
		}
		for _, m := range c.Meta {
			switch {
			case !metaFields[m.Field]:
				must = append(must, map[string]any{"has_id": []any{}}) // an unknown field is never met
			case m.Not:
				mustNot = append(mustNot, isAny(m.Field, m.Values))
			default:
				must = append(must, isAny(m.Field, m.Values))
			}
		}
		if !c.Since.IsZero() {
			must = append(must, map[string]any{"key": "date", "range": map[string]any{"gte": ceilUnix(c.Since)}})
		}
		clause := map[string]any{"must": must}
		if len(mustNot) > 0 {
			clause["must_not"] = mustNot
		}
		clauses = append(clauses, clause)
	}
	must := []any{is("type", typeChunk)}
	if len(clauses) == 0 {
		must = append(must, map[string]any{"has_id": []any{}})
	} else {
		must = append(must, map[string]any{"should": clauses})
	}
	if !f.From.IsZero() || !f.To.IsZero() {
		bounds := map[string]any{}
		if !f.From.IsZero() {
			bounds["gte"] = ceilUnix(f.From)
		}
		if !f.To.IsZero() {
			bounds["lte"] = f.To.Unix()
		}
		must = append(must, map[string]any{"key": "date", "range": bounds})
	}
	return map[string]any{"must": must}
}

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
func isAny(key string, values []string) map[string]any {
	if values == nil {
		values = []string{}
	}
	return map[string]any{"key": key, "match": map[string]any{"any": values}}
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
	body := searchQuery(q, limit, candidates)
	if body == nil {
		return nil, nil
	}
	var res struct {
		Points []struct {
			Score   float64 `json:"score"`
			Payload struct {
				Kind         string  `json:"kind"`
				Ref          string  `json:"ref"`
				Ord          int     `json:"ord"`
				Text         string  `json:"text"`
				Account      string  `json:"account"`
				Folder       folders `json:"folder"`
				Sender       string  `json:"sender"`
				SenderDomain string  `json:"sender_domain"`
				Date         *int64  `json:"date"`
				Page         int     `json:"page"`
				Chapter      string  `json:"chapter"`
				Project      string  `json:"project"`
			} `json:"payload"`
		} `json:"points"`
	}
	err := x.call(ctx, "points.query", http.MethodPost, "/points/query", body, &res)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, x.heal(err)
	}
	hits := make([]ports.KnowledgeHit, 0, len(res.Points))
	for _, p := range res.Points {
		h := ports.KnowledgeHit{
			KnowledgeRef: ports.KnowledgeRef{Kind: p.Payload.Kind, Ref: p.Payload.Ref},
			Chunk:        p.Payload.Ord, Text: p.Payload.Text, Score: p.Score,
			Meta: ports.KnowledgeMeta{
				Account: p.Payload.Account, Folders: p.Payload.Folder, Sender: p.Payload.Sender, SenderDomain: p.Payload.SenderDomain,
				Page: p.Payload.Page, Chapter: p.Payload.Chapter, Project: p.Payload.Project,
			},
		}
		if p.Payload.Date != nil {
			h.Meta.Date = time.Unix(*p.Payload.Date, 0).UTC()
		}
		hits = append(hits, h)
	}
	return hits, nil
}

// folders reads the folder payload of a chunk: an array, or the one string
// of a point written before folders were multi-valued (ADR 0068).
type folders []string

func (f *folders) UnmarshalJSON(raw []byte) error {
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		if one != "" {
			*f = folders{one}
		}
		return nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return fmt.Errorf("qdrant: folder payload: %w", err)
	}
	*f = many
	return nil
}
