// Package qdrant implements ports.KnowledgeIndex on a Qdrant server the
// user hosts or rents (ADR 0058), over Qdrant's gRPC API with the official
// Go client's generated stubs. It behaves as the SQLite index: the same
// contract (features/knowledge/index.feature, filtered-index.feature) runs
// against both.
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
// A search is one Query call fusing a dense and a sparse prefetch by
// Reciprocal Rank Fusion, the search's filter set on each prefetch
// (ADR 0064). Every failure is a code; nothing is written on
// the user's machine.
package qdrant

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	pb "github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultCollection is the collection of the index when Options names none.
const DefaultCollection = "kleia"

// DefaultPort is the gRPC port of a server whose address names none.
const DefaultPort = "6334"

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
	// URL is the server's gRPC address, e.g. http://127.0.0.1:6334: http
	// is a plaintext connection, https a TLS one checked against the
	// system's roots; without a port, 6334.
	URL string
	// APIKey is the keychain reference of the server's key; empty for a
	// server without a key. The key is read from Secrets at each request.
	APIKey  ports.SecretRef
	Secrets ports.Secrets
	// Collection is the collection's name; empty is DefaultCollection.
	Collection string
	// DialOptions are added to the connection's options (tests reach an
	// in-memory server through them).
	DialOptions []grpc.DialOption
	// Now is the clock of IndexedAt; nil is time.Now.
	Now func() time.Time
}

// Index is the knowledge index on a Qdrant collection.
type Index struct {
	conn        *grpc.ClientConn
	server      pb.QdrantClient
	collections pb.CollectionsClient
	points      pb.PointsClient
	collection  string
	apiKey      ports.SecretRef
	secrets     ports.Secrets
	now         func() time.Time

	mu      sync.Mutex
	model   *ports.EmbeddingModel // the model last read or set; nil: not read yet
	checked bool                  // the server's version was checked
}

var _ ports.KnowledgeIndex = (*Index)(nil)

// New checks the options and returns the index. It sends no request: the
// connection opens at the first call.
func New(o Options) (*Index, error) {
	target, creds, err := dialTarget(o.URL)
	if err != nil {
		return nil, err
	}
	if o.APIKey != "" && (!o.APIKey.Valid() || o.Secrets == nil) {
		return nil, fmt.Errorf("qdrant: the key reference %q needs a keychain: %w", o.APIKey, errcode.New(errcode.SettingsInvalid))
	}
	collection := o.Collection
	if collection == "" {
		collection = DefaultCollection
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	conn, err := grpc.NewClient(target, dialOptions(creds, o.DialOptions)...)
	if err != nil {
		return nil, fmt.Errorf("qdrant: server address: %w",
			errcode.Wrap(errcode.SettingsInvalidURL, fmt.Errorf("%w: %w", ports.ErrKnowledgeStoreUnreachable, err)))
	}
	return &Index{
		conn: conn, server: pb.NewQdrantClient(conn), collections: pb.NewCollectionsClient(conn), points: pb.NewPointsClient(conn),
		collection: collection, apiKey: o.APIKey, secrets: o.Secrets, now: now,
	}, nil
}

// Reconnection and liveness of the connection. The connection lives as
// long as the store is chosen: after a server restart it must come back
// within seconds, not after gRPC's default backoff (up to 120 s), and a
// connection the network silently dropped must fail at the next ping, not
// at the call's deadline. No ping without a call in flight
// (PermitWithoutStream): Qdrant would answer GOAWAY too_many_pings.
var (
	reconnect = grpc.ConnectParams{
		Backoff:           backoff.Config{BaseDelay: time.Second, Multiplier: 1.6, Jitter: 0.2, MaxDelay: 5 * time.Second},
		MinConnectTimeout: 10 * time.Second,
	}
	liveness = keepalive.ClientParameters{Time: 30 * time.Second, Timeout: 10 * time.Second}
)

// dialOptions are the connection's options, then the caller's.
func dialOptions(creds credentials.TransportCredentials, extra []grpc.DialOption) []grpc.DialOption {
	return append([]grpc.DialOption{
		grpc.WithTransportCredentials(creds),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(maxResponse)),
		grpc.WithConnectParams(reconnect),
		grpc.WithKeepaliveParams(liveness),
	}, extra...)
}

// CheckAddress tells whether raw is a server address the index accepts:
// http or https, a host, an optional port, and no user, path, query or
// fragment. The settings check it at save and test, so that an address
// the index would refuse is never saved. It fails with
// settings.invalid_url.
func CheckAddress(raw string) error {
	_, _, err := dialTarget(raw)
	return err
}

// dialTarget reads a server's address: its gRPC target, host:port, and the
// credentials of its scheme. The address has no path, query or fragment. An
// address refused is a failure of the store (ErrKnowledgeStoreUnreachable)
// with the code settings.invalid_url: the settings show it with the store.
func dialTarget(raw string) (string, credentials.TransportCredentials, error) {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return "", nil, fmt.Errorf("qdrant: server address: %w",
			errcode.Wrap(errcode.SettingsInvalidURL, fmt.Errorf("%w: invalid address", ports.ErrKnowledgeStoreUnreachable)))
	}
	port := u.Port()
	if port == "" {
		port = DefaultPort
	}
	creds := insecure.NewCredentials()
	if u.Scheme == "https" {
		creds = credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}) // nil RootCAs: the system's roots
	}
	// passthrough: the address is dialled as given, the way an HTTP
	// client would, rather than resolved once by gRPC.
	return "passthrough:///" + net.JoinHostPort(u.Hostname(), port), creds, nil
}

// Close closes the connection to the server. A call after Close fails.
func (x *Index) Close() error {
	if err := x.conn.Close(); err != nil {
		return fmt.Errorf("qdrant: close: %w", err)
	}
	return nil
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

// is matches a keyword field on one value.
func is(key, value string) *pb.Condition { return pb.NewMatchKeyword(key, value) }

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
	res, err := invoke(ctx, x, "points.get", func(c context.Context) (*pb.GetResponse, error) {
		return x.points.Get(c, &pb.GetPoints{
			CollectionName: x.collection, Ids: []*pb.PointId{pb.NewID(metaID)}, WithPayload: pb.NewWithPayload(true),
		})
	})
	if errors.Is(err, errNotFound) || (err == nil && len(res.GetResult()) == 0) {
		x.remember(ports.EmbeddingModel{})
		return ports.EmbeddingModel{}, nil
	}
	if err != nil {
		return ports.EmbeddingModel{}, err
	}
	p := res.GetResult()[0].GetPayload()
	m := ports.EmbeddingModel{ID: p["model"].GetStringValue(), Dimensions: int(p["dimensions"].GetIntegerValue())}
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
	if _, err := invoke(ctx, x, "collections.delete", func(c context.Context) (*pb.CollectionOperationResponse, error) {
		return x.collections.Delete(c, &pb.DeleteCollection{CollectionName: x.collection})
	}); err != nil && !errors.Is(err, errNotFound) {
		return false, err
	}
	x.remember(ports.EmbeddingModel{})
	if err := x.create(ctx, m); err != nil {
		return false, err
	}
	meta := &pb.PointStruct{Id: pb.NewID(metaID), Vectors: noVector(), Payload: map[string]*pb.Value{
		"type": pb.NewValueString(typeMeta), "model": pb.NewValueString(m.ID), "dimensions": pb.NewValueInt(int64(m.Dimensions)),
	}}
	if err := x.upsert(ctx, []*pb.PointStruct{meta}); err != nil {
		return false, err
	}
	x.remember(m)
	return true, nil
}

// create creates the collection at the model's size, with its payload
// indexes.
func (x *Index) create(ctx context.Context, m ports.EmbeddingModel) error {
	_, err := invoke(ctx, x, "collections.create", func(c context.Context) (*pb.CollectionOperationResponse, error) {
		return x.collections.Create(c, &pb.CreateCollection{
			CollectionName: x.collection,
			VectorsConfig: pb.NewVectorsConfigMap(map[string]*pb.VectorParams{
				denseVector: {Size: uint64(m.Dimensions), Distance: pb.Distance_Cosine}, //nolint:gosec // Dimensions > 0, checked by SetModel
			}),
			SparseVectorsConfig: pb.NewSparseVectorsConfig(map[string]*pb.SparseVectorParams{
				sparseName: {Modifier: pb.Modifier_Idf.Enum()},
			}),
		})
	})
	if err := found(err); err != nil {
		return err
	}
	for _, field := range payloadIndexes {
		wait := true
		_, err := invoke(ctx, x, "collections.index", func(c context.Context) (*pb.PointsOperationResponse, error) {
			return x.points.CreateFieldIndex(c, &pb.CreateFieldIndexCollection{
				CollectionName: x.collection, Wait: &wait, FieldName: field.name, FieldType: field.schema.Enum(),
			})
		})
		if err := found(err); err != nil {
			return err
		}
	}
	return nil
}

// noVector is the vectors of a point that has none: the meta and source
// points.
func noVector() *pb.Vectors { return pb.NewVectorsMap(map[string]*pb.Vector{}) }

// payloadIndexes are the payload fields a filter reads and their schema:
// the type of point, the source, and the chunk's metadata (ADR 0064). A
// collection created before the metadata has no index on them: Qdrant then
// filters without one.
var payloadIndexes = []struct {
	name   string
	schema pb.FieldType
}{
	{"type", pb.FieldType_FieldTypeKeyword}, {"kind", pb.FieldType_FieldTypeKeyword}, {"ref", pb.FieldType_FieldTypeKeyword},
	{"account", pb.FieldType_FieldTypeKeyword}, {"folder", pb.FieldType_FieldTypeKeyword}, {"sender", pb.FieldType_FieldTypeKeyword},
	{"sender_domain", pb.FieldType_FieldTypeKeyword}, {"date", pb.FieldType_FieldTypeInteger},
	{"project", pb.FieldType_FieldTypeKeyword},
}

// minVersion is the oldest Qdrant the index works with: the Query API, its
// RRF fusion and the idf modifier of sparse vectors come with 1.10.
var minVersion = [2]int{1, 10}

// checkVersion reads the server's version once (HealthCheck); an older
// server, or one that tells no version, is refused.
func (x *Index) checkVersion(ctx context.Context) error {
	x.mu.Lock()
	checked := x.checked
	x.mu.Unlock()
	if checked {
		return nil
	}
	reply, err := invoke(ctx, x, "server.version", func(c context.Context) (*pb.HealthCheckReply, error) {
		return x.server.HealthCheck(c, &pb.HealthCheckRequest{})
	})
	switch {
	case errors.Is(err, errNotFound):
		err = rejected(errors.New("qdrant: the server tells no version"))
	case err == nil && !atLeast(reply.GetVersion(), minVersion):
		err = rejected(fmt.Errorf("qdrant: version %q, want %d.%d or later", reply.GetVersion(), minVersion[0], minVersion[1]))
		if ctx.Value(quiet{}) == nil {
			slog.Warn("qdrant: request failed", "endpoint", "server.version", "code", codeOf(err))
		}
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
	res, err := invoke(ctx, x, "collections.get", func(c context.Context) (*pb.GetCollectionInfoResponse, error) {
		return x.collections.Get(c, &pb.GetCollectionInfoRequest{CollectionName: x.collection})
	})
	info := res.GetResult()
	switch {
	case errors.Is(err, errNotFound):
		return nil
	case err != nil:
		return err
	case info.PointsCount != nil && info.GetPointsCount() == 0:
		return nil
	}
	p := info.GetConfig().GetParams()
	vectors := p.GetVectorsConfig().GetParamsMap().GetMap() // nil for one unnamed vector
	sparse := p.GetSparseVectorsConfig().GetMap()
	if len(vectors) == 1 && vectors[denseVector] != nil && len(sparse) == 1 && sparse[sparseName] != nil {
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
func (x *Index) upsert(ctx context.Context, points []*pb.PointStruct) error {
	wait := true
	_, err := invoke(ctx, x, "points.upsert", func(c context.Context) (*pb.PointsOperationResponse, error) {
		return x.points.Upsert(c, &pb.UpsertPoints{CollectionName: x.collection, Wait: &wait, Points: points})
	})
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
	points := make([]*pb.PointStruct, 0, len(chunks))
	for i, c := range chunks {
		points = append(points, &pb.PointStruct{
			Id: pb.NewID(pointID(typeChunk, src.Kind, src.Ref, i)), Vectors: chunkVectors(c), Payload: chunkPayload(src, i, c),
		})
	}
	for start := 0; start < len(points); start += pointsBatch {
		if err := x.upsert(ctx, points[start:min(start+pointsBatch, len(points))]); err != nil {
			return err
		}
	}
	source := &pb.PointStruct{Id: pb.NewID(pointID(typeSource, src.Kind, src.Ref, 0)), Vectors: noVector(), Payload: map[string]*pb.Value{
		"type": pb.NewValueString(typeSource), "kind": pb.NewValueString(src.Kind), "ref": pb.NewValueString(src.Ref),
		"fingerprint": pb.NewValueString(src.Fingerprint), "indexed_at": pb.NewValueInt(x.now().UnixNano()),
		"chunks": pb.NewValueInt(int64(len(chunks))),
	}}
	return x.upsert(ctx, []*pb.PointStruct{source})
}

// chunkVectors are the dense and sparse vectors of a chunk, in the fields
// every Qdrant since 1.10 reads.
//
//nolint:staticcheck // data and indices are deprecated by newer servers, which still read them; the dense/sparse oneof is unknown to a 1.10 one
func chunkVectors(c ports.KnowledgeChunk) *pb.Vectors {
	vectors := map[string]*pb.Vector{denseVector: {Data: c.Vector}}
	if s := bm25Vector(c.Text); len(s.Indices) > 0 {
		vectors[sparseName] = &pb.Vector{Data: s.Values, Indices: &pb.SparseIndices{Data: s.Indices}}
	}
	return pb.NewVectorsMap(vectors)
}

// chunkPayload is the payload of a chunk: its source, its position, its
// text and the metadata it has.
func chunkPayload(src ports.KnowledgeSource, ord int, c ports.KnowledgeChunk) map[string]*pb.Value {
	payload := map[string]*pb.Value{
		"type": pb.NewValueString(typeChunk), "kind": pb.NewValueString(src.Kind), "ref": pb.NewValueString(src.Ref),
		"ord": pb.NewValueInt(int64(ord)), "text": pb.NewValueString(c.Text),
	}
	for field, value := range map[string]string{
		"account": c.Meta.Account, "sender": c.Meta.Sender, "sender_domain": c.Meta.SenderDomain, "project": c.Meta.Project,
		"chapter": c.Meta.Chapter, // shown with the passage, never a filter (ADR 0067)
	} {
		if value != "" {
			payload[field] = pb.NewValueString(value)
		}
	}
	if len(c.Meta.Folders) > 0 {
		// An array: a match on it is a match on any of its values.
		folders := make([]*pb.Value, 0, len(c.Meta.Folders))
		for _, f := range c.Meta.Folders {
			folders = append(folders, pb.NewValueString(f))
		}
		payload["folder"] = pb.NewValueFromList(folders...)
	}
	if !c.Meta.Date.IsZero() {
		payload["date"] = pb.NewValueInt(c.Meta.Date.Unix())
	}
	if c.Meta.Page > 0 {
		payload["page"] = pb.NewValueInt(int64(c.Meta.Page)) // shown with the passage, not indexed: never a filter (ADR 0066)
	}
	return payload
}

// Forget deletes every point of a source, its source point and its chunks.
func (x *Index) Forget(ctx context.Context, ref ports.KnowledgeRef) error {
	wait := true
	_, err := invoke(ctx, x, "points.delete", func(c context.Context) (*pb.PointsOperationResponse, error) {
		return x.points.Delete(c, &pb.DeletePoints{
			CollectionName: x.collection, Wait: &wait,
			Points: pb.NewPointsSelectorFilter(&pb.Filter{Must: []*pb.Condition{is("kind", ref.Kind), is("ref", ref.Ref)}}),
		})
	})
	if errors.Is(err, errNotFound) {
		return nil
	}
	return x.heal(err)
}

// Sources scrolls the source points, sorted by kind then reference.
func (x *Index) Sources(ctx context.Context) ([]ports.KnowledgeSource, error) {
	var out []ports.KnowledgeSource
	var offset *pb.PointId
	for {
		limit := uint32(scrollPage)
		in := &pb.ScrollPoints{
			CollectionName: x.collection, Filter: &pb.Filter{Must: []*pb.Condition{is("type", typeSource)}},
			Limit: &limit, Offset: offset, WithPayload: pb.NewWithPayload(true), WithVectors: pb.NewWithVectors(false),
		}
		page, err := invoke(ctx, x, "points.scroll", func(c context.Context) (*pb.ScrollResponse, error) {
			return x.points.Scroll(c, in)
		})
		if errors.Is(err, errNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		for _, p := range page.GetResult() {
			v := p.GetPayload()
			out = append(out, ports.KnowledgeSource{
				KnowledgeRef: ports.KnowledgeRef{Kind: v["kind"].GetStringValue(), Ref: v["ref"].GetStringValue()},
				Fingerprint:  v["fingerprint"].GetStringValue(), Chunks: int(v["chunks"].GetIntegerValue()),
				IndexedAt: time.Unix(0, v["indexed_at"].GetIntegerValue()).UTC(),
			})
		}
		if page.GetNextPageOffset() == nil || len(page.GetResult()) == 0 {
			break
		}
		offset = page.GetNextPageOffset()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Ref < out[j].Ref
	})
	return out, nil
}
