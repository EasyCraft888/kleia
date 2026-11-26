package acceptance_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// qdrantFake is a Qdrant server on loopback, for the knowledge index
// scenarios (E38-11). It answers, in memory, the subset of the REST API
// (Qdrant ≥ 1.10) a knowledge index needs, with the shapes the documented
// API uses, and refuses what it does not understand with a 400 rather than
// guessing:
//
//   - the server: GET / (its title and version, 1.12.0 unless the
//     scenario sets another, outside the result envelope as Qdrant answers
//     it);
//   - collections: GET /collections/{c} (and …/exists), PUT /collections/{c}
//     with named dense vectors (size, distance) and named sparse vectors
//     (modifier "idf" or none), DELETE /collections/{c}, PUT
//     /collections/{c}/index (payload indexes, recorded only);
//   - points: PUT …/points (upsert of "points"), POST …/points (retrieve by
//     ids), GET …/points/{id}, POST …/points/delete (by ids or by filter),
//     …/points/scroll (paged by id, 10 by default), …/points/count,
//     …/points/query (a dense or sparse nearest query, or prefetches fused by
//     RRF);
//   - filters: must / must_not / should of {key, match: {value | any}} (on
//     an array payload, any of its values),
//     {key, range: {gte, lte}},
//     has_id and nested filters;
//   - point ids: unsigned integers or UUIDs, as Qdrant requires.
//
// Scores follow Qdrant: cosine on normalised dense vectors; for a sparse
// vector, the dot product, each term weighted with the "idf" modifier by
// ln(1 + (N - n + 0.5) / (n + 0.5)) over the points holding that vector;
// RRF sums 1 / (k + rank), k = 2 unless the query sets it. A point lacking
// the vector a query uses is not a candidate. Defaults follow Qdrant too:
// with_payload is false on a query, true on a scroll and a retrieve.
//
// The server checks the api-key header against its key (401 otherwise); a
// read-only key may read but not write (403). It records every request.
// Its fidelity to a real Qdrant is what the @network contract checks.
type qdrantFake struct {
	mu  sync.Mutex
	srv *httptest.Server

	key      string // the key every request must carry; "" for none
	readOnly string // a key that may only read

	version string // the version GET / reports
	status  int    // when set, the status every request is answered with
	garbage bool   // every request is answered with something other than JSON

	collections map[string]*qdrantCollection
	requests    []qdrantRequest
	opID        int
}

// qdrantRequest is a request the fake received.
type qdrantRequest struct {
	method string
	path   string // with its query string
	apiKey string // the api-key header
	body   []byte
}

type qdrantCollection struct {
	dense   map[string]qdrantDenseParams
	sparse  map[string]string // name → modifier ("idf" or "")
	points  map[string]*qdrantPoint
	indexes []string
}

type qdrantDenseParams struct {
	Size     int    `json:"size"`
	Distance string `json:"distance"`
}

type qdrantSparse struct {
	Indices []uint32  `json:"indices"`
	Values  []float64 `json:"values"`
}

type qdrantPoint struct {
	id      string
	rawID   any
	dense   map[string][]float64
	sparse  map[string]qdrantSparse
	payload map[string]any
}

func newQdrantFake(key string) *qdrantFake {
	f := &qdrantFake{key: key, version: "1.12.0", collections: map[string]*qdrantCollection{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

func (f *qdrantFake) url() string { return f.srv.URL }

func (f *qdrantFake) close() error {
	f.srv.Close()
	return nil
}

// accept changes the key the server accepts.
func (f *qdrantFake) accept(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.key = key
}

// acceptReadOnly adds a key that may read but not write.
func (f *qdrantFake) acceptReadOnly(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readOnly = key
}

// reportVersion makes GET / report version.
func (f *qdrantFake) reportVersion(version string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version = version
}

// answer makes the server answer every request with status.
func (f *qdrantFake) answer(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

// answerGarbage makes the server answer every request with HTML.
func (f *qdrantFake) answerGarbage() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.garbage = true
}

func (f *qdrantFake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// since returns the requests received from the n-th on.
func (f *qdrantFake) since(n int) []qdrantRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests[n:])
}

// collection returns a copy of what the collection holds, nil when absent.
func (f *qdrantFake) collection(name string) *qdrantCollection {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.collections[name]
	if !ok {
		return nil
	}
	cp := &qdrantCollection{dense: c.dense, sparse: c.sparse, points: map[string]*qdrantPoint{}}
	for id, p := range c.points {
		cp.points[id] = p
	}
	return cp
}

var (
	qdrantUUID     = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)
	qdrantCollPath = regexp.MustCompile(`^/collections/([^/]+)(/.*)?$`)
)

func (f *qdrantFake) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	header := r.Header.Get("api-key")
	key := header
	if key == "" {
		key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, qdrantRequest{method: r.Method, path: r.URL.RequestURI(), apiKey: header, body: body})
	switch {
	case f.garbage:
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><body>Bad gateway</body></html>")
		return
	case f.status != 0:
		qdrantError(w, f.status, http.StatusText(f.status))
		return
	}
	read := r.Method == http.MethodGet ||
		strings.HasSuffix(r.URL.Path, "/points/scroll") || strings.HasSuffix(r.URL.Path, "/points/query") ||
		strings.HasSuffix(r.URL.Path, "/points/count") || (r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/points"))
	switch {
	case f.key == "":
	case key == f.key:
	case key != "" && key == f.readOnly:
		if !read {
			qdrantError(w, http.StatusForbidden, "Forbidden: the key is read-only")
			return
		}
	default:
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "Must provide an API key or an Authorization bearer token")
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"title": "qdrant - vector search engine", "version": f.version})
		return
	}
	m := qdrantCollPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		qdrantError(w, http.StatusNotFound, "Not found: "+r.URL.Path)
		return
	}
	name, rest := m[1], m[2]
	if rest == "" || rest == "/exists" {
		f.serveCollection(w, r.Method, name, rest, body)
		return
	}
	c, ok := f.collections[name]
	if !ok {
		qdrantError(w, http.StatusNotFound, fmt.Sprintf("Not found: Collection `%s` doesn't exist!", name))
		return
	}
	switch {
	case r.Method == http.MethodPut && rest == "/index":
		var in struct {
			FieldName string `json:"field_name"`
		}
		if json.Unmarshal(body, &in) != nil || in.FieldName == "" {
			qdrantError(w, http.StatusBadRequest, "Format error in JSON body")
			return
		}
		c.indexes = append(c.indexes, in.FieldName)
		f.operation(w)
	case r.Method == http.MethodPut && rest == "/points":
		f.upsert(w, c, body)
	case r.Method == http.MethodPost && rest == "/points":
		f.retrieve(w, c, body)
	case r.Method == http.MethodGet && strings.HasPrefix(rest, "/points/"):
		p, ok := c.points[normaliseQdrantID(strings.TrimPrefix(rest, "/points/"))]
		if !ok {
			qdrantError(w, http.StatusNotFound, "Not found: No point with id "+strings.TrimPrefix(rest, "/points/")+" found")
			return
		}
		qdrantResult(w, p.json(true))
	case r.Method == http.MethodPost && rest == "/points/delete":
		f.delete(w, c, body)
	case r.Method == http.MethodPost && rest == "/points/scroll":
		f.scroll(w, c, body)
	case r.Method == http.MethodPost && rest == "/points/count":
		var in struct {
			Filter json.RawMessage `json:"filter"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			qdrantError(w, http.StatusBadRequest, "Format error in JSON body: "+err.Error())
			return
		}
		pts, err := c.filtered(in.Filter)
		if err != nil {
			qdrantError(w, http.StatusBadRequest, err.Error())
			return
		}
		qdrantResult(w, map[string]any{"count": len(pts)})
	case r.Method == http.MethodPost && rest == "/points/query":
		f.query(w, c, body)
	default:
		qdrantError(w, http.StatusNotFound, "fake Qdrant: unsupported "+r.Method+" "+r.URL.Path)
	}
}

func (f *qdrantFake) serveCollection(w http.ResponseWriter, method, name, rest string, body []byte) {
	c, exists := f.collections[name]
	switch {
	case method == http.MethodGet && rest == "/exists":
		qdrantResult(w, map[string]any{"exists": exists})
	case method == http.MethodGet && !exists:
		qdrantError(w, http.StatusNotFound, fmt.Sprintf("Not found: Collection `%s` doesn't exist!", name))
	case method == http.MethodGet:
		sparse := map[string]any{}
		for n, mod := range c.sparse {
			if mod == "" {
				sparse[n] = map[string]any{}
			} else {
				sparse[n] = map[string]any{"modifier": mod}
			}
		}
		qdrantResult(w, map[string]any{
			"status": "green", "points_count": len(c.points),
			"config": map[string]any{"params": map[string]any{"vectors": c.dense, "sparse_vectors": sparse}},
		})
	case method == http.MethodPut && exists:
		qdrantError(w, http.StatusConflict, fmt.Sprintf("Wrong input: Collection `%s` already exists!", name))
	case method == http.MethodPut:
		var in struct {
			Vectors       map[string]qdrantDenseParams `json:"vectors"`
			SparseVectors map[string]struct {
				Modifier string `json:"modifier"`
			} `json:"sparse_vectors"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			qdrantError(w, http.StatusBadRequest, "Format error in JSON body: "+err.Error())
			return
		}
		nc := &qdrantCollection{dense: map[string]qdrantDenseParams{}, sparse: map[string]string{}, points: map[string]*qdrantPoint{}}
		for n, v := range in.Vectors {
			switch v.Distance {
			case "Cosine", "Dot", "Euclid", "Manhattan":
			default:
				qdrantError(w, http.StatusBadRequest, "Format error in JSON body: unknown distance "+v.Distance)
				return
			}
			if v.Size <= 0 {
				qdrantError(w, http.StatusBadRequest, "Validation error in JSON body: size must be positive")
				return
			}
			nc.dense[n] = v
		}
		for n, v := range in.SparseVectors {
			switch v.Modifier {
			case "", "none":
				nc.sparse[n] = ""
			case "idf":
				nc.sparse[n] = "idf"
			default:
				qdrantError(w, http.StatusBadRequest, "Format error in JSON body: unknown modifier "+v.Modifier)
				return
			}
		}
		f.collections[name] = nc
		qdrantResult(w, true)
	case method == http.MethodDelete:
		delete(f.collections, name)
		qdrantResult(w, exists)
	default:
		qdrantError(w, http.StatusMethodNotAllowed, "fake Qdrant: unsupported "+method)
	}
}

func (f *qdrantFake) upsert(w http.ResponseWriter, c *qdrantCollection, body []byte) {
	var in struct {
		Points []struct {
			ID      any                        `json:"id"`
			Vector  map[string]json.RawMessage `json:"vector"`
			Payload map[string]any             `json:"payload"`
		} `json:"points"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil || in.Points == nil {
		qdrantError(w, http.StatusBadRequest, fmt.Sprintf("Format error in JSON body: %v (fake Qdrant: only {\"points\": […]})", err))
		return
	}
	var points []*qdrantPoint
	for _, ip := range in.Points {
		id, err := qdrantID(ip.ID)
		if err != nil {
			qdrantError(w, http.StatusBadRequest, err.Error())
			return
		}
		p := &qdrantPoint{id: id, rawID: ip.ID, dense: map[string][]float64{}, sparse: map[string]qdrantSparse{}, payload: ip.Payload}
		for name, raw := range ip.Vector {
			if params, ok := c.dense[name]; ok {
				var v []float64
				if err := json.Unmarshal(raw, &v); err != nil {
					qdrantError(w, http.StatusBadRequest, "Format error in JSON body: vector "+name+": "+err.Error())
					return
				}
				if len(v) != params.Size {
					qdrantError(w, http.StatusBadRequest, fmt.Sprintf("Wrong input: Vector dimension error: expected dim: %d, got %d", params.Size, len(v)))
					return
				}
				p.dense[name] = v
				continue
			}
			if _, ok := c.sparse[name]; ok {
				var v qdrantSparse
				if err := json.Unmarshal(raw, &v); err != nil || len(v.Indices) != len(v.Values) {
					qdrantError(w, http.StatusBadRequest, "Validation error in JSON body: sparse vector "+name+" must have as many indices as values")
					return
				}
				p.sparse[name] = v
				continue
			}
			qdrantError(w, http.StatusBadRequest, "Wrong input: Not existing vector name error: "+name)
			return
		}
		points = append(points, p)
	}
	for _, p := range points {
		c.points[p.id] = p
	}
	f.operation(w)
}

func (f *qdrantFake) retrieve(w http.ResponseWriter, c *qdrantCollection, body []byte) {
	var in struct {
		IDs         []any           `json:"ids"`
		WithPayload json.RawMessage `json:"with_payload"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		qdrantError(w, http.StatusBadRequest, "Format error in JSON body: "+err.Error())
		return
	}
	out := []any{}
	for _, raw := range in.IDs {
		id, err := qdrantID(raw)
		if err != nil {
			qdrantError(w, http.StatusBadRequest, err.Error())
			return
		}
		if p, ok := c.points[id]; ok {
			out = append(out, p.json(withPayload(in.WithPayload, true)))
		}
	}
	qdrantResult(w, out)
}

func (f *qdrantFake) delete(w http.ResponseWriter, c *qdrantCollection, body []byte) {
	var in struct {
		Points []any           `json:"points"`
		Filter json.RawMessage `json:"filter"`
	}
	if err := json.Unmarshal(body, &in); err != nil || (in.Points == nil && in.Filter == nil) {
		qdrantError(w, http.StatusBadRequest, "Format error in JSON body: a points selector is required")
		return
	}
	if in.Filter != nil {
		pts, err := c.filtered(in.Filter)
		if err != nil {
			qdrantError(w, http.StatusBadRequest, err.Error())
			return
		}
		for _, p := range pts {
			delete(c.points, p.id)
		}
	}
	for _, raw := range in.Points {
		id, err := qdrantID(raw)
		if err != nil {
			qdrantError(w, http.StatusBadRequest, err.Error())
			return
		}
		delete(c.points, id)
	}
	f.operation(w)
}

func (f *qdrantFake) scroll(w http.ResponseWriter, c *qdrantCollection, body []byte) {
	var in struct {
		Filter      json.RawMessage `json:"filter"`
		Limit       *int            `json:"limit"`
		Offset      any             `json:"offset"`
		WithPayload json.RawMessage `json:"with_payload"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		qdrantError(w, http.StatusBadRequest, "Format error in JSON body: "+err.Error())
		return
	}
	limit := 10
	if in.Limit != nil {
		limit = *in.Limit
	}
	pts, err := c.filtered(in.Filter)
	if err != nil {
		qdrantError(w, http.StatusBadRequest, err.Error())
		return
	}
	slices.SortFunc(pts, func(a, b *qdrantPoint) int { return strings.Compare(a.id, b.id) })
	if in.Offset != nil {
		from, err := qdrantID(in.Offset)
		if err != nil {
			qdrantError(w, http.StatusBadRequest, err.Error())
			return
		}
		i, _ := slices.BinarySearchFunc(pts, from, func(p *qdrantPoint, id string) int { return strings.Compare(p.id, id) })
		pts = pts[i:]
	}
	var next any
	if len(pts) > limit {
		next = pts[limit].rawID
		pts = pts[:limit]
	}
	out := []any{}
	for _, p := range pts {
		out = append(out, p.json(withPayload(in.WithPayload, true)))
	}
	qdrantResult(w, map[string]any{"points": out, "next_page_offset": next})
}

// qdrantQuery is a query of the Query API, or one of its prefetches.
type qdrantQuery struct {
	Prefetch    json.RawMessage `json:"prefetch"`
	Query       json.RawMessage `json:"query"`
	Using       string          `json:"using"`
	Filter      json.RawMessage `json:"filter"`
	Limit       *int            `json:"limit"`
	WithPayload json.RawMessage `json:"with_payload"`
}

type qdrantScored struct {
	p     *qdrantPoint
	score float64
}

func (f *qdrantFake) query(w http.ResponseWriter, c *qdrantCollection, body []byte) {
	var q qdrantQuery
	if err := json.Unmarshal(body, &q); err != nil {
		qdrantError(w, http.StatusBadRequest, "Format error in JSON body: "+err.Error())
		return
	}
	hits, err := c.run(q, nil)
	if err != nil {
		qdrantError(w, http.StatusBadRequest, err.Error())
		return
	}
	payload := withPayload(q.WithPayload, false)
	out := []any{}
	for _, h := range hits {
		p := h.p.json(payload)
		p["score"] = h.score
		out = append(out, p)
	}
	qdrantResult(w, map[string]any{"points": out})
}

// run answers a query, a prefetch within the parent's filter.
func (c *qdrantCollection) run(q qdrantQuery, parent json.RawMessage) ([]qdrantScored, error) {
	limit := 10
	if q.Limit != nil {
		limit = *q.Limit
	}
	var prefetches []qdrantQuery
	if len(q.Prefetch) > 0 {
		if q.Prefetch[0] == '[' {
			if err := json.Unmarshal(q.Prefetch, &prefetches); err != nil {
				return nil, fmt.Errorf("format error in JSON body: prefetch: %w", err)
			}
		} else {
			var one qdrantQuery
			if err := json.Unmarshal(q.Prefetch, &one); err != nil {
				return nil, fmt.Errorf("format error in JSON body: prefetch: %w", err)
			}
			prefetches = []qdrantQuery{one}
		}
	}
	var fusion struct {
		Fusion string `json:"fusion"`
		RRF    *struct {
			K *float64 `json:"k"`
		} `json:"rrf"`
		Nearest json.RawMessage `json:"nearest"`
	}
	_ = json.Unmarshal(q.Query, &fusion)
	if fusion.Fusion != "" || fusion.RRF != nil {
		if fusion.Fusion != "" && fusion.Fusion != "rrf" {
			return nil, fmt.Errorf("fake Qdrant: unsupported fusion %q", fusion.Fusion)
		}
		if len(prefetches) == 0 {
			return nil, fmt.Errorf("wrong input: a fusion query needs prefetches")
		}
		k := 2.0
		if fusion.RRF != nil && fusion.RRF.K != nil {
			k = *fusion.RRF.K
		}
		scores := map[string]*qdrantScored{}
		for _, pq := range prefetches {
			hits, err := c.run(pq, joinFilters(parent, q.Filter))
			if err != nil {
				return nil, err
			}
			for rank, h := range hits {
				s, ok := scores[h.p.id]
				if !ok {
					s = &qdrantScored{p: h.p}
					scores[h.p.id] = s
				}
				s.score += 1 / (k + float64(rank+1))
			}
		}
		var out []qdrantScored
		for _, s := range scores {
			out = append(out, *s)
		}
		return top(out, limit), nil
	}
	if len(prefetches) > 0 {
		return nil, fmt.Errorf("fake Qdrant: only a fusion query over prefetches is supported")
	}
	raw := q.Query
	if fusion.Nearest != nil {
		raw = fusion.Nearest
	}
	pts, err := c.filtered(joinFilters(parent, q.Filter))
	if err != nil {
		return nil, err
	}
	if _, ok := c.dense[q.Using]; ok {
		var v []float64
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("format error in JSON body: dense query on %q: %w", q.Using, err)
		}
		if len(v) != c.dense[q.Using].Size {
			return nil, fmt.Errorf("wrong input: Vector dimension error: expected dim: %d, got %d", c.dense[q.Using].Size, len(v))
		}
		var out []qdrantScored
		for _, p := range pts {
			if d, ok := p.dense[q.Using]; ok {
				out = append(out, qdrantScored{p: p, score: cosine(v, d)})
			}
		}
		return top(out, limit), nil
	}
	if mod, ok := c.sparse[q.Using]; ok {
		var v qdrantSparse
		if err := json.Unmarshal(raw, &v); err != nil || len(v.Indices) != len(v.Values) {
			return nil, fmt.Errorf("format error in JSON body: sparse query on %q", q.Using)
		}
		holders, df := 0, map[uint32]int{}
		for _, p := range c.points {
			if s, ok := p.sparse[q.Using]; ok {
				holders++
				for _, i := range s.Indices {
					df[i]++
				}
			}
		}
		var out []qdrantScored
		for _, p := range pts {
			s, ok := p.sparse[q.Using]
			if !ok {
				continue
			}
			score, overlap := 0.0, false
			for qi, idx := range v.Indices {
				for di, d := range s.Indices {
					if d != idx {
						continue
					}
					overlap = true
					wgt := 1.0
					if mod == "idf" {
						n := float64(df[idx])
						wgt = math.Log(1 + (float64(holders)-n+0.5)/(n+0.5))
					}
					score += v.Values[qi] * s.Values[di] * wgt
				}
			}
			if overlap {
				out = append(out, qdrantScored{p: p, score: score})
			}
		}
		return top(out, limit), nil
	}
	return nil, fmt.Errorf("wrong input: Not existing vector name error: %q", q.Using)
}

func top(s []qdrantScored, limit int) []qdrantScored {
	slices.SortFunc(s, func(a, b qdrantScored) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return strings.Compare(a.p.id, b.p.id)
	})
	if len(s) > limit {
		s = s[:limit]
	}
	return s
}

func cosine(a, b []float64) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}

func joinFilters(a, b json.RawMessage) json.RawMessage {
	switch {
	case len(a) == 0:
		return b
	case len(b) == 0:
		return a
	}
	out, _ := json.Marshal(map[string]any{"must": []json.RawMessage{a, b}})
	return out
}

// filtered returns the points that match a filter (all of them for none).
func (c *qdrantCollection) filtered(filter json.RawMessage) ([]*qdrantPoint, error) {
	var out []*qdrantPoint
	for _, p := range c.points {
		ok, err := p.matches(filter)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, nil
}

type qdrantFilter struct {
	Must    []json.RawMessage `json:"must"`
	MustNot []json.RawMessage `json:"must_not"`
	Should  []json.RawMessage `json:"should"`
}

func (p *qdrantPoint) matches(filter json.RawMessage) (bool, error) {
	if len(filter) == 0 || string(filter) == "null" {
		return true, nil
	}
	var f qdrantFilter
	if err := json.Unmarshal(filter, &f); err != nil {
		return false, fmt.Errorf("format error in JSON body: filter: %w", err)
	}
	for _, c := range f.Must {
		ok, err := p.condition(c)
		if err != nil || !ok {
			return false, err
		}
	}
	for _, c := range f.MustNot {
		ok, err := p.condition(c)
		if err != nil || ok {
			return false, err
		}
	}
	if len(f.Should) == 0 {
		return true, nil
	}
	for _, c := range f.Should {
		ok, err := p.condition(c)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

func (p *qdrantPoint) condition(raw json.RawMessage) (bool, error) {
	var c struct {
		Key   string `json:"key"`
		Match *struct {
			Value any   `json:"value"`
			Any   []any `json:"any"`
		} `json:"match"`
		Range *struct {
			GTE *float64 `json:"gte"`
			LTE *float64 `json:"lte"`
		} `json:"range"`
		HasID   []any             `json:"has_id"`
		Must    []json.RawMessage `json:"must"`
		MustNot []json.RawMessage `json:"must_not"`
		Should  []json.RawMessage `json:"should"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return false, fmt.Errorf("format error in JSON body: condition: %w", err)
	}
	switch {
	case c.Key != "" && c.Match != nil:
		v, ok := p.payload[c.Key]
		if !ok {
			return false, nil
		}
		// An array payload matches when one of its values does, as on
		// Qdrant.
		values, many := v.([]any)
		if !many {
			values = []any{v}
		}
		return slices.ContainsFunc(values, func(v any) bool {
			if c.Match.Any != nil {
				return slices.ContainsFunc(c.Match.Any, func(a any) bool { return qdrantSameValue(a, v) })
			}
			return qdrantSameValue(c.Match.Value, v)
		}), nil
	case c.Key != "" && c.Range != nil:
		var n float64
		switch v := p.payload[c.Key].(type) {
		case float64:
			n = v
		case json.Number:
			f, err := v.Float64()
			if err != nil {
				return false, nil //nolint:nilerr // a non-numeric value is out of any range
			}
			n = f
		default:
			return false, nil // a missing value is out of any range
		}
		return (c.Range.GTE == nil || n >= *c.Range.GTE) && (c.Range.LTE == nil || n <= *c.Range.LTE), nil
	case c.HasID != nil:
		for _, raw := range c.HasID {
			id, err := qdrantID(raw)
			if err != nil {
				return false, err
			}
			if id == p.id {
				return true, nil
			}
		}
		return false, nil
	case c.Must != nil || c.MustNot != nil || c.Should != nil:
		return p.matches(raw)
	}
	return false, fmt.Errorf("fake Qdrant: unsupported condition %s", raw)
}

func qdrantSameValue(a, b any) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

func (p *qdrantPoint) json(payload bool) map[string]any {
	out := map[string]any{"id": p.rawID, "version": 0}
	if payload {
		out["payload"] = p.payload
	}
	return out
}

// withPayload reads a with_payload selector: true, false or a list of keys
// (taken as true).
func withPayload(raw json.RawMessage, def bool) bool {
	switch s := strings.TrimSpace(string(raw)); s {
	case "":
		return def
	case "false":
		return false
	default:
		return true
	}
}

// qdrantID checks a point id as Qdrant does, an unsigned integer or a UUID,
// and returns its canonical form.
func qdrantID(raw any) (string, error) {
	switch v := raw.(type) {
	case json.Number:
		if n, err := strconv.ParseUint(v.String(), 10, 64); err == nil {
			return strconv.FormatUint(n, 10), nil
		}
	case float64:
		if v >= 0 && v == math.Trunc(v) {
			return strconv.FormatUint(uint64(v), 10), nil
		}
	case string:
		if qdrantUUID.MatchString(v) {
			return normaliseQdrantID(v), nil
		}
	}
	return "", fmt.Errorf("format error in JSON body: value %v is not a valid point ID, valid values are either an unsigned integer or a UUID", raw)
}

func normaliseQdrantID(s string) string { return strings.ToLower(strings.ReplaceAll(s, "-", "")) }

func (f *qdrantFake) operation(w http.ResponseWriter) {
	f.opID++
	qdrantResult(w, map[string]any{"operation_id": f.opID, "status": "completed"})
}

func qdrantResult(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"result": result, "status": "ok", "time": time.Duration(0).Seconds()})
}

func qdrantError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"error": msg}, "time": 0})
}
