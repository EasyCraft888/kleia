package acceptance_test

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	pb "github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/encoding"
	grpcproto "google.golang.org/grpc/encoding/proto"
	grpcmem "google.golang.org/grpc/mem"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	protov2 "google.golang.org/protobuf/proto"

	"github.com/easycraft/kleia/internal/adapters/qdrant/qdranttest"
)

// qdrantFake is a Qdrant server on an in-memory listener, for the knowledge
// index scenarios (E38-11). It answers, in memory, the subset of the gRPC
// API (Qdrant ≥ 1.10, the official client's generated services) a
// knowledge index needs, and refuses what it does not understand with
// InvalidArgument rather than guessing:
//
//   - Qdrant: HealthCheck (its title and version, 1.12.0 unless the
//     scenario sets another);
//   - Collections: Get, Create with named dense vectors (size, distance)
//     and named sparse vectors (modifier Idf or none), Delete;
//   - Points: Upsert, Get (by ids), Delete (by ids or by filter), Scroll
//     (paged by id, 10 by default), Count, Query (a dense or sparse nearest
//     query, or prefetches fused by RRF), CreateFieldIndex (recorded only);
//   - filters: must / must_not / should of field conditions (match a
//     keyword, keywords, an integer or integers — on a list payload, any
//     of its values —, range gte / lte), has_id and nested filters;
//   - vectors: the dense / sparse variants of a vector, or its older
//     data / indices fields;
//   - point ids: unsigned integers or UUIDs, as Qdrant requires.
//
// Scores follow Qdrant: cosine on normalised dense vectors; for a sparse
// vector, the dot product, each term weighted with the Idf modifier by
// ln(1 + (N - n + 0.5) / (n + 0.5)) over the points holding that vector;
// RRF sums 1 / (k + rank), k = 2 unless the query sets it. A point lacking
// the vector a query uses is not a candidate. Defaults follow Qdrant too:
// no payload on a query unless asked, the payload on a scroll and a get.
//
// The server checks the api-key metadata against its key (Unauthenticated
// otherwise); a read-only key may read but not write (PermissionDenied).
// It records every call. Its fidelity to a real Qdrant is what the
// @network contract checks.
type qdrantFake struct {
	mu  sync.Mutex
	srv *qdranttest.Server

	key      string // the key every request must carry; "" for none
	readOnly string // a key that may only read

	version string      // the version HealthCheck reports
	status  int         // when set, the HTTP status every call is answered as
	garbage atomic.Bool // every answer is something other than protobuf

	collections map[string]*qdrantCollection
	requests    []qdrantRequest
	opID        uint64
}

// qdrantRequest is a call the fake received.
type qdrantRequest struct {
	method string // the full method name, e.g. /qdrant.Points/Query
	apiKey string // the api-key metadata
	body   []byte // the request, in JSON
	msg    protov2.Message
}

type qdrantCollection struct {
	dense   map[string]qdrantDenseParams
	sparse  map[string]string // name → modifier ("idf" or "")
	points  map[string]*qdrantPoint
	indexes []string
}

type qdrantDenseParams struct {
	Size     int
	Distance string
}

type qdrantSparse struct {
	Indices []uint32
	Values  []float64
}

type qdrantPoint struct {
	id      string
	rawID   *pb.PointId
	dense   map[string][]float64
	sparse  map[string]qdrantSparse
	payload map[string]any
}

// qdrantReads are the calls a read-only key may make.
var qdrantReads = map[string]bool{
	"/qdrant.Qdrant/HealthCheck": true, "/qdrant.Collections/Get": true, "/qdrant.Collections/List": true,
	"/qdrant.Collections/CollectionExists": true, "/qdrant.Points/Get": true, "/qdrant.Points/Scroll": true,
	"/qdrant.Points/Count": true, "/qdrant.Points/Query": true, "/qdrant.Points/Search": true,
}

func newQdrantFake(key string) *qdrantFake {
	f := &qdrantFake{key: key, version: "1.12.0", collections: map[string]*qdrantCollection{}}
	f.srv = qdranttest.Listen(func(s *grpc.Server) {
		pb.RegisterQdrantServer(s, fakeQdrantService{f: f})
		pb.RegisterCollectionsServer(s, fakeCollections{f: f})
		pb.RegisterPointsServer(s, fakePoints{f: f})
	}, grpc.UnaryInterceptor(f.intercept), grpc.ForceServerCodecV2(fakeCodec{f: f}))
	return f
}

// url is the fake's address; only its dial options reach it.
func (f *qdrantFake) url() string { return qdranttest.URL }

// dialOptions make a client reach the fake.
func (f *qdrantFake) dialOptions() []grpc.DialOption { return f.srv.DialOptions() }

func (f *qdrantFake) close() error { return f.srv.Close() }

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

// reportVersion makes HealthCheck report version.
func (f *qdrantFake) reportVersion(version string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version = version
}

// answer makes the server answer every call as an HTTP/2 server answering
// status would be read by a gRPC client.
func (f *qdrantFake) answer(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

// answerGarbage makes the server answer every call with HTML.
func (f *qdrantFake) answerGarbage() { f.garbage.Store(true) }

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

// createForeign creates, through the API, a collection of another tool
// under name: a vector "image" and one point.
func (f *qdrantFake) createForeign(ctx context.Context, name string) error {
	conn, err := grpc.NewClient("passthrough:///qdrant.invalid:6334", append(f.dialOptions(),
		grpc.WithTransportCredentials(insecure.NewCredentials()))...)
	if err != nil {
		return fmt.Errorf("connecting: %w", err)
	}
	defer func() { _ = conn.Close() }()
	f.mu.Lock()
	key := f.key
	f.mu.Unlock()
	if key != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "api-key", key)
	}
	if _, err := pb.NewCollectionsClient(conn).Create(ctx, &pb.CreateCollection{CollectionName: name,
		VectorsConfig: pb.NewVectorsConfigMap(map[string]*pb.VectorParams{"image": {Size: 4, Distance: pb.Distance_Dot}})}); err != nil {
		return fmt.Errorf("creating %s: %w", name, err)
	}
	if _, err := pb.NewPointsClient(conn).Upsert(ctx, &pb.UpsertPoints{CollectionName: name, Points: []*pb.PointStruct{{
		Id: pb.NewIDNum(1), Vectors: pb.NewVectorsMap(map[string]*pb.Vector{"image": pb.NewVectorDense([]float32{1, 0, 0, 0})}),
		Payload: pb.NewValueMap(map[string]any{"name": "holiday"}),
	}}}); err != nil {
		return fmt.Errorf("writing to %s: %w", name, err)
	}
	return nil
}

// intercept records a call, then answers it as the scenario set the
// server: a status, a refused key, or the service's answer. The fake is
// locked for the whole call.
func (f *qdrantFake) intercept(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	key := qdranttest.APIKey(ctx)
	msg, _ := req.(protov2.Message)
	body, _ := protojson.Marshal(msg)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, qdrantRequest{method: info.FullMethod, apiKey: key, body: body, msg: msg})
	if f.status != 0 {
		return nil, status.Errorf(httpCode(f.status), "fake Qdrant: HTTP status %d", f.status)
	}
	switch {
	case f.key == "":
	case key == f.key:
	case key != "" && key == f.readOnly:
		if !qdrantReads[info.FullMethod] {
			return nil, status.Error(codes.PermissionDenied, "Forbidden: the key is read-only")
		}
	default:
		return nil, status.Error(codes.Unauthenticated, "Must provide an API key or an Authorization bearer token")
	}
	return handler(ctx, req)
}

// httpCode is the gRPC code a client reads from an HTTP status, as grpc-go
// maps the status of an answer that is not gRPC.
func httpCode(s int) codes.Code {
	switch s {
	case 400:
		return codes.Internal
	case 401:
		return codes.Unauthenticated
	case 403:
		return codes.PermissionDenied
	case 404:
		return codes.Unimplemented
	case 429, 502, 503, 504:
		return codes.Unavailable
	}
	return codes.Unknown
}

// fakeCodec is protobuf, or HTML when the fake answers garbage.
type fakeCodec struct{ f *qdrantFake }

func (c fakeCodec) Marshal(v any) (grpcmem.BufferSlice, error) {
	if c.f.garbage.Load() {
		return grpcmem.BufferSlice{grpcmem.SliceBuffer("<html><body>Bad gateway</body></html>")}, nil
	}
	return encoding.GetCodecV2(grpcproto.Name).Marshal(v) //nolint:wrapcheck // the codec's own error
}

func (c fakeCodec) Unmarshal(data grpcmem.BufferSlice, v any) error {
	return encoding.GetCodecV2(grpcproto.Name).Unmarshal(data, v) //nolint:wrapcheck // the codec's own error
}

func (fakeCodec) Name() string { return grpcproto.Name }

func badRequest(format string, args ...any) error {
	return status.Errorf(codes.InvalidArgument, format, args...)
}

func notFound(name string) error {
	return status.Errorf(codes.NotFound, "Not found: Collection `%s` doesn't exist!", name)
}

var qdrantUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)

// The services, each on the fake, called with the fake locked.
type (
	fakeQdrantService struct {
		pb.UnimplementedQdrantServer
		f *qdrantFake
	}
	fakeCollections struct {
		pb.UnimplementedCollectionsServer
		f *qdrantFake
	}
	fakePoints struct {
		pb.UnimplementedPointsServer
		f *qdrantFake
	}
)

func (s fakeQdrantService) HealthCheck(context.Context, *pb.HealthCheckRequest) (*pb.HealthCheckReply, error) {
	return &pb.HealthCheckReply{Title: "qdrant - vector search engine", Version: s.f.version}, nil
}

func (s fakeCollections) Get(_ context.Context, in *pb.GetCollectionInfoRequest) (*pb.GetCollectionInfoResponse, error) {
	c, ok := s.f.collections[in.GetCollectionName()]
	if !ok {
		return nil, notFound(in.GetCollectionName())
	}
	dense := map[string]*pb.VectorParams{}
	for n, p := range c.dense {
		dense[n] = &pb.VectorParams{Size: uint64(p.Size), Distance: pb.Distance(pb.Distance_value[p.Distance])} //nolint:gosec // a positive size
	}
	sparse := map[string]*pb.SparseVectorParams{}
	for n, mod := range c.sparse {
		sparse[n] = &pb.SparseVectorParams{}
		if mod == "idf" {
			sparse[n].Modifier = pb.Modifier_Idf.Enum()
		}
	}
	count := uint64(len(c.points))
	params := &pb.CollectionParams{VectorsConfig: pb.NewVectorsConfigMap(dense)}
	if len(sparse) > 0 {
		params.SparseVectorsConfig = pb.NewSparseVectorsConfig(sparse)
	}
	return &pb.GetCollectionInfoResponse{Result: &pb.CollectionInfo{
		Status: pb.CollectionStatus_Green, PointsCount: &count, Config: &pb.CollectionConfig{Params: params},
	}}, nil
}

func (s fakeCollections) Create(_ context.Context, in *pb.CreateCollection) (*pb.CollectionOperationResponse, error) {
	name := in.GetCollectionName()
	if _, exists := s.f.collections[name]; exists {
		return nil, status.Errorf(codes.AlreadyExists, "Wrong input: Collection `%s` already exists!", name)
	}
	nc := &qdrantCollection{dense: map[string]qdrantDenseParams{}, sparse: map[string]string{}, points: map[string]*qdrantPoint{}}
	vectors := in.GetVectorsConfig().GetParamsMap().GetMap()
	if p := in.GetVectorsConfig().GetParams(); p != nil {
		vectors = map[string]*pb.VectorParams{"": p}
	}
	for n, v := range vectors {
		switch v.GetDistance() {
		case pb.Distance_Cosine, pb.Distance_Dot, pb.Distance_Euclid, pb.Distance_Manhattan:
		default:
			return nil, badRequest("Wrong input: unknown distance %s", v.GetDistance())
		}
		if v.GetSize() == 0 {
			return nil, badRequest("Validation error: size must be positive")
		}
		nc.dense[n] = qdrantDenseParams{Size: int(v.GetSize()), Distance: v.GetDistance().String()} //nolint:gosec // a vector size
	}
	for n, v := range in.GetSparseVectorsConfig().GetMap() {
		switch v.GetModifier() {
		case pb.Modifier_None:
			nc.sparse[n] = ""
		case pb.Modifier_Idf:
			nc.sparse[n] = "idf"
		default:
			return nil, badRequest("Wrong input: unknown modifier %s", v.GetModifier())
		}
	}
	s.f.collections[name] = nc
	return &pb.CollectionOperationResponse{Result: true}, nil
}

func (s fakeCollections) Delete(_ context.Context, in *pb.DeleteCollection) (*pb.CollectionOperationResponse, error) {
	_, exists := s.f.collections[in.GetCollectionName()]
	delete(s.f.collections, in.GetCollectionName())
	return &pb.CollectionOperationResponse{Result: exists}, nil
}

// in is the collection a points call names.
func (s fakePoints) in(name string) (*qdrantCollection, error) {
	c, ok := s.f.collections[name]
	if !ok {
		return nil, notFound(name)
	}
	return c, nil
}

func (s fakePoints) operation() *pb.PointsOperationResponse {
	s.f.opID++
	id := s.f.opID
	return &pb.PointsOperationResponse{Result: &pb.UpdateResult{OperationId: &id, Status: pb.UpdateStatus_Completed}}
}

func (s fakePoints) CreateFieldIndex(_ context.Context, in *pb.CreateFieldIndexCollection) (*pb.PointsOperationResponse, error) {
	c, err := s.in(in.GetCollectionName())
	if err != nil {
		return nil, err
	}
	if in.GetFieldName() == "" {
		return nil, badRequest("Validation error: field_name is empty")
	}
	c.indexes = append(c.indexes, in.GetFieldName())
	return s.operation(), nil
}

func (s fakePoints) Upsert(_ context.Context, in *pb.UpsertPoints) (*pb.PointsOperationResponse, error) {
	c, err := s.in(in.GetCollectionName())
	if err != nil {
		return nil, err
	}
	var points []*qdrantPoint
	for _, ip := range in.GetPoints() {
		p, err := c.point(ip)
		if err != nil {
			return nil, err
		}
		points = append(points, p)
	}
	for _, p := range points {
		c.points[p.id] = p
	}
	return s.operation(), nil
}

// point reads a point of an upsert against the collection's vectors.
func (c *qdrantCollection) point(ip *pb.PointStruct) (*qdrantPoint, error) {
	id, err := qdrantID(ip.GetId())
	if err != nil {
		return nil, err
	}
	p := &qdrantPoint{id: id, rawID: ip.GetId(), dense: map[string][]float64{}, sparse: map[string]qdrantSparse{},
		payload: pb.ValueMapToMap(ip.GetPayload())}
	vectors := ip.GetVectors().GetVectors().GetVectors()
	if v := ip.GetVectors().GetVector(); v != nil {
		vectors = map[string]*pb.Vector{"": v}
	}
	for name, v := range vectors {
		dense, sparse, isSparse := vectorOf(v)
		if params, ok := c.dense[name]; ok && !isSparse {
			if len(dense) != params.Size {
				return nil, badRequest("Wrong input: Vector dimension error: expected dim: %d, got %d", params.Size, len(dense))
			}
			p.dense[name] = dense
			continue
		}
		if _, ok := c.sparse[name]; ok && isSparse {
			if len(sparse.Indices) != len(sparse.Values) {
				return nil, badRequest("Validation error: sparse vector %s must have as many indices as values", name)
			}
			p.sparse[name] = sparse
			continue
		}
		return nil, badRequest("Wrong input: Not existing vector name error: %s", name)
	}
	return p, nil
}

// vectorOf reads a vector, in its dense / sparse variant or in its older
// data / indices fields.
//
//nolint:staticcheck // the older fields are what Qdrant 1.10 sends and reads
func vectorOf(v *pb.Vector) (dense []float64, sparse qdrantSparse, isSparse bool) {
	switch {
	case v.GetDense() != nil:
		return floats(v.GetDense().GetData()), qdrantSparse{}, false
	case v.GetSparse() != nil:
		return nil, qdrantSparse{Indices: v.GetSparse().GetIndices(), Values: floats(v.GetSparse().GetValues())}, true
	case v.GetIndices() != nil:
		return nil, qdrantSparse{Indices: v.GetIndices().GetData(), Values: floats(v.GetData())}, true
	}
	return floats(v.GetData()), qdrantSparse{}, false
}

func floats(v []float32) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(x)
	}
	return out
}

func (s fakePoints) Get(_ context.Context, in *pb.GetPoints) (*pb.GetResponse, error) {
	c, err := s.in(in.GetCollectionName())
	if err != nil {
		return nil, err
	}
	out := &pb.GetResponse{}
	for _, raw := range in.GetIds() {
		id, err := qdrantID(raw)
		if err != nil {
			return nil, err
		}
		if p, ok := c.points[id]; ok {
			out.Result = append(out.Result, p.retrieved(in.GetWithPayload(), true))
		}
	}
	return out, nil
}

func (s fakePoints) Delete(_ context.Context, in *pb.DeletePoints) (*pb.PointsOperationResponse, error) {
	c, err := s.in(in.GetCollectionName())
	if err != nil {
		return nil, err
	}
	switch sel := in.GetPoints().GetPointsSelectorOneOf().(type) {
	case *pb.PointsSelector_Filter:
		pts, err := c.filtered(sel.Filter)
		if err != nil {
			return nil, err
		}
		for _, p := range pts {
			delete(c.points, p.id)
		}
	case *pb.PointsSelector_Points:
		for _, raw := range sel.Points.GetIds() {
			id, err := qdrantID(raw)
			if err != nil {
				return nil, err
			}
			delete(c.points, id)
		}
	default:
		return nil, badRequest("Validation error: a points selector is required")
	}
	return s.operation(), nil
}

func (s fakePoints) Scroll(_ context.Context, in *pb.ScrollPoints) (*pb.ScrollResponse, error) {
	c, err := s.in(in.GetCollectionName())
	if err != nil {
		return nil, err
	}
	limit := 10
	if in.Limit != nil {
		limit = int(in.GetLimit())
	}
	pts, err := c.filtered(in.GetFilter())
	if err != nil {
		return nil, err
	}
	slices.SortFunc(pts, func(a, b *qdrantPoint) int { return strings.Compare(a.id, b.id) })
	if in.Offset != nil {
		from, err := qdrantID(in.GetOffset())
		if err != nil {
			return nil, err
		}
		i, _ := slices.BinarySearchFunc(pts, from, func(p *qdrantPoint, id string) int { return strings.Compare(p.id, id) })
		pts = pts[i:]
	}
	out := &pb.ScrollResponse{}
	if len(pts) > limit {
		out.NextPageOffset = pts[limit].rawID
		pts = pts[:limit]
	}
	for _, p := range pts {
		out.Result = append(out.Result, p.retrieved(in.GetWithPayload(), true))
	}
	return out, nil
}

func (s fakePoints) Count(_ context.Context, in *pb.CountPoints) (*pb.CountResponse, error) {
	c, err := s.in(in.GetCollectionName())
	if err != nil {
		return nil, err
	}
	pts, err := c.filtered(in.GetFilter())
	if err != nil {
		return nil, err
	}
	return &pb.CountResponse{Result: &pb.CountResult{Count: uint64(len(pts))}}, nil
}

// qdrantQuery is a query of the Query API, or one of its prefetches.
type qdrantQuery struct {
	prefetch []*pb.PrefetchQuery
	query    *pb.Query
	using    string
	filter   *pb.Filter
	limit    *uint64
}

func prefetchQuery(p *pb.PrefetchQuery) qdrantQuery {
	return qdrantQuery{prefetch: p.GetPrefetch(), query: p.GetQuery(), using: p.GetUsing(), filter: p.GetFilter(), limit: p.Limit}
}

type qdrantScored struct {
	p     *qdrantPoint
	score float64
}

func (s fakePoints) Query(_ context.Context, in *pb.QueryPoints) (*pb.QueryResponse, error) {
	c, err := s.in(in.GetCollectionName())
	if err != nil {
		return nil, err
	}
	q := qdrantQuery{prefetch: in.GetPrefetch(), query: in.GetQuery(), using: in.GetUsing(), filter: in.GetFilter(), limit: in.Limit}
	hits, err := c.run(q, nil)
	if err != nil {
		return nil, err
	}
	out := &pb.QueryResponse{}
	for _, h := range hits {
		r := h.p.retrieved(in.GetWithPayload(), false)
		out.Result = append(out.Result, &pb.ScoredPoint{Id: r.GetId(), Payload: r.GetPayload(), Score: float32(h.score)})
	}
	return out, nil
}

// run answers a query, a prefetch within its parents' filters.
func (c *qdrantCollection) run(q qdrantQuery, parents []*pb.Filter) ([]qdrantScored, error) {
	limit := 10
	if q.limit != nil {
		limit = int(*q.limit) //nolint:gosec // a small limit
	}
	filters := parents
	if q.filter != nil {
		filters = append(slices.Clone(parents), q.filter)
	}
	k := 2.0
	switch v := q.query.GetVariant().(type) {
	case *pb.Query_Fusion:
		if v.Fusion != pb.Fusion_RRF {
			return nil, badRequest("fake Qdrant: unsupported fusion %s", v.Fusion)
		}
	case *pb.Query_Rrf:
		if v.Rrf.K != nil {
			k = float64(v.Rrf.GetK())
		}
	case *pb.Query_Nearest:
		if len(q.prefetch) > 0 {
			return nil, badRequest("fake Qdrant: only a fusion query over prefetches is supported")
		}
		return c.nearest(v.Nearest, q.using, filters, limit)
	default:
		return nil, badRequest("fake Qdrant: unsupported query %T", v)
	}
	if len(q.prefetch) == 0 {
		return nil, badRequest("Wrong input: a fusion query needs prefetches")
	}
	scores := map[string]*qdrantScored{}
	for _, pq := range q.prefetch {
		hits, err := c.run(prefetchQuery(pq), filters)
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

// nearest scores the points within filters against a dense or a sparse
// vector.
func (c *qdrantCollection) nearest(in *pb.VectorInput, using string, filters []*pb.Filter, limit int) ([]qdrantScored, error) {
	pts, err := c.filtered(filters...)
	if err != nil {
		return nil, err
	}
	if params, ok := c.dense[using]; ok {
		if in.GetDense() == nil {
			return nil, badRequest("Wrong input: dense query on %q expects a dense vector", using)
		}
		v := floats(in.GetDense().GetData())
		if len(v) != params.Size {
			return nil, badRequest("Wrong input: Vector dimension error: expected dim: %d, got %d", params.Size, len(v))
		}
		var out []qdrantScored
		for _, p := range pts {
			if d, ok := p.dense[using]; ok {
				out = append(out, qdrantScored{p: p, score: cosine(v, d)})
			}
		}
		return top(out, limit), nil
	}
	mod, ok := c.sparse[using]
	if !ok {
		return nil, badRequest("Wrong input: Not existing vector name error: %q", using)
	}
	sv := in.GetSparse()
	if sv == nil || len(sv.GetIndices()) != len(sv.GetValues()) {
		return nil, badRequest("Wrong input: sparse query on %q expects a sparse vector", using)
	}
	holders, df := 0, map[uint32]int{}
	for _, p := range c.points {
		if s, ok := p.sparse[using]; ok {
			holders++
			for _, i := range s.Indices {
				df[i]++
			}
		}
	}
	var out []qdrantScored
	for _, p := range pts {
		s, ok := p.sparse[using]
		if !ok {
			continue
		}
		score, overlap := 0.0, false
		for qi, idx := range sv.GetIndices() {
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
				score += float64(sv.GetValues()[qi]) * s.Values[di] * wgt
			}
		}
		if overlap {
			out = append(out, qdrantScored{p: p, score: score})
		}
	}
	return top(out, limit), nil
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

// filtered returns the points that match every filter (all of them for
// none).
func (c *qdrantCollection) filtered(filters ...*pb.Filter) ([]*qdrantPoint, error) {
	var out []*qdrantPoint
	for _, p := range c.points {
		ok := true
		for _, f := range filters {
			m, err := p.matches(f)
			if err != nil {
				return nil, err
			}
			ok = ok && m
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func (p *qdrantPoint) matches(f *pb.Filter) (bool, error) {
	if f == nil {
		return true, nil
	}
	if f.MinShould != nil {
		return false, badRequest("fake Qdrant: unsupported min_should")
	}
	for _, c := range f.GetMust() {
		ok, err := p.condition(c)
		if err != nil || !ok {
			return false, err
		}
	}
	for _, c := range f.GetMustNot() {
		ok, err := p.condition(c)
		if err != nil || ok {
			return false, err
		}
	}
	if len(f.GetShould()) == 0 {
		return true, nil
	}
	for _, c := range f.GetShould() {
		ok, err := p.condition(c)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

func (p *qdrantPoint) condition(c *pb.Condition) (bool, error) {
	switch v := c.GetConditionOneOf().(type) {
	case *pb.Condition_Field:
		return p.field(v.Field)
	case *pb.Condition_HasId:
		for _, raw := range v.HasId.GetHasId() {
			id, err := qdrantID(raw)
			if err != nil {
				return false, err
			}
			if id == p.id {
				return true, nil
			}
		}
		return false, nil
	case *pb.Condition_Filter:
		return p.matches(v.Filter)
	}
	return false, badRequest("fake Qdrant: unsupported condition %v", c)
}

func (p *qdrantPoint) field(fc *pb.FieldCondition) (bool, error) {
	switch {
	case fc.GetMatch() != nil:
		v, ok := p.payload[fc.GetKey()]
		if !ok {
			return false, nil
		}
		var want []any
		switch m := fc.GetMatch().GetMatchValue().(type) {
		case *pb.Match_Keyword:
			want = []any{m.Keyword}
		case *pb.Match_Keywords:
			for _, s := range m.Keywords.GetStrings() {
				want = append(want, s)
			}
		case *pb.Match_Integer:
			want = []any{m.Integer}
		case *pb.Match_Integers:
			for _, n := range m.Integers.GetIntegers() {
				want = append(want, n)
			}
		case *pb.Match_Boolean:
			want = []any{m.Boolean}
		default:
			return false, badRequest("fake Qdrant: unsupported match %T", m)
		}
		// A list payload matches when one of its values does, as on
		// Qdrant.
		values, many := v.([]any)
		if !many {
			values = []any{v}
		}
		return slices.ContainsFunc(values, func(v any) bool {
			return slices.ContainsFunc(want, func(w any) bool { return qdrantSameValue(w, v) })
		}), nil
	case fc.GetRange() != nil:
		var n float64
		switch v := p.payload[fc.GetKey()].(type) {
		case int64:
			n = float64(v)
		case float64:
			n = v
		default:
			return false, nil // a missing or non-numeric value is out of any range
		}
		r := fc.GetRange()
		return (r.Gte == nil || n >= r.GetGte()) && (r.Lte == nil || n <= r.GetLte()) &&
			(r.Gt == nil || n > r.GetGt()) && (r.Lt == nil || n < r.GetLt()), nil
	}
	return false, badRequest("fake Qdrant: unsupported field condition %v", fc)
}

func qdrantSameValue(a, b any) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

// retrieved is the point as the server returns it, with its payload when
// the selector (or, without one, def) asks for it.
func (p *qdrantPoint) retrieved(sel *pb.WithPayloadSelector, def bool) *pb.RetrievedPoint {
	out := &pb.RetrievedPoint{Id: p.rawID}
	keep := func(string) bool { return def }
	switch s := sel.GetSelectorOptions().(type) {
	case *pb.WithPayloadSelector_Enable:
		keep = func(string) bool { return s.Enable }
	case *pb.WithPayloadSelector_Include:
		keep = func(k string) bool { return slices.Contains(s.Include.GetFields(), k) }
	case *pb.WithPayloadSelector_Exclude:
		keep = func(k string) bool { return !slices.Contains(s.Exclude.GetFields(), k) }
	}
	kept := map[string]any{}
	for k, v := range p.payload {
		if keep(k) {
			kept[k] = v
		}
	}
	if len(kept) > 0 {
		out.Payload = pb.NewValueMap(kept)
	}
	return out
}

// qdrantID checks a point id as Qdrant does, an unsigned integer or a UUID,
// and returns its canonical form.
func qdrantID(id *pb.PointId) (string, error) {
	switch v := id.GetPointIdOptions().(type) {
	case *pb.PointId_Num:
		return strconv.FormatUint(v.Num, 10), nil
	case *pb.PointId_Uuid:
		if qdrantUUID.MatchString(v.Uuid) {
			return strings.ToLower(strings.ReplaceAll(v.Uuid, "-", "")), nil
		}
	}
	return "", badRequest("Unable to parse UUID: %v, valid values are either an unsigned integer or a UUID", id)
}
