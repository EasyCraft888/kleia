package qdrant

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/easycraft/kleia/internal/adapters/qdrant/qdranttest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type secrets map[ports.SecretRef]string

func (values secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	secret, ok := values[ref]
	if !ok {
		return "", ports.ErrSecretNotFound
	}
	return secret, nil
}

type failingSecrets struct{}

func (failingSecrets) Get(context.Context, ports.SecretRef) (string, error) {
	return "", errors.New("keychain locked")
}

const keyRef = ports.SecretRef("provider/qdrant")

// Full names of the calls the index makes.
const (
	healthCheck      = "/qdrant.Qdrant/HealthCheck"
	collectionGet    = "/qdrant.Collections/Get"
	collectionCreate = "/qdrant.Collections/Create"
	collectionDelete = "/qdrant.Collections/Delete"
	pointsGet        = "/qdrant.Points/Get"
	pointsUpsert     = "/qdrant.Points/Upsert"
	pointsDelete     = "/qdrant.Points/Delete"
	pointsScroll     = "/qdrant.Points/Scroll"
	pointsQuery      = "/qdrant.Points/Query"
	fieldIndex       = "/qdrant.Points/CreateFieldIndex"
)

// call is a call the server received.
type call struct {
	method, key string
	request     proto.Message
}

// server is a stub Qdrant answering with handle; it records every call.
type server struct {
	*qdranttest.Server
	mu    sync.Mutex
	calls []call
}

func newServer(t *testing.T, handle qdranttest.Handler) *server {
	t.Helper()
	stub := &server{}
	stub.Server = qdranttest.Stub(func(ctx context.Context, method string, request proto.Message) (proto.Message, error) {
		stub.mu.Lock()
		stub.calls = append(stub.calls, call{method: method, key: qdranttest.APIKey(ctx), request: request})
		stub.mu.Unlock()
		if handle == nil {
			return nil, nil
		}
		return handle(ctx, method, request)
	})
	t.Cleanup(func() { _ = stub.Close() })
	return stub
}

// sent is what the server received, as text.
func (stub *server) sent() string {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	var sent strings.Builder
	for _, call := range stub.calls {
		raw, _ := protojson.Marshal(call.request)
		sent.WriteString(call.key + " " + call.method + " " + string(raw) + "\n")
	}
	return sent.String()
}

func (stub *server) methods() []string {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	var out []string
	for _, call := range stub.calls {
		out = append(out, call.method)
	}
	return out
}

func (stub *server) index(t *testing.T, keys ports.Secrets) *Index {
	t.Helper()
	options := Options{URL: qdranttest.URL, DialOptions: stub.DialOptions()}
	if keys != nil {
		options.APIKey, options.Secrets = keyRef, keys
	}
	index, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = index.Close() })
	return index
}

// fail answers every call with code.
func fail(code codes.Code) qdranttest.Handler {
	return func(context.Context, string, proto.Message) (proto.Message, error) {
		return nil, status.Error(code, "refused: confidential budget")
	}
}

// version answers the health check with wanted and every other call with
// rest.
func version(wanted string, rest qdranttest.Handler) qdranttest.Handler {
	return func(ctx context.Context, method string, request proto.Message) (proto.Message, error) {
		if method == healthCheck {
			return &pb.HealthCheckReply{Title: "qdrant", Version: wanted}, nil
		}
		return rest(ctx, method, request)
	}
}

// captureLog sends slog's default logger to a buffer for the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func wantCode(t *testing.T, err error, code errcode.Code, sentinel error) {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok || coded.Code != code {
		t.Fatalf("error %v, want %s", err, code)
	}
	if sentinel != nil && !errors.Is(err, sentinel) {
		t.Fatalf("error %v does not wrap %v", err, sentinel)
	}
}

func isCode(err error, code errcode.Code) bool {
	coded, ok := errcode.As(err)
	return ok && coded.Code == code
}

func TestBM25VectorFoldsWordsAsUnicode61(t *testing.T) {
	accented := bm25Vector("Comité des FÊTES")
	plain := bm25Vector("comite des fetes")
	if !slices.Equal(accented.Indices, plain.Indices) || !slices.Equal(accented.Values, plain.Values) {
		t.Fatalf("case and accents change the vector: %+v vs %+v", accented, plain)
	}
	if got := bm25Vector(`"budget" AND finance:* -travel (`); len(got.Indices) != 4 {
		t.Fatalf("syntax kept as words: %+v", got)
	}
	if got := bm25Vector("*** ( ) :"); len(got.Indices) != 0 || got.Indices == nil {
		t.Fatalf("no word, want an empty vector: %+v", got)
	}
}

func TestBM25VectorCountsTermsUnderFNV1aIndices(t *testing.T) {
	vector := bm25Vector("a b A")
	// FNV-1a 32-bit: "a" = 0xe40c292c, "b" = 0xe70c2de5.
	want := sparseVector{Indices: []uint32{0xe40c292c, 0xe70c2de5}, Values: []float32{2, 1}}
	if !slices.Equal(vector.Indices, want.Indices) || !slices.Equal(vector.Values, want.Values) {
		t.Fatalf("vector %+v, want %+v", vector, want)
	}
	if !slices.IsSorted(bm25Vector("zeta alpha mu beta 42").Indices) {
		t.Fatal("indices not ascending")
	}
}

func TestPointIDsAreDeterministicUUIDs(t *testing.T) {
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-8[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	ids := map[string]bool{}
	for _, id := range []string{
		pointID(typeChunk, "file", "/a", 0), pointID(typeChunk, "file", "/a", 1), pointID(typeChunk, "file", "/b", 0),
		pointID(typeSource, "file", "/a", 0), pointID(typeChunk, "note", "/a", 0), pointID(typeChunk, "file/", "a", 0), metaID,
	} {
		if !uuid.MatchString(id) {
			t.Fatalf("%s is not a UUID", id)
		}
		ids[id] = true
	}
	if len(ids) != 7 {
		t.Fatalf("ids collide: %v", ids)
	}
	if first, second := pointID(typeChunk, "file", "/a", 3), pointID(typeChunk, "file", "/a", 3); first != second {
		t.Fatal("id not deterministic")
	}
	if pointID(typeChunk, "file", "/a", 2) > pointID(typeChunk, "file", "/a", 10) {
		t.Fatal("the chunks of a source do not sort by position")
	}
}

func TestSearchLimitsAreTheSQLiteOnes(t *testing.T) {
	for _, testCase := range []struct{ asked, limit, candidates int }{{0, 8, 32}, {-1, 8, 32}, {3, 3, 20}, {10, 10, 40}, {100, 50, 200}} {
		if limit, candidates := searchLimits(testCase.asked); limit != testCase.limit || candidates != testCase.candidates {
			t.Fatalf("limits(%d) = %d, %d; want %d, %d", testCase.asked, limit, candidates, testCase.limit, testCase.candidates)
		}
	}
}

// fusesByRRF tells whether a query fuses its prefetches by RRF.
func fusesByRRF(query *pb.QueryPoints) bool {
	fusion, ok := query.GetQuery().GetVariant().(*pb.Query_Fusion)
	return ok && fusion.Fusion == pb.Fusion_RRF
}

func TestSearchQueryShape(t *testing.T) {
	vector := []float32{1, 0}
	hybrid := searchQuery("kleia", ports.KnowledgeQuery{Text: "budget", Vector: vector}, 3, 20)
	if !fusesByRRF(hybrid) || len(hybrid.GetPrefetch()) != 2 ||
		hybrid.GetPrefetch()[0].GetUsing() != denseVector || hybrid.GetPrefetch()[1].GetUsing() != sparseName ||
		hybrid.GetPrefetch()[0].GetLimit() != 20 || hybrid.GetLimit() != 3 || hybrid.GetCollectionName() != "kleia" {
		t.Fatalf("hybrid query %v", hybrid)
	}
	if raw, _ := protojson.Marshal(hybrid); strings.Contains(string(raw), "budget") {
		t.Fatalf("the words are sent: %s", raw)
	}
	if got := hybrid.GetWithPayload().GetInclude().GetFields(); !slices.Equal(got, hitFields) {
		t.Fatalf("payload fields %v", got)
	}
	dense := searchQuery("kleia", ports.KnowledgeQuery{Vector: vector}, 3, 20)
	if dense.GetUsing() != denseVector || dense.GetPrefetch() != nil || dense.GetLimit() != 3 ||
		!slices.Equal(dense.GetQuery().GetNearest().GetDense().GetData(), vector) {
		t.Fatalf("dense query %v", dense)
	}
	sparse := searchQuery("kleia", ports.KnowledgeQuery{Text: "budget"}, 3, 20)
	if sparse.GetUsing() != sparseName || sparse.GetPrefetch() != nil || len(sparse.GetQuery().GetNearest().GetSparse().GetIndices()) != 1 {
		t.Fatalf("sparse query %v", sparse)
	}
	if searchQuery("kleia", ports.KnowledgeQuery{Text: "***"}, 3, 20) != nil {
		t.Fatal("a query with no word and no vector sends something")
	}
}

// TestFilterTranslation: a knowledge filter becomes Qdrant's filter one
// condition for one, set on each prefetch.
func TestFilterTranslation(t *testing.T) {
	since := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	from, to := time.Unix(100, 0), time.Unix(200, 0)
	filter := ports.KnowledgeFilter{From: from, To: to, Clauses: []ports.KnowledgeClause{
		{Kind: ports.KnowledgeEmail, Refs: []string{"work"}, ExceptRefs: []string{"spam"}, Since: since, Meta: []ports.KnowledgeMatch{
			{Field: ports.KnowledgeFieldFolder, Values: []string{"INBOX"}},
			{Field: ports.KnowledgeFieldSender, Values: []string{"a@b.c"}, Not: true},
			{Field: "unknown", Values: []string{"x"}},
		}},
		{Kind: ports.KnowledgeNote},
	}}
	want := &pb.Filter{Must: []*pb.Condition{
		pb.NewMatchKeyword("type", "chunk"),
		pb.NewFilterAsCondition(&pb.Filter{Should: []*pb.Condition{
			pb.NewFilterAsCondition(&pb.Filter{
				Must: []*pb.Condition{
					pb.NewMatchKeyword("kind", ports.KnowledgeEmail), pb.NewMatchKeywords("ref", "work"),
					pb.NewMatchKeywords("folder", "INBOX"), pb.NewHasID(),
					pb.NewRange("date", &pb.Range{Gte: pointerTo(float64(since.Unix() + 1))}),
				},
				MustNot: []*pb.Condition{pb.NewMatchKeywords("ref", "spam"), pb.NewMatchKeywords("sender", "a@b.c")},
			}),
			pb.NewFilterAsCondition(&pb.Filter{Must: []*pb.Condition{pb.NewMatchKeyword("kind", ports.KnowledgeNote)}}),
		}}),
		pb.NewRange("date", &pb.Range{Gte: pointerTo(100.0), Lte: pointerTo(200.0)}),
	}}
	if got := searchFilter(filter); !proto.Equal(got, want) {
		t.Fatalf("filter\n%v\nwant\n%v", got, want)
	}
	none := searchFilter(ports.KnowledgeFilter{})
	if !proto.Equal(none, &pb.Filter{Must: []*pb.Condition{pb.NewMatchKeyword("type", "chunk"), pb.NewHasID()}}) {
		t.Fatalf("a filter with no clause %v, want one no point meets", none)
	}
	query := searchQuery("kleia", ports.KnowledgeQuery{Text: "hotel", Vector: []float32{1}, Filter: &filter}, 3, 20)
	for _, stage := range query.GetPrefetch() {
		if !proto.Equal(stage.GetFilter(), want) {
			t.Fatalf("prefetch %v without the filter", stage)
		}
	}
	if query.Filter != nil {
		t.Fatal("the filter is set after the fusion instead of on each prefetch")
	}
}

func TestNewChecksTheOptions(t *testing.T) {
	for _, candidate := range []string{"", "qdrant:6334", "ftp://host", "http://", "http://h/?a=b", "http://h/path", "http://u:p@h", "http://h/#f"} {
		if _, err := New(Options{URL: candidate}); !isCode(err, errcode.SettingsInvalidURL) || !errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
			t.Fatalf("URL %q: %v", candidate, err)
		}
		if err := CheckAddress(candidate); !isCode(err, errcode.SettingsInvalidURL) {
			t.Fatalf("CheckAddress %q: %v", candidate, err)
		}
	}
	if _, err := New(Options{URL: "http://h", APIKey: keyRef}); err == nil {
		t.Fatal("a key reference without a keychain accepted")
	}
	if _, err := New(Options{URL: "http://h", APIKey: "Not a ref", Secrets: secrets{}}); err == nil {
		t.Fatal("an invalid key reference accepted")
	}
	if err := CheckAddress("https://qdrant.example.com:6334/"); err != nil {
		t.Fatalf("CheckAddress: %v", err)
	}
	index, err := New(Options{URL: "http://h:6333/"})
	if err != nil || index.collection != DefaultCollection || index.now == nil {
		t.Fatalf("defaults %+v, %v", index, err)
	}
	_ = index.Close()
	for _, testCase := range []struct{ url, target, security string }{
		{"http://h", "passthrough:///h:6334", "insecure"},
		{"https://qdrant.example.com:443/", "passthrough:///qdrant.example.com:443", "tls"},
		{"http://[::1]:7000", "passthrough:///[::1]:7000", "insecure"},
	} {
		target, transport, err := dialTarget(testCase.url)
		if err != nil || target != testCase.target || transport.Info().SecurityProtocol != testCase.security {
			t.Fatalf("%s: %s, %v, %v", testCase.url, target, transport.Info(), err)
		}
	}
}

func TestConnectionReconnectsFastAndPingsUnderCalls(t *testing.T) {
	backoff := reconnect.Backoff
	if backoff.BaseDelay != time.Second || backoff.Multiplier != 1.6 || backoff.Jitter != 0.2 || backoff.MaxDelay != 5*time.Second ||
		reconnect.MinConnectTimeout != 10*time.Second {
		t.Fatalf("reconnect %+v", reconnect)
	}
	if liveness.Time != 30*time.Second || liveness.Timeout != 10*time.Second || liveness.PermitWithoutStream {
		t.Fatalf("liveness %+v", liveness)
	}
	extra := grpc.WithUserAgent("test")
	options := dialOptions(insecure.NewCredentials(), []grpc.DialOption{extra})
	if len(options) != 5 || options[4] != extra {
		t.Fatalf("the caller's options do not come last: %d options", len(options))
	}
}

func TestSearchCutByTheClosingConnectionIsQuiet(t *testing.T) {
	log := captureLog(t)
	arrived := make(chan struct{})
	stub := newServer(t, func(ctx context.Context, method string, _ proto.Message) (proto.Message, error) {
		if method != pointsQuery {
			return nil, nil
		}
		close(arrived)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	index := stub.index(t, nil)
	go func() {
		<-arrived
		_ = index.Close()
	}()
	_, err := index.Search(context.Background(), ports.KnowledgeQuery{Text: "budget"})
	wantCode(t, err, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
	if strings.Contains(log.String(), "level=WARN") {
		t.Fatalf("a call cut by Close is logged as a warning: %q", log.String())
	}
}

func TestStatusCodesMapToErrorCodes(t *testing.T) {
	for _, testCase := range []struct {
		code     codes.Code
		want     errcode.Code
		sentinel error
	}{
		{codes.Unauthenticated, errcode.KnowledgeStoreUnauthorized, ports.ErrKnowledgeStoreUnauthorized},
		{codes.PermissionDenied, errcode.KnowledgeStoreUnauthorized, ports.ErrKnowledgeStoreUnauthorized},
		{codes.InvalidArgument, errcode.KnowledgeStoreRejected, nil},
		{codes.FailedPrecondition, errcode.KnowledgeStoreRejected, nil},
		{codes.Unavailable, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{codes.DeadlineExceeded, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{codes.Internal, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{codes.Unknown, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{codes.Canceled, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
	} {
		err := fromStatus(status.Error(testCase.code, "confidential"))
		wantCode(t, err, testCase.want, testCase.sentinel)
		if strings.Contains(err.Error(), "confidential") {
			t.Fatalf("the server's message is kept: %v", err)
		}
	}
	if err := fromStatus(status.Error(codes.NotFound, "gone")); !errors.Is(err, errNotFound) {
		t.Fatalf("not found: %v", err)
	}
	wantCode(t, fromStatus(errors.New("not a status")), errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
}

func TestFailuresMapToCodesAndLogOneWarningWithoutContent(t *testing.T) {
	cases := []struct {
		code     codes.Code
		want     errcode.Code
		sentinel error
	}{
		{codes.Unavailable, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{codes.InvalidArgument, errcode.KnowledgeStoreRejected, nil},
		{codes.Internal, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{codes.Unauthenticated, errcode.KnowledgeStoreUnauthorized, ports.ErrKnowledgeStoreUnauthorized},
		{codes.PermissionDenied, errcode.KnowledgeStoreUnauthorized, ports.ErrKnowledgeStoreUnauthorized},
	}
	for _, testCase := range cases {
		t.Run(testCase.code.String(), func(t *testing.T) {
			log := captureLog(t)
			stub := newServer(t, fail(testCase.code))
			index := stub.index(t, secrets{keyRef: "secret-key"})
			_, err := index.Search(context.Background(), ports.KnowledgeQuery{Text: "confidential budget"})
			wantCode(t, err, testCase.want, testCase.sentinel)
			out := log.String()
			if strings.Count(out, "level=WARN") != 1 || !strings.Contains(out, "endpoint=points.query") || !strings.Contains(out, string(testCase.want)) {
				t.Fatalf("log %q, want one warning naming the endpoint and the code", out)
			}
			if strings.Contains(out, "secret-key") || strings.Contains(out, "confidential") || strings.Contains(out, "budget") {
				t.Fatalf("the log holds the key or the content: %q", out)
			}
		})
	}
}

func TestUnreachableServer(t *testing.T) {
	log := captureLog(t)
	stub := newServer(t, nil)
	index := stub.index(t, secrets{keyRef: "k"})
	_ = stub.Close()
	err := index.Forget(context.Background(), ports.KnowledgeRef{Kind: "file", Ref: "/a"})
	wantCode(t, err, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
	if strings.Count(log.String(), "level=WARN") != 1 {
		t.Fatalf("log %q", log.String())
	}
	// Listing the sources fails the same way: never an empty index.
	sources, err := index.Sources(context.Background())
	wantCode(t, err, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
	if sources != nil {
		t.Fatalf("sources %+v", sources)
	}
}

func TestClosedIndexFails(t *testing.T) {
	stub := newServer(t, nil)
	index := stub.index(t, secrets{keyRef: "k"})
	if err := index.Close(); err != nil {
		t.Fatal(err)
	}
	err := index.Forget(context.Background(), ports.KnowledgeRef{Kind: "file", Ref: "/a"})
	wantCode(t, err, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
	if err := index.Close(); err == nil {
		t.Fatal("a second close succeeds")
	}
}

func TestCancelledCallIsNotAFailureOfTheStore(t *testing.T) {
	log := captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	stub := newServer(t, func(callCtx context.Context, _ string, _ proto.Message) (proto.Message, error) {
		cancel()
		<-callCtx.Done()
		return nil, callCtx.Err()
	})
	index := stub.index(t, secrets{keyRef: "k"})
	err := index.Forget(ctx, ports.KnowledgeRef{Kind: "file", Ref: "/a"})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
		t.Fatalf("error %v, want cancelled", err)
	}
	if log.Len() != 0 {
		t.Fatalf("a cancelled call is logged: %q", log.String())
	}
}

func TestKeyFailures(t *testing.T) {
	stub := newServer(t, nil)
	ref := ports.KnowledgeRef{Kind: "file", Ref: "/a"}
	err := stub.index(t, secrets{}).Forget(context.Background(), ref)
	wantCode(t, err, errcode.SettingsProviderKeyMissing, ports.ErrSecretNotFound)
	if coded, _ := errcode.As(err); coded.Params["id"] != "qdrant" {
		t.Fatalf("params %v", coded.Params)
	}
	if !errors.Is(err, ports.ErrKnowledgeStoreKey) {
		t.Fatalf("a missing key is no failure of the store: %v", err)
	}
	wantCode(t, stub.index(t, secrets{keyRef: ""}).Forget(context.Background(), ref), errcode.SettingsProviderKeyMissing, ports.ErrKnowledgeStoreKey)
	wantCode(t, stub.index(t, failingSecrets{}).Forget(context.Background(), ref), errcode.SettingsKeychainUnavailable, ports.ErrKnowledgeStoreKey)
	if sent := stub.sent(); sent != "" {
		t.Fatalf("requests sent without a key: %v", sent)
	}
	if err := stub.index(t, nil).Forget(context.Background(), ref); err != nil || !strings.HasPrefix(stub.sent(), " "+pointsDelete) {
		t.Fatalf("a server without a key: %v, %v", err, stub.sent())
	}
	if err := stub.index(t, secrets{keyRef: "secret-key"}).Forget(context.Background(), ref); err != nil {
		t.Fatal(err)
	}
	stub.mu.Lock()
	last := stub.calls[len(stub.calls)-1]
	stub.mu.Unlock()
	if last.key != "secret-key" {
		t.Fatalf("the key sent is %q", last.key)
	}
	if raw, _ := protojson.Marshal(last.request); strings.Contains(string(raw), "secret-key") {
		t.Fatalf("the key is in the request: %s", raw)
	}
}

func TestMissingCollectionIsAnEmptyIndex(t *testing.T) {
	stub := newServer(t, fail(codes.NotFound))
	index := stub.index(t, secrets{keyRef: "k"})
	ctx := context.Background()
	if model, err := index.Model(ctx); err != nil || model != (ports.EmbeddingModel{}) {
		t.Fatalf("model %+v, %v", model, err)
	}
	if sources, err := index.Sources(ctx); err != nil || sources != nil {
		t.Fatalf("sources %+v, %v", sources, err)
	}
	if hits, err := index.Search(ctx, ports.KnowledgeQuery{Text: "a"}); err != nil || hits != nil {
		t.Fatalf("hits %+v, %v", hits, err)
	}
	if hits, err := index.Search(ctx, ports.KnowledgeQuery{Vector: []float32{1}}); err != nil || hits != nil {
		t.Fatalf("hits %+v, %v", hits, err)
	}
	if err := index.Forget(ctx, ports.KnowledgeRef{Kind: "file", Ref: "/a"}); err != nil {
		t.Fatal(err)
	}
	if err := index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}}, nil); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("upsert with no model: %v", err)
	}
	if _, err := index.SetModel(ctx, ports.EmbeddingModel{ID: "m"}); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("model without dimensions: %v", err)
	}
	if _, err := index.SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 2}); !isCode(err, errcode.KnowledgeStoreRejected) {
		t.Fatalf("a server that tells no version: %v", err)
	}
	noCollection := newServer(t, version("1.12.0", fail(codes.NotFound)))
	if _, err := noCollection.index(t, secrets{keyRef: "k"}).SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 2}); !errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
		t.Fatalf("a collection that cannot be created: %v", err)
	}
	noPayloadIndex := newServer(t, version("1.12.0", func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
		if method == fieldIndex || method == pointsGet || method == collectionGet {
			return nil, status.Error(codes.NotFound, "gone")
		}
		return nil, nil
	}))
	if _, err := noPayloadIndex.index(t, secrets{keyRef: "k"}).SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 2}); !errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
		t.Fatalf("a payload index that cannot be created: %v", err)
	}
}

func TestCollectionGoneUnderAnUpsert(t *testing.T) {
	stub := newServer(t, func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
		if method == pointsUpsert {
			return nil, status.Error(codes.NotFound, "gone")
		}
		return nil, nil
	})
	index := stub.index(t, secrets{keyRef: "k"})
	index.remember(ports.EmbeddingModel{ID: "m", Dimensions: 1})
	err := index.Upsert(context.Background(), ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}}, []ports.KnowledgeChunk{{Text: "a", Vector: []float32{1}}})
	if !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("error %v, want a model mismatch", err)
	}
	if model, _ := index.cachedModel(); model.Dimensions != 0 {
		t.Fatalf("the model of a gone collection is kept: %+v", model)
	}
}

func TestSearchRefusesAQueryOfAnotherModel(t *testing.T) {
	stub := newServer(t, nil)
	index := stub.index(t, secrets{keyRef: "k"})
	index.remember(ports.EmbeddingModel{ID: "m", Dimensions: 2})
	if _, err := index.Search(context.Background(), ports.KnowledgeQuery{Vector: []float32{1, 2, 3}}); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("error %v", err)
	}
	if sent := stub.sent(); sent != "" {
		t.Fatalf("a query of another model was sent: %v", sent)
	}
	if err := index.Upsert(context.Background(), ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "nope", Ref: "/a"}}, nil); !errors.Is(err, ports.ErrKnowledgeUnknownKind) {
		t.Fatalf("an unknown kind: %v", err)
	}
}

func TestModelIsReadFromTheMetaPoint(t *testing.T) {
	stub := newServer(t, func(_ context.Context, method string, request proto.Message) (proto.Message, error) {
		if method != pointsGet {
			return nil, nil
		}
		if ids := request.(*pb.GetPoints).GetIds(); len(ids) != 1 || ids[0].GetUuid() != metaID {
			return nil, status.Error(codes.InvalidArgument, "ids")
		}
		return &pb.GetResponse{Result: []*pb.RetrievedPoint{{Payload: map[string]*pb.Value{
			"model": pb.NewValueString("m"), "dimensions": pb.NewValueInt(3),
		}}}}, nil
	})
	model, err := stub.index(t, secrets{keyRef: "k"}).Model(context.Background())
	if err != nil || model != (ports.EmbeddingModel{ID: "m", Dimensions: 3}) {
		t.Fatalf("model %+v, %v", model, err)
	}
	empty := newServer(t, nil)
	if model, err := empty.index(t, nil).Model(context.Background()); err != nil || model != (ports.EmbeddingModel{}) {
		t.Fatalf("no meta point: %+v, %v", model, err)
	}
}

func TestSourcesFollowTheScrollPages(t *testing.T) {
	pages := []*pb.ScrollResponse{
		{Result: []*pb.RetrievedPoint{{Id: pb.NewIDNum(1), Payload: map[string]*pb.Value{
			"kind": pb.NewValueString("file"), "ref": pb.NewValueString("/b"), "fingerprint": pb.NewValueString("f"),
			"indexed_at": pb.NewValueInt(5), "chunks": pb.NewValueInt(2),
		}}}, NextPageOffset: pb.NewIDNum(2)},
		{Result: []*pb.RetrievedPoint{{Id: pb.NewIDNum(2), Payload: map[string]*pb.Value{
			"kind": pb.NewValueString("file"), "ref": pb.NewValueString("/a"), "chunks": pb.NewValueInt(1),
		}}}},
	}
	var offsets []*pb.PointId
	stub := newServer(t, func(_ context.Context, _ string, request proto.Message) (proto.Message, error) {
		offsets = append(offsets, request.(*pb.ScrollPoints).GetOffset())
		return pages[min(len(offsets)-1, 1)], nil
	})
	sources, err := stub.index(t, secrets{keyRef: "k"}).Sources(context.Background())
	if err != nil || len(sources) != 2 || sources[0].Ref != "/a" || sources[1].Ref != "/b" || sources[1].Chunks != 2 || sources[1].IndexedAt.UnixNano() != 5 || sources[1].Fingerprint != "f" {
		t.Fatalf("sources %+v, %v", sources, err)
	}
	if len(offsets) != 2 || offsets[0] != nil || offsets[1].GetNum() != 2 {
		t.Fatalf("offsets %v", offsets)
	}
}

func TestVersionIsCheckedOnce(t *testing.T) {
	for _, testCase := range []struct {
		version string
		ok      bool
	}{{"1.10.0", true}, {"v1.12.4-dev", true}, {"2.0.0", true}, {"1.9.7", false}, {"0.11.0", false}, {"", false}, {"1.x", false}, {"one", false}} {
		if atLeast(testCase.version, minVersion) != testCase.ok {
			t.Fatalf("atLeast(%q) = %v", testCase.version, !testCase.ok)
		}
	}
	var mu sync.Mutex
	served := "1.9.0"
	roots := 0
	stub := newServer(t, func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
		mu.Lock()
		defer mu.Unlock()
		switch method {
		case healthCheck:
			roots++
			return &pb.HealthCheckReply{Title: "qdrant", Version: served}, nil
		case pointsGet:
			return &pb.GetResponse{Result: []*pb.RetrievedPoint{{Payload: map[string]*pb.Value{
				"model": pb.NewValueString("m"), "dimensions": pb.NewValueInt(2),
			}}}}, nil
		}
		return nil, nil
	})
	log := captureLog(t)
	index := stub.index(t, secrets{keyRef: "k"})
	model := ports.EmbeddingModel{ID: "m", Dimensions: 2}
	if _, err := index.SetModel(context.Background(), model); !isCode(err, errcode.KnowledgeStoreRejected) {
		t.Fatalf("Qdrant 1.9: %v", err)
	}
	if !strings.Contains(log.String(), "endpoint=server.version") {
		t.Fatalf("an old server is not logged: %q", log.String())
	}
	mu.Lock()
	served = "1.12.0"
	mu.Unlock()
	for range 2 {
		if rebuild, err := index.SetModel(context.Background(), model); err != nil || rebuild {
			t.Fatalf("Qdrant 1.12: %v, %v", rebuild, err)
		}
	}
	if roots != 2 {
		t.Fatalf("the version was read %d times, want once per refusal and once after", roots)
	}
}

// collectionInfo is the answer about a collection of named dense vectors
// and sparse vectors, holding count points (nil: no count).
func collectionInfo(count *uint64, dense map[string]*pb.VectorParams, sparse map[string]*pb.SparseVectorParams) *pb.GetCollectionInfoResponse {
	parameters := &pb.CollectionParams{VectorsConfig: pb.NewVectorsConfigMap(dense)}
	if sparse != nil {
		parameters.SparseVectorsConfig = pb.NewSparseVectorsConfig(sparse)
	}
	return &pb.GetCollectionInfoResponse{Result: &pb.CollectionInfo{PointsCount: count, Config: &pb.CollectionConfig{Params: parameters}}}
}

func TestSetModelNeverDeletesAForeignCollection(t *testing.T) {
	three, zero := uint64(3), uint64(0)
	kleia := collectionInfo(&three, map[string]*pb.VectorParams{"dense": {Size: 4, Distance: pb.Distance_Cosine}},
		map[string]*pb.SparseVectorParams{"bm25": {Modifier: pb.Modifier_Idf.Enum()}})
	unnamed := &pb.GetCollectionInfoResponse{Result: &pb.CollectionInfo{PointsCount: &three, Config: &pb.CollectionConfig{Params: &pb.CollectionParams{
		VectorsConfig: pb.NewVectorsConfig(&pb.VectorParams{Size: 4, Distance: pb.Distance_Cosine}),
	}}}}
	cases := []struct {
		name       string
		collection *pb.GetCollectionInfoResponse
		deleted    bool
	}{
		{"absent", nil, true},
		{"empty", collectionInfo(&zero, map[string]*pb.VectorParams{"image": {Size: 4, Distance: pb.Distance_Dot}}, nil), true},
		{"Kleia's shape", kleia, true},
		{"unnamed vector", unnamed, false},
		{"other names", collectionInfo(&three, map[string]*pb.VectorParams{"dense": {Size: 4}, "image": {Size: 2}},
			map[string]*pb.SparseVectorParams{"bm25": {}}), false},
		{"no count", collectionInfo(nil, map[string]*pb.VectorParams{"image": {Size: 4}}, nil), false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stub := newServer(t, version("1.12.0", func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
				switch {
				case method == collectionGet && testCase.collection != nil:
					return testCase.collection, nil
				case method == collectionGet || method == pointsGet:
					return nil, status.Error(codes.NotFound, "absent")
				}
				return nil, nil
			}))
			rebuild, err := stub.index(t, secrets{keyRef: "k"}).SetModel(context.Background(), ports.EmbeddingModel{ID: "m", Dimensions: 4})
			deleted := slices.Contains(stub.methods(), collectionDelete)
			if testCase.deleted {
				if err != nil || !rebuild || !deleted {
					t.Fatalf("rebuild %v, deleted %v, error %v", rebuild, deleted, err)
				}
				return
			}
			coded, ok := errcode.As(err)
			if !ok || coded.Code != errcode.KnowledgeStoreForeignCollection || coded.Params["collection"] != "kleia" || deleted {
				t.Fatalf("error %v, deleted %v", err, deleted)
			}
		})
	}
}

// TestSetModelCreatesTheCollection: the dense vector by cosine at the
// model's size, the sparse vector weighted by IDF, the payload indexes,
// then the meta point, with no vector.
func TestSetModelCreatesTheCollection(t *testing.T) {
	stub := newServer(t, version("1.12.0", func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
		if method == collectionGet || method == pointsGet {
			return nil, status.Error(codes.NotFound, "absent")
		}
		return nil, nil
	}))
	index := stub.index(t, nil)
	if rebuild, err := index.SetModel(context.Background(), ports.EmbeddingModel{ID: "m", Dimensions: 4}); err != nil || !rebuild {
		t.Fatalf("rebuild %v, %v", rebuild, err)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	var create *pb.CreateCollection
	var indexes []string
	var meta *pb.UpsertPoints
	for _, call := range stub.calls {
		switch sent := call.request.(type) {
		case *pb.CreateCollection:
			create = sent
		case *pb.CreateFieldIndexCollection:
			indexes = append(indexes, sent.GetFieldName()+":"+sent.GetFieldType().String())
		case *pb.UpsertPoints:
			meta = sent
		}
	}
	dense := create.GetVectorsConfig().GetParamsMap().GetMap()["dense"]
	sparse := create.GetSparseVectorsConfig().GetMap()["bm25"]
	if dense.GetSize() != 4 || dense.GetDistance() != pb.Distance_Cosine || sparse.GetModifier() != pb.Modifier_Idf {
		t.Fatalf("collection %v", create)
	}
	if len(indexes) != len(payloadIndexes) || !slices.Contains(indexes, "date:FieldTypeInteger") || !slices.Contains(indexes, "kind:FieldTypeKeyword") {
		t.Fatalf("indexes %v", indexes)
	}
	point := meta.GetPoints()[0]
	if point.GetId().GetUuid() != metaID || len(point.GetVectors().GetVectors().GetVectors()) != 0 || point.GetPayload()["dimensions"].GetIntegerValue() != 4 ||
		!meta.GetWait() {
		t.Fatalf("meta point %v", meta)
	}
}

func TestCheckOnlyReadsAndMapsEachFailure(t *testing.T) {
	three := uint64(3)
	kleia := collectionInfo(&three, map[string]*pb.VectorParams{"dense": {Size: 4}}, map[string]*pb.SparseVectorParams{"bm25": {}})
	foreign := collectionInfo(&three, map[string]*pb.VectorParams{"image": {Size: 4}}, nil)
	cases := []struct {
		name, version string
		collection    *pb.GetCollectionInfoResponse
		status        codes.Code
		code          errcode.Code
	}{
		{"absent collection", "1.12.0", nil, codes.OK, ""},
		{"Kleia's collection", "1.12.0", kleia, codes.OK, ""},
		{"foreign collection", "1.12.0", foreign, codes.OK, errcode.KnowledgeStoreForeignCollection},
		{"old server", "1.9.0", nil, codes.OK, errcode.KnowledgeStoreRejected},
		{"refused key", "1.12.0", nil, codes.Unauthenticated, errcode.KnowledgeStoreUnauthorized},
		{"server error", "1.12.0", nil, codes.Unavailable, errcode.KnowledgeStoreUnreachable},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			log := captureLog(t)
			stub := newServer(t, version(testCase.version, func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
				switch {
				case method != collectionGet:
					t.Errorf("the check called %s", method)
					return nil, nil
				case testCase.status != codes.OK:
					return nil, status.Error(testCase.status, "no")
				case testCase.collection != nil:
					return testCase.collection, nil
				}
				return nil, status.Error(codes.NotFound, "absent")
			}))
			err := stub.index(t, secrets{keyRef: "secret-key"}).Check(context.Background())
			out := log.String()
			if testCase.code == "" {
				if err != nil || out != "" {
					t.Fatalf("error %v, log %q", err, out)
				}
				return
			}
			wantCode(t, err, testCase.code, nil)
			if strings.Count(out, "level=WARN") != 1 || !strings.Contains(out, string(testCase.code)) || !strings.Contains(out, "kind=qdrant") ||
				strings.Contains(out, "secret-key") {
				t.Fatalf("log %q, want one warning with the kind and the code, never the key", out)
			}
		})
	}
	stub := newServer(t, nil)
	_ = stub.Close()
	wantCode(t, stub.index(t, secrets{keyRef: "k"}).Check(context.Background()), errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
}

func TestRejectedRequestDropsTheCachedModel(t *testing.T) {
	stub := newServer(t, fail(codes.InvalidArgument))
	index := stub.index(t, secrets{keyRef: "k"})
	ctx := context.Background()
	model := ports.EmbeddingModel{ID: "m", Dimensions: 1}
	index.remember(model)
	if _, err := index.Search(ctx, ports.KnowledgeQuery{Vector: []float32{1}}); !isCode(err, errcode.KnowledgeStoreRejected) {
		t.Fatalf("search: %v", err)
	}
	if _, ok := index.cachedModel(); ok {
		t.Fatal("a rejected search keeps the cached model")
	}
	index.remember(model)
	source := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}}
	if err := index.Upsert(ctx, source, []ports.KnowledgeChunk{{Text: "a", Vector: []float32{1}}}); !isCode(err, errcode.KnowledgeStoreRejected) {
		t.Fatalf("upsert: %v", err)
	}
	if _, ok := index.cachedModel(); ok {
		t.Fatal("a rejected upsert keeps the cached model")
	}
	downStub := newServer(t, fail(codes.Unavailable))
	downIndex := downStub.index(t, secrets{keyRef: "k"})
	downIndex.remember(model)
	if _, err := downIndex.Search(ctx, ports.KnowledgeQuery{Vector: []float32{1}}); !isCode(err, errcode.KnowledgeStoreUnreachable) {
		t.Fatalf("search: %v", err)
	}
	if got, ok := downIndex.cachedModel(); !ok || got != model {
		t.Fatal("an unreachable server drops the cached model")
	}
}

// answering answers the search with points and every other call with an
// empty response.
func answering(points ...*pb.ScoredPoint) qdranttest.Handler {
	return func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
		if method == pointsQuery {
			return &pb.QueryResponse{Result: points}, nil
		}
		return nil, nil
	}
}

// upserted is the payloads of the chunks the server received.
func (stub *server) upserted() []map[string]*pb.Value {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	var out []map[string]*pb.Value
	for _, call := range stub.calls {
		if upsert, ok := call.request.(*pb.UpsertPoints); ok {
			for _, point := range upsert.GetPoints() {
				if point.GetPayload()["type"].GetStringValue() == typeChunk {
					out = append(out, point.GetPayload())
				}
			}
		}
	}
	return out
}

// TestChunkPointsHoldTheirVectorsAndMetadata: a chunk is written with its
// dense vector, its sparse vector of words, and the metadata it has; its
// page (ADR 0066) and chapter (ADR 0067) are read back with the hit.
func TestChunkPointsHoldTheirVectorsAndMetadata(t *testing.T) {
	date := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	stub := newServer(t, answering(&pb.ScoredPoint{Score: 0.5, Payload: map[string]*pb.Value{
		"kind": pb.NewValueString("file"), "ref": pb.NewValueString("/a.pdf"), "ord": pb.NewValueInt(1), "text": pb.NewValueString("b"),
		"page": pb.NewValueInt(2), "chapter": pb.NewValueString("Arrival"), "date": pb.NewValueInt(date.Unix()),
		"account": pb.NewValueString("work"), "sender": pb.NewValueString("a@b.c"), "project": pb.NewValueString("p"),
	}}))
	index := stub.index(t, secrets{keyRef: "k"})
	index.remember(ports.EmbeddingModel{ID: "m", Dimensions: 1})
	chunks := []ports.KnowledgeChunk{{Text: "a", Vector: []float32{1}}, {Text: "b b", Vector: []float32{0.5}, Meta: ports.KnowledgeMeta{
		Page: 2, Chapter: "Arrival", Date: date, Account: "work", Sender: "a@b.c", SenderDomain: "b.c", Project: "p", Folders: []string{"INBOX", "Work"},
	}}}
	source := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a.pdf"}, Fingerprint: "fp"}
	if err := index.Upsert(context.Background(), source, chunks); err != nil {
		t.Fatal(err)
	}
	payloads := stub.upserted()
	if len(payloads) != 2 || payloads[0]["page"] != nil || payloads[0]["chapter"] != nil || payloads[1]["page"].GetIntegerValue() != 2 ||
		payloads[1]["chapter"].GetStringValue() != "Arrival" || payloads[1]["date"].GetIntegerValue() != date.Unix() ||
		len(payloads[1]["folder"].GetListValue().GetValues()) != 2 || payloads[1]["sender_domain"].GetStringValue() != "b.c" {
		t.Fatalf("payloads %v", payloads)
	}
	stub.mu.Lock()
	var vectors *pb.NamedVectors
	for _, call := range stub.calls {
		if upsert, ok := call.request.(*pb.UpsertPoints); ok && len(upsert.GetPoints()) == 2 {
			vectors = upsert.GetPoints()[1].GetVectors().GetVectors()
		}
	}
	stub.mu.Unlock()
	//nolint:staticcheck // the fields the index writes, for Qdrant 1.10
	if named := vectors.GetVectors(); len(named[denseVector].GetData()) != 1 || len(named[sparseName].GetIndices().GetData()) != 1 || named[sparseName].GetData()[0] != 2 {
		t.Fatalf("vectors %v", vectors)
	}
	hits, err := index.Search(context.Background(), ports.KnowledgeQuery{Vector: []float32{1}})
	if err != nil || len(hits) != 1 || hits[0].Meta.Page != 2 || hits[0].Meta.Chapter != "Arrival" || hits[0].Chunk != 1 || hits[0].Score != 0.5 ||
		!hits[0].Meta.Date.Equal(date) || hits[0].Meta.Account != "work" || hits[0].Meta.Project != "p" {
		t.Fatalf("hits %+v, %v", hits, err)
	}
}

// TestExceptRefsAreAMustNotOfEachPrefetch: the references a clause
// excludes (ADR 0066) are a must_not of the clause, on each prefetch: the
// candidates are outside them before fusion.
func TestExceptRefsAreAMustNotOfEachPrefetch(t *testing.T) {
	knowledgeQuery := ports.KnowledgeQuery{Text: "hotel", Vector: []float32{1}, Filter: &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{
		{Kind: ports.KnowledgeConversation, ExceptRefs: []string{"conv-1"}},
	}}}
	query := searchQuery("kleia", knowledgeQuery, 3, 20)
	if !fusesByRRF(query) || len(query.GetPrefetch()) != 2 {
		t.Fatalf("query %v", query)
	}
	for _, stage := range query.GetPrefetch() {
		clause := stage.GetFilter().GetMust()[1].GetFilter().GetShould()[0].GetFilter()
		if len(clause.GetMustNot()) != 1 || !proto.Equal(clause.GetMustNot()[0], pb.NewMatchKeywords("ref", "conv-1")) {
			t.Fatalf("prefetch %v: the excluded reference is not filtered out", stage)
		}
	}
}

// TestFoldersOfOldAndNewPoints: a chunk point written before folders were
// multi-valued holds one string; a newer one a list (ADR 0068).
func TestFoldersOfOldAndNewPoints(t *testing.T) {
	stub := newServer(t, answering(
		&pb.ScoredPoint{Score: 2, Payload: map[string]*pb.Value{"kind": pb.NewValueString("email"), "ref": pb.NewValueString("a"), "folder": pb.NewValueString("INBOX")}},
		&pb.ScoredPoint{Score: 1, Payload: map[string]*pb.Value{
			"kind": pb.NewValueString("email"), "ref": pb.NewValueString("b"),
			"folder":        pb.NewValueFromList(pb.NewValueString("INBOX"), pb.NewValueString("Work"), pb.NewValueInt(3)),
			"sender_domain": pb.NewValueString("corp.example"),
		}},
		&pb.ScoredPoint{Score: 0, Payload: map[string]*pb.Value{"kind": pb.NewValueString("file"), "ref": pb.NewValueString("c")}},
	))
	hits, err := stub.index(t, secrets{keyRef: "k"}).Search(context.Background(), ports.KnowledgeQuery{Text: "x"})
	if err != nil || len(hits) != 3 {
		t.Fatalf("hits %+v, %v", hits, err)
	}
	if !slices.Equal(hits[0].Meta.Folders, []string{"INBOX"}) || !slices.Equal(hits[1].Meta.Folders, []string{"INBOX", "Work"}) ||
		hits[1].Meta.SenderDomain != "corp.example" || hits[2].Meta.Folders != nil || !hits[2].Meta.Date.IsZero() {
		t.Fatalf("metadata %+v", hits)
	}
}
