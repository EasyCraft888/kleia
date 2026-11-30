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
func New(options Options) (*Index, error) {
	target, transport, err := dialTarget(options.URL)
	if err != nil {
		return nil, err
	}
	if options.APIKey != "" && (!options.APIKey.Valid() || options.Secrets == nil) {
		return nil, fmt.Errorf("qdrant: the key reference %q needs a keychain: %w", options.APIKey, errcode.New(errcode.SettingsInvalid))
	}
	collection := options.Collection
	if collection == "" {
		collection = DefaultCollection
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	conn, err := grpc.NewClient(target, dialOptions(transport, options.DialOptions)...)
	if err != nil {
		return nil, fmt.Errorf("qdrant: server address: %w",
			errcode.Wrap(errcode.SettingsInvalidURL, fmt.Errorf("%w: %w", ports.ErrKnowledgeStoreUnreachable, err)))
	}
	return &Index{
		conn: conn, server: pb.NewQdrantClient(conn), collections: pb.NewCollectionsClient(conn), points: pb.NewPointsClient(conn),
		collection: collection, apiKey: options.APIKey, secrets: options.Secrets, now: now,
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
func dialOptions(transport credentials.TransportCredentials, extra []grpc.DialOption) []grpc.DialOption {
	return append([]grpc.DialOption{
		grpc.WithTransportCredentials(transport),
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
	parsed, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return "", nil, fmt.Errorf("qdrant: server address: %w",
			errcode.Wrap(errcode.SettingsInvalidURL, fmt.Errorf("%w: invalid address", ports.ErrKnowledgeStoreUnreachable)))
	}
	port := parsed.Port()
	if port == "" {
		port = DefaultPort
	}
	transport := insecure.NewCredentials()
	if parsed.Scheme == "https" {
		transport = credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}) // nil RootCAs: the system's roots
	}
	// passthrough: the address is dialled as given, the way an HTTP
	// client would, rather than resolved once by gRPC.
	return "passthrough:///" + net.JoinHostPort(parsed.Hostname(), port), transport, nil
}

// Close closes the connection to the server. A call after Close fails.
func (index *Index) Close() error {
	if err := index.conn.Close(); err != nil {
		return fmt.Errorf("qdrant: close: %w", err)
	}
	return nil
}

// pointID is the id of a point: a UUID derived from what the point is, so
// that writing a source again overwrites the same points. Its first ten
// bytes hash (type, kind, ref), its last six are ordinal: the chunks of a
// source sort by position, so that the server ranks equal scores in the
// chunks' order, as the SQLite index's rowids do.
func pointID(pointType, kind, ref string, ordinal int) string {
	digest := sha256.New()
	for _, part := range []string{pointType, kind, ref} {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(part)))
		_, _ = digest.Write(length[:])
		_, _ = digest.Write([]byte(part))
	}
	var identifier [16]byte
	copy(identifier[:10], digest.Sum(nil))
	var position [8]byte
	binary.BigEndian.PutUint64(position[:], uint64(ordinal)) //nolint:gosec // ordinal is a chunk position, never negative
	copy(identifier[10:], position[2:])
	identifier[6] = identifier[6]&0x0f | 0x80 // version 8: custom (RFC 9562)
	identifier[8] = identifier[8]&0x3f | 0x80 // variant RFC 9562
	encoded := hex.EncodeToString(identifier[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:]
}

var metaID = pointID(typeMeta, "", "", 0)

// matchKeyword matches a keyword field on one value.
func matchKeyword(key, value string) *pb.Condition { return pb.NewMatchKeyword(key, value) }

func (index *Index) cachedModel() (ports.EmbeddingModel, bool) {
	index.mu.Lock()
	defer index.mu.Unlock()
	if index.model == nil {
		return ports.EmbeddingModel{}, false
	}
	return *index.model, true
}

func (index *Index) remember(model ports.EmbeddingModel) {
	index.mu.Lock()
	defer index.mu.Unlock()
	index.model = &model
}

// Model reads the model of the meta point, zero when there is none.
func (index *Index) Model(ctx context.Context) (ports.EmbeddingModel, error) {
	response, err := invoke(ctx, index, "points.get", func(callCtx context.Context) (*pb.GetResponse, error) {
		return index.points.Get(callCtx, &pb.GetPoints{
			CollectionName: index.collection, Ids: []*pb.PointId{pb.NewID(metaID)}, WithPayload: pb.NewWithPayload(true),
		})
	})
	if errors.Is(err, errNotFound) || (err == nil && len(response.GetResult()) == 0) {
		index.remember(ports.EmbeddingModel{})
		return ports.EmbeddingModel{}, nil
	}
	if err != nil {
		return ports.EmbeddingModel{}, err
	}
	payload := response.GetResult()[0].GetPayload()
	model := ports.EmbeddingModel{ID: payload["model"].GetStringValue(), Dimensions: int(payload["dimensions"].GetIntegerValue())}
	index.remember(model)
	return model, nil
}

// SetModel keeps the collection for the same model; for another, it
// recreates the collection at the model's size and records the model.
func (index *Index) SetModel(ctx context.Context, model ports.EmbeddingModel) (bool, error) {
	if model.ID == "" || model.Dimensions <= 0 {
		return false, fmt.Errorf("qdrant: knowledge model %+v: %w", model, ports.ErrKnowledgeModelMismatch)
	}
	if err := index.checkVersion(ctx); err != nil {
		return false, err
	}
	current, err := index.Model(ctx)
	if err != nil {
		return false, err
	}
	if current == model {
		return false, nil
	}
	if current == (ports.EmbeddingModel{}) {
		// No model recorded: the collection, if any, may not be Kleia's.
		if err := index.checkOwned(ctx); err != nil {
			return false, err
		}
	}
	if _, err := invoke(ctx, index, "collections.delete", func(callCtx context.Context) (*pb.CollectionOperationResponse, error) {
		return index.collections.Delete(callCtx, &pb.DeleteCollection{CollectionName: index.collection})
	}); err != nil && !errors.Is(err, errNotFound) {
		return false, err
	}
	index.remember(ports.EmbeddingModel{})
	if err := index.create(ctx, model); err != nil {
		return false, err
	}
	meta := &pb.PointStruct{Id: pb.NewID(metaID), Vectors: noVector(), Payload: map[string]*pb.Value{
		"type": pb.NewValueString(typeMeta), "model": pb.NewValueString(model.ID), "dimensions": pb.NewValueInt(int64(model.Dimensions)),
	}}
	if err := index.upsert(ctx, []*pb.PointStruct{meta}); err != nil {
		return false, err
	}
	index.remember(model)
	return true, nil
}

// create creates the collection at the model's size, with its payload
// indexes.
func (index *Index) create(ctx context.Context, model ports.EmbeddingModel) error {
	_, err := invoke(ctx, index, "collections.create", func(callCtx context.Context) (*pb.CollectionOperationResponse, error) {
		return index.collections.Create(callCtx, &pb.CreateCollection{
			CollectionName: index.collection,
			VectorsConfig: pb.NewVectorsConfigMap(map[string]*pb.VectorParams{
				denseVector: {Size: uint64(model.Dimensions), Distance: pb.Distance_Cosine}, //nolint:gosec // Dimensions > 0, checked by SetModel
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
		_, err := invoke(ctx, index, "collections.index", func(callCtx context.Context) (*pb.PointsOperationResponse, error) {
			return index.points.CreateFieldIndex(callCtx, &pb.CreateFieldIndexCollection{
				CollectionName: index.collection, Wait: &wait, FieldName: field.name, FieldType: field.schema.Enum(),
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
func (index *Index) checkVersion(ctx context.Context) error {
	index.mu.Lock()
	checked := index.checked
	index.mu.Unlock()
	if checked {
		return nil
	}
	reply, err := invoke(ctx, index, "server.version", func(callCtx context.Context) (*pb.HealthCheckReply, error) {
		return index.server.HealthCheck(callCtx, &pb.HealthCheckRequest{})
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
	index.mu.Lock()
	index.checked = true
	index.mu.Unlock()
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
	if i := strings.IndexFunc(minor, func(character rune) bool { return character < '0' || character > '9' }); i >= 0 {
		minor = minor[:i]
	}
	majorVersion, err1 := strconv.Atoi(parts[0])
	minorVersion, err2 := strconv.Atoi(minor)
	if err1 != nil || err2 != nil {
		return false
	}
	return majorVersion > minimum[0] || (majorVersion == minimum[0] && minorVersion >= minimum[1])
}

// Check tests the server for the connection test of the settings (E38-12),
// reading only: its version, the key, and that the collection, if it
// exists, is Kleia's. It never creates nor deletes anything. Absent or of
// Kleia's shape is nil; a collection of another tool is
// knowledge.store_foreign_collection, a refused key store_unauthorized, an
// older server store_rejected, a server down store_unreachable. A failure
// writes one warning to the log, its code only.
func (index *Index) Check(ctx context.Context) error {
	ctx = context.WithValue(ctx, quiet{}, true)
	index.mu.Lock()
	index.checked = false // the server may have changed since the last read
	index.mu.Unlock()
	err := index.checkVersion(ctx)
	if err == nil {
		err = index.checkOwned(ctx)
	}
	if err != nil && ctx.Err() == nil {
		slog.Warn("qdrant: connection test failed", "kind", providerID, "code", codeOf(err))
	}
	return err
}

// checkOwned fails unless the collection is absent, empty or of Kleia's
// shape (the dense vector "dense" and the sparse vector "bm25" only): a
// collection of the user's is never deleted.
func (index *Index) checkOwned(ctx context.Context) error {
	response, err := invoke(ctx, index, "collections.get", func(callCtx context.Context) (*pb.GetCollectionInfoResponse, error) {
		return index.collections.Get(callCtx, &pb.GetCollectionInfoRequest{CollectionName: index.collection})
	})
	info := response.GetResult()
	switch {
	case errors.Is(err, errNotFound):
		return nil
	case err != nil:
		return err
	case info.PointsCount != nil && info.GetPointsCount() == 0:
		return nil
	}
	parameters := info.GetConfig().GetParams()
	vectors := parameters.GetVectorsConfig().GetParamsMap().GetMap() // nil for one unnamed vector
	sparse := parameters.GetSparseVectorsConfig().GetMap()
	if len(vectors) == 1 && vectors[denseVector] != nil && len(sparse) == 1 && sparse[sparseName] != nil {
		return nil
	}
	return fmt.Errorf("qdrant: the collection is not Kleia's: %w",
		errcode.New(errcode.KnowledgeStoreForeignCollection, "collection", index.collection))
}

func (index *Index) currentModel(ctx context.Context) (ports.EmbeddingModel, error) {
	if model, ok := index.cachedModel(); ok {
		return model, nil
	}
	return index.Model(ctx)
}

// upsert writes points. A collection gone since the model was read has no
// model any more: the vectors are refused, as before any SetModel.
func (index *Index) upsert(ctx context.Context, points []*pb.PointStruct) error {
	wait := true
	_, err := invoke(ctx, index, "points.upsert", func(callCtx context.Context) (*pb.PointsOperationResponse, error) {
		return index.points.Upsert(callCtx, &pb.UpsertPoints{CollectionName: index.collection, Wait: &wait, Points: points})
	})
	if errors.Is(err, errNotFound) {
		index.remember(ports.EmbeddingModel{})
		return fmt.Errorf("qdrant: the collection is gone: %w", ports.ErrKnowledgeModelMismatch)
	}
	return index.heal(err)
}

// Upsert replaces the points of a source: its chunks first, then its source
// point, whose fingerprint thus says the chunks are all written.
func (index *Index) Upsert(ctx context.Context, source ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	if !ports.KnownKnowledgeKind(source.Kind) {
		return fmt.Errorf("qdrant: knowledge source of kind %q: %w", source.Kind, ports.ErrKnowledgeUnknownKind)
	}
	model, err := index.currentModel(ctx)
	if err != nil {
		return err
	}
	if model.Dimensions == 0 {
		return fmt.Errorf("qdrant: no model set: %w", ports.ErrKnowledgeModelMismatch)
	}
	for i, chunk := range chunks {
		if len(chunk.Vector) != model.Dimensions {
			return fmt.Errorf("qdrant: chunk %d has %d values, the model %s has %d: %w",
				i, len(chunk.Vector), model.ID, model.Dimensions, ports.ErrKnowledgeModelMismatch)
		}
	}
	if err := index.Forget(ctx, source.KnowledgeRef); err != nil {
		return err
	}
	points := make([]*pb.PointStruct, 0, len(chunks))
	for i, chunk := range chunks {
		points = append(points, &pb.PointStruct{
			Id: pb.NewID(pointID(typeChunk, source.Kind, source.Ref, i)), Vectors: chunkVectors(chunk), Payload: chunkPayload(source, i, chunk),
		})
	}
	for start := 0; start < len(points); start += pointsBatch {
		if err := index.upsert(ctx, points[start:min(start+pointsBatch, len(points))]); err != nil {
			return err
		}
	}
	sourcePoint := &pb.PointStruct{Id: pb.NewID(pointID(typeSource, source.Kind, source.Ref, 0)), Vectors: noVector(), Payload: map[string]*pb.Value{
		"type": pb.NewValueString(typeSource), "kind": pb.NewValueString(source.Kind), "ref": pb.NewValueString(source.Ref),
		"fingerprint": pb.NewValueString(source.Fingerprint), "indexed_at": pb.NewValueInt(index.now().UnixNano()),
		"chunks": pb.NewValueInt(int64(len(chunks))),
	}}
	return index.upsert(ctx, []*pb.PointStruct{sourcePoint})
}

// chunkVectors are the dense and sparse vectors of a chunk, in the fields
// every Qdrant since 1.10 reads.
//
//nolint:staticcheck // data and indices are deprecated by newer servers, which still read them; the dense/sparse oneof is unknown to a 1.10 one
func chunkVectors(chunk ports.KnowledgeChunk) *pb.Vectors {
	vectors := map[string]*pb.Vector{denseVector: {Data: chunk.Vector}}
	if sparse := bm25Vector(chunk.Text); len(sparse.Indices) > 0 {
		vectors[sparseName] = &pb.Vector{Data: sparse.Values, Indices: &pb.SparseIndices{Data: sparse.Indices}}
	}
	return pb.NewVectorsMap(vectors)
}

// chunkPayload is the payload of a chunk: its source, its position, its
// text and the metadata it has.
func chunkPayload(source ports.KnowledgeSource, ordinal int, chunk ports.KnowledgeChunk) map[string]*pb.Value {
	payload := map[string]*pb.Value{
		"type": pb.NewValueString(typeChunk), "kind": pb.NewValueString(source.Kind), "ref": pb.NewValueString(source.Ref),
		"ord": pb.NewValueInt(int64(ordinal)), "text": pb.NewValueString(chunk.Text),
	}
	for field, value := range map[string]string{
		"account": chunk.Meta.Account, "sender": chunk.Meta.Sender, "sender_domain": chunk.Meta.SenderDomain, "project": chunk.Meta.Project,
		"chapter": chunk.Meta.Chapter, // shown with the passage, never a filter (ADR 0067)
	} {
		if value != "" {
			payload[field] = pb.NewValueString(value)
		}
	}
	if len(chunk.Meta.Folders) > 0 {
		// An array: a match on it is a match on any of its values.
		folders := make([]*pb.Value, 0, len(chunk.Meta.Folders))
		for _, folder := range chunk.Meta.Folders {
			folders = append(folders, pb.NewValueString(folder))
		}
		payload["folder"] = pb.NewValueFromList(folders...)
	}
	if !chunk.Meta.Date.IsZero() {
		payload["date"] = pb.NewValueInt(chunk.Meta.Date.Unix())
	}
	if chunk.Meta.Page > 0 {
		payload["page"] = pb.NewValueInt(int64(chunk.Meta.Page)) // shown with the passage, not indexed: never a filter (ADR 0066)
	}
	return payload
}

// Forget deletes every point of a source, its source point and its chunks.
func (index *Index) Forget(ctx context.Context, ref ports.KnowledgeRef) error {
	wait := true
	_, err := invoke(ctx, index, "points.delete", func(callCtx context.Context) (*pb.PointsOperationResponse, error) {
		return index.points.Delete(callCtx, &pb.DeletePoints{
			CollectionName: index.collection, Wait: &wait,
			Points: pb.NewPointsSelectorFilter(&pb.Filter{Must: []*pb.Condition{matchKeyword("kind", ref.Kind), matchKeyword("ref", ref.Ref)}}),
		})
	})
	if errors.Is(err, errNotFound) {
		return nil
	}
	return index.heal(err)
}

// Sources scrolls the source points, sorted by kind then reference.
func (index *Index) Sources(ctx context.Context) ([]ports.KnowledgeSource, error) {
	var out []ports.KnowledgeSource
	var offset *pb.PointId
	for {
		limit := uint32(scrollPage)
		scroll := &pb.ScrollPoints{
			CollectionName: index.collection, Filter: &pb.Filter{Must: []*pb.Condition{matchKeyword("type", typeSource)}},
			Limit: &limit, Offset: offset, WithPayload: pb.NewWithPayload(true), WithVectors: pb.NewWithVectors(false),
		}
		page, err := invoke(ctx, index, "points.scroll", func(callCtx context.Context) (*pb.ScrollResponse, error) {
			return index.points.Scroll(callCtx, scroll)
		})
		if errors.Is(err, errNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		for _, point := range page.GetResult() {
			payload := point.GetPayload()
			out = append(out, ports.KnowledgeSource{
				KnowledgeRef: ports.KnowledgeRef{Kind: payload["kind"].GetStringValue(), Ref: payload["ref"].GetStringValue()},
				Fingerprint:  payload["fingerprint"].GetStringValue(), Chunks: int(payload["chunks"].GetIntegerValue()),
				IndexedAt: time.Unix(0, payload["indexed_at"].GetIntegerValue()).UTC(),
			})
		}
		if page.GetNextPageOffset() == nil || len(page.GetResult()) == 0 {
			break
		}
		offset = page.GetNextPageOffset()
	}
	sort.Slice(out, func(i, other int) bool {
		if out[i].Kind != out[other].Kind {
			return out[i].Kind < out[other].Kind
		}
		return out[i].Ref < out[other].Ref
	})
	return out, nil
}
