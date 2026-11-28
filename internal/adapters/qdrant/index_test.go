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

func (s secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	v, ok := s[ref]
	if !ok {
		return "", ports.ErrSecretNotFound
	}
	return v, nil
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
	req         proto.Message
}

// server is a stub Qdrant answering with handle; it records every call.
type server struct {
	*qdranttest.Server
	mu    sync.Mutex
	calls []call
}

func newServer(t *testing.T, handle qdranttest.Handler) *server {
	t.Helper()
	s := &server{}
	s.Server = qdranttest.Stub(func(ctx context.Context, method string, req proto.Message) (proto.Message, error) {
		s.mu.Lock()
		s.calls = append(s.calls, call{method: method, key: qdranttest.APIKey(ctx), req: req})
		s.mu.Unlock()
		if handle == nil {
			return nil, nil
		}
		return handle(ctx, method, req)
	})
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// sent is what the server received, as text.
func (s *server) sent() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	for _, c := range s.calls {
		raw, _ := protojson.Marshal(c.req)
		b.WriteString(c.key + " " + c.method + " " + string(raw) + "\n")
	}
	return b.String()
}

func (s *server) methods() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, c := range s.calls {
		out = append(out, c.method)
	}
	return out
}

func (s *server) index(t *testing.T, sec ports.Secrets) *Index {
	t.Helper()
	o := Options{URL: qdranttest.URL, DialOptions: s.DialOptions()}
	if sec != nil {
		o.APIKey, o.Secrets = keyRef, sec
	}
	x, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = x.Close() })
	return x
}

// fail answers every call with code.
func fail(code codes.Code) qdranttest.Handler {
	return func(context.Context, string, proto.Message) (proto.Message, error) {
		return nil, status.Error(code, "refused: confidential budget")
	}
}

// version answers the health check with v and every other call with
// rest.
func version(v string, rest qdranttest.Handler) qdranttest.Handler {
	return func(ctx context.Context, method string, req proto.Message) (proto.Message, error) {
		if method == healthCheck {
			return &pb.HealthCheckReply{Title: "qdrant", Version: v}, nil
		}
		return rest(ctx, method, req)
	}
}

// captureLog sends slog's default logger to a buffer for the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func wantCode(t *testing.T, err error, code errcode.Code, sentinel error) {
	t.Helper()
	c, ok := errcode.As(err)
	if !ok || c.Code != code {
		t.Fatalf("error %v, want %s", err, code)
	}
	if sentinel != nil && !errors.Is(err, sentinel) {
		t.Fatalf("error %v does not wrap %v", err, sentinel)
	}
}

func isCode(err error, code errcode.Code) bool {
	c, ok := errcode.As(err)
	return ok && c.Code == code
}

func TestBM25VectorFoldsWordsAsUnicode61(t *testing.T) {
	a := bm25Vector("Comité des FÊTES")
	b := bm25Vector("comite des fetes")
	if !slices.Equal(a.Indices, b.Indices) || !slices.Equal(a.Values, b.Values) {
		t.Fatalf("case and accents change the vector: %+v vs %+v", a, b)
	}
	if got := bm25Vector(`"budget" AND finance:* -travel (`); len(got.Indices) != 4 {
		t.Fatalf("syntax kept as words: %+v", got)
	}
	if got := bm25Vector("*** ( ) :"); len(got.Indices) != 0 || got.Indices == nil {
		t.Fatalf("no word, want an empty vector: %+v", got)
	}
}

func TestBM25VectorCountsTermsUnderFNV1aIndices(t *testing.T) {
	v := bm25Vector("a b A")
	// FNV-1a 32-bit: "a" = 0xe40c292c, "b" = 0xe70c2de5.
	want := sparseVector{Indices: []uint32{0xe40c292c, 0xe70c2de5}, Values: []float32{2, 1}}
	if !slices.Equal(v.Indices, want.Indices) || !slices.Equal(v.Values, want.Values) {
		t.Fatalf("vector %+v, want %+v", v, want)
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
	if a, b := pointID(typeChunk, "file", "/a", 3), pointID(typeChunk, "file", "/a", 3); a != b {
		t.Fatal("id not deterministic")
	}
	if pointID(typeChunk, "file", "/a", 2) > pointID(typeChunk, "file", "/a", 10) {
		t.Fatal("the chunks of a source do not sort by position")
	}
}

func TestSearchLimitsAreTheSQLiteOnes(t *testing.T) {
	for _, c := range []struct{ asked, limit, candidates int }{{0, 8, 32}, {-1, 8, 32}, {3, 3, 20}, {10, 10, 40}, {100, 50, 200}} {
		if l, n := searchLimits(c.asked); l != c.limit || n != c.candidates {
			t.Fatalf("limits(%d) = %d, %d; want %d, %d", c.asked, l, n, c.limit, c.candidates)
		}
	}
}

// fusesByRRF tells whether a query fuses its prefetches by RRF.
func fusesByRRF(q *pb.QueryPoints) bool {
	f, ok := q.GetQuery().GetVariant().(*pb.Query_Fusion)
	return ok && f.Fusion == pb.Fusion_RRF
}

func TestSearchQueryShape(t *testing.T) {
	vec := []float32{1, 0}
	hybrid := searchQuery("kleia", ports.KnowledgeQuery{Text: "budget", Vector: vec}, 3, 20)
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
	dense := searchQuery("kleia", ports.KnowledgeQuery{Vector: vec}, 3, 20)
	if dense.GetUsing() != denseVector || dense.GetPrefetch() != nil || dense.GetLimit() != 3 ||
		!slices.Equal(dense.GetQuery().GetNearest().GetDense().GetData(), vec) {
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
	f := ports.KnowledgeFilter{From: from, To: to, Clauses: []ports.KnowledgeClause{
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
					pb.NewRange("date", &pb.Range{Gte: ptr(float64(since.Unix() + 1))}),
				},
				MustNot: []*pb.Condition{pb.NewMatchKeywords("ref", "spam"), pb.NewMatchKeywords("sender", "a@b.c")},
			}),
			pb.NewFilterAsCondition(&pb.Filter{Must: []*pb.Condition{pb.NewMatchKeyword("kind", ports.KnowledgeNote)}}),
		}}),
		pb.NewRange("date", &pb.Range{Gte: ptr(100.0), Lte: ptr(200.0)}),
	}}
	if got := searchFilter(f); !proto.Equal(got, want) {
		t.Fatalf("filter\n%v\nwant\n%v", got, want)
	}
	none := searchFilter(ports.KnowledgeFilter{})
	if !proto.Equal(none, &pb.Filter{Must: []*pb.Condition{pb.NewMatchKeyword("type", "chunk"), pb.NewHasID()}}) {
		t.Fatalf("a filter with no clause %v, want one no point meets", none)
	}
	q := searchQuery("kleia", ports.KnowledgeQuery{Text: "hotel", Vector: []float32{1}, Filter: &f}, 3, 20)
	for _, p := range q.GetPrefetch() {
		if !proto.Equal(p.GetFilter(), want) {
			t.Fatalf("prefetch %v without the filter", p)
		}
	}
	if q.Filter != nil {
		t.Fatal("the filter is set after the fusion instead of on each prefetch")
	}
}

func TestNewChecksTheOptions(t *testing.T) {
	for _, u := range []string{"", "qdrant:6334", "ftp://host", "http://", "http://h/?a=b", "http://h/path", "http://u:p@h", "http://h/#f"} {
		if _, err := New(Options{URL: u}); !isCode(err, errcode.SettingsInvalidURL) || !errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
			t.Fatalf("URL %q: %v", u, err)
		}
		if err := CheckAddress(u); !isCode(err, errcode.SettingsInvalidURL) {
			t.Fatalf("CheckAddress %q: %v", u, err)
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
	x, err := New(Options{URL: "http://h:6333/"})
	if err != nil || x.collection != DefaultCollection || x.now == nil {
		t.Fatalf("defaults %+v, %v", x, err)
	}
	_ = x.Close()
	for _, c := range []struct{ url, target, security string }{
		{"http://h", "passthrough:///h:6334", "insecure"},
		{"https://qdrant.example.com:443/", "passthrough:///qdrant.example.com:443", "tls"},
		{"http://[::1]:7000", "passthrough:///[::1]:7000", "insecure"},
	} {
		target, creds, err := dialTarget(c.url)
		if err != nil || target != c.target || creds.Info().SecurityProtocol != c.security {
			t.Fatalf("%s: %s, %v, %v", c.url, target, creds.Info(), err)
		}
	}
}

func TestConnectionReconnectsFastAndPingsUnderCalls(t *testing.T) {
	b := reconnect.Backoff
	if b.BaseDelay != time.Second || b.Multiplier != 1.6 || b.Jitter != 0.2 || b.MaxDelay != 5*time.Second ||
		reconnect.MinConnectTimeout != 10*time.Second {
		t.Fatalf("reconnect %+v", reconnect)
	}
	if liveness.Time != 30*time.Second || liveness.Timeout != 10*time.Second || liveness.PermitWithoutStream {
		t.Fatalf("liveness %+v", liveness)
	}
	extra := grpc.WithUserAgent("test")
	opts := dialOptions(insecure.NewCredentials(), []grpc.DialOption{extra})
	if len(opts) != 5 || opts[4] != extra {
		t.Fatalf("the caller's options do not come last: %d options", len(opts))
	}
}

func TestSearchCutByTheClosingConnectionIsQuiet(t *testing.T) {
	log := captureLog(t)
	arrived := make(chan struct{})
	s := newServer(t, func(ctx context.Context, method string, _ proto.Message) (proto.Message, error) {
		if method != pointsQuery {
			return nil, nil
		}
		close(arrived)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	x := s.index(t, nil)
	go func() {
		<-arrived
		_ = x.Close()
	}()
	_, err := x.Search(context.Background(), ports.KnowledgeQuery{Text: "budget"})
	wantCode(t, err, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
	if strings.Contains(log.String(), "level=WARN") {
		t.Fatalf("a call cut by Close is logged as a warning: %q", log.String())
	}
}

func TestStatusCodesMapToErrorCodes(t *testing.T) {
	for _, c := range []struct {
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
		err := fromStatus(status.Error(c.code, "confidential"))
		wantCode(t, err, c.want, c.sentinel)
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
	for _, c := range cases {
		t.Run(c.code.String(), func(t *testing.T) {
			log := captureLog(t)
			s := newServer(t, fail(c.code))
			x := s.index(t, secrets{keyRef: "secret-key"})
			_, err := x.Search(context.Background(), ports.KnowledgeQuery{Text: "confidential budget"})
			wantCode(t, err, c.want, c.sentinel)
			out := log.String()
			if strings.Count(out, "level=WARN") != 1 || !strings.Contains(out, "endpoint=points.query") || !strings.Contains(out, string(c.want)) {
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
	s := newServer(t, nil)
	x := s.index(t, secrets{keyRef: "k"})
	_ = s.Close()
	err := x.Forget(context.Background(), ports.KnowledgeRef{Kind: "file", Ref: "/a"})
	wantCode(t, err, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
	if strings.Count(log.String(), "level=WARN") != 1 {
		t.Fatalf("log %q", log.String())
	}
}

func TestClosedIndexFails(t *testing.T) {
	s := newServer(t, nil)
	x := s.index(t, secrets{keyRef: "k"})
	if err := x.Close(); err != nil {
		t.Fatal(err)
	}
	err := x.Forget(context.Background(), ports.KnowledgeRef{Kind: "file", Ref: "/a"})
	wantCode(t, err, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
	if err := x.Close(); err == nil {
		t.Fatal("a second close succeeds")
	}
}

func TestCancelledCallIsNotAFailureOfTheStore(t *testing.T) {
	log := captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	s := newServer(t, func(c context.Context, _ string, _ proto.Message) (proto.Message, error) {
		cancel()
		<-c.Done()
		return nil, c.Err()
	})
	x := s.index(t, secrets{keyRef: "k"})
	err := x.Forget(ctx, ports.KnowledgeRef{Kind: "file", Ref: "/a"})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
		t.Fatalf("error %v, want cancelled", err)
	}
	if log.Len() != 0 {
		t.Fatalf("a cancelled call is logged: %q", log.String())
	}
}

func TestKeyFailures(t *testing.T) {
	s := newServer(t, nil)
	ref := ports.KnowledgeRef{Kind: "file", Ref: "/a"}
	err := s.index(t, secrets{}).Forget(context.Background(), ref)
	wantCode(t, err, errcode.SettingsProviderKeyMissing, ports.ErrSecretNotFound)
	if c, _ := errcode.As(err); c.Params["id"] != "qdrant" {
		t.Fatalf("params %v", c.Params)
	}
	if !errors.Is(err, ports.ErrKnowledgeStoreKey) {
		t.Fatalf("a missing key is no failure of the store: %v", err)
	}
	wantCode(t, s.index(t, secrets{keyRef: ""}).Forget(context.Background(), ref), errcode.SettingsProviderKeyMissing, ports.ErrKnowledgeStoreKey)
	wantCode(t, s.index(t, failingSecrets{}).Forget(context.Background(), ref), errcode.SettingsKeychainUnavailable, ports.ErrKnowledgeStoreKey)
	if sent := s.sent(); sent != "" {
		t.Fatalf("requests sent without a key: %v", sent)
	}
	if err := s.index(t, nil).Forget(context.Background(), ref); err != nil || !strings.HasPrefix(s.sent(), " "+pointsDelete) {
		t.Fatalf("a server without a key: %v, %v", err, s.sent())
	}
	if err := s.index(t, secrets{keyRef: "secret-key"}).Forget(context.Background(), ref); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	last := s.calls[len(s.calls)-1]
	s.mu.Unlock()
	if last.key != "secret-key" {
		t.Fatalf("the key sent is %q", last.key)
	}
	if raw, _ := protojson.Marshal(last.req); strings.Contains(string(raw), "secret-key") {
		t.Fatalf("the key is in the request: %s", raw)
	}
}

func TestMissingCollectionIsAnEmptyIndex(t *testing.T) {
	s := newServer(t, fail(codes.NotFound))
	x := s.index(t, secrets{keyRef: "k"})
	ctx := context.Background()
	if m, err := x.Model(ctx); err != nil || m != (ports.EmbeddingModel{}) {
		t.Fatalf("model %+v, %v", m, err)
	}
	if src, err := x.Sources(ctx); err != nil || src != nil {
		t.Fatalf("sources %+v, %v", src, err)
	}
	if hits, err := x.Search(ctx, ports.KnowledgeQuery{Text: "a"}); err != nil || hits != nil {
		t.Fatalf("hits %+v, %v", hits, err)
	}
	if hits, err := x.Search(ctx, ports.KnowledgeQuery{Vector: []float32{1}}); err != nil || hits != nil {
		t.Fatalf("hits %+v, %v", hits, err)
	}
	if err := x.Forget(ctx, ports.KnowledgeRef{Kind: "file", Ref: "/a"}); err != nil {
		t.Fatal(err)
	}
	if err := x.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}}, nil); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("upsert with no model: %v", err)
	}
	if _, err := x.SetModel(ctx, ports.EmbeddingModel{ID: "m"}); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("model without dimensions: %v", err)
	}
	if _, err := x.SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 2}); !isCode(err, errcode.KnowledgeStoreRejected) {
		t.Fatalf("a server that tells no version: %v", err)
	}
	v := newServer(t, version("1.12.0", fail(codes.NotFound)))
	if _, err := v.index(t, secrets{keyRef: "k"}).SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 2}); !errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
		t.Fatalf("a collection that cannot be created: %v", err)
	}
	ix := newServer(t, version("1.12.0", func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
		if method == fieldIndex || method == pointsGet || method == collectionGet {
			return nil, status.Error(codes.NotFound, "gone")
		}
		return nil, nil
	}))
	if _, err := ix.index(t, secrets{keyRef: "k"}).SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 2}); !errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
		t.Fatalf("a payload index that cannot be created: %v", err)
	}
}

func TestCollectionGoneUnderAnUpsert(t *testing.T) {
	s := newServer(t, func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
		if method == pointsUpsert {
			return nil, status.Error(codes.NotFound, "gone")
		}
		return nil, nil
	})
	x := s.index(t, secrets{keyRef: "k"})
	x.remember(ports.EmbeddingModel{ID: "m", Dimensions: 1})
	err := x.Upsert(context.Background(), ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}}, []ports.KnowledgeChunk{{Text: "a", Vector: []float32{1}}})
	if !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("error %v, want a model mismatch", err)
	}
	if m, _ := x.cachedModel(); m.Dimensions != 0 {
		t.Fatalf("the model of a gone collection is kept: %+v", m)
	}
}

func TestSearchRefusesAQueryOfAnotherModel(t *testing.T) {
	s := newServer(t, nil)
	x := s.index(t, secrets{keyRef: "k"})
	x.remember(ports.EmbeddingModel{ID: "m", Dimensions: 2})
	if _, err := x.Search(context.Background(), ports.KnowledgeQuery{Vector: []float32{1, 2, 3}}); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("error %v", err)
	}
	if sent := s.sent(); sent != "" {
		t.Fatalf("a query of another model was sent: %v", sent)
	}
	if err := x.Upsert(context.Background(), ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "nope", Ref: "/a"}}, nil); !errors.Is(err, ports.ErrKnowledgeUnknownKind) {
		t.Fatalf("an unknown kind: %v", err)
	}
}

func TestModelIsReadFromTheMetaPoint(t *testing.T) {
	s := newServer(t, func(_ context.Context, method string, req proto.Message) (proto.Message, error) {
		if method != pointsGet {
			return nil, nil
		}
		if ids := req.(*pb.GetPoints).GetIds(); len(ids) != 1 || ids[0].GetUuid() != metaID {
			return nil, status.Error(codes.InvalidArgument, "ids")
		}
		return &pb.GetResponse{Result: []*pb.RetrievedPoint{{Payload: map[string]*pb.Value{
			"model": pb.NewValueString("m"), "dimensions": pb.NewValueInt(3),
		}}}}, nil
	})
	m, err := s.index(t, secrets{keyRef: "k"}).Model(context.Background())
	if err != nil || m != (ports.EmbeddingModel{ID: "m", Dimensions: 3}) {
		t.Fatalf("model %+v, %v", m, err)
	}
	empty := newServer(t, nil)
	if m, err := empty.index(t, nil).Model(context.Background()); err != nil || m != (ports.EmbeddingModel{}) {
		t.Fatalf("no meta point: %+v, %v", m, err)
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
	s := newServer(t, func(_ context.Context, _ string, req proto.Message) (proto.Message, error) {
		offsets = append(offsets, req.(*pb.ScrollPoints).GetOffset())
		return pages[min(len(offsets)-1, 1)], nil
	})
	src, err := s.index(t, secrets{keyRef: "k"}).Sources(context.Background())
	if err != nil || len(src) != 2 || src[0].Ref != "/a" || src[1].Ref != "/b" || src[1].Chunks != 2 || src[1].IndexedAt.UnixNano() != 5 || src[1].Fingerprint != "f" {
		t.Fatalf("sources %+v, %v", src, err)
	}
	if len(offsets) != 2 || offsets[0] != nil || offsets[1].GetNum() != 2 {
		t.Fatalf("offsets %v", offsets)
	}
}

func TestVersionIsCheckedOnce(t *testing.T) {
	for _, c := range []struct {
		version string
		ok      bool
	}{{"1.10.0", true}, {"v1.12.4-dev", true}, {"2.0.0", true}, {"1.9.7", false}, {"0.11.0", false}, {"", false}, {"1.x", false}, {"one", false}} {
		if atLeast(c.version, minVersion) != c.ok {
			t.Fatalf("atLeast(%q) = %v", c.version, !c.ok)
		}
	}
	var mu sync.Mutex
	v := "1.9.0"
	roots := 0
	s := newServer(t, func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
		mu.Lock()
		defer mu.Unlock()
		switch method {
		case healthCheck:
			roots++
			return &pb.HealthCheckReply{Title: "qdrant", Version: v}, nil
		case pointsGet:
			return &pb.GetResponse{Result: []*pb.RetrievedPoint{{Payload: map[string]*pb.Value{
				"model": pb.NewValueString("m"), "dimensions": pb.NewValueInt(2),
			}}}}, nil
		}
		return nil, nil
	})
	log := captureLog(t)
	x := s.index(t, secrets{keyRef: "k"})
	m := ports.EmbeddingModel{ID: "m", Dimensions: 2}
	if _, err := x.SetModel(context.Background(), m); !isCode(err, errcode.KnowledgeStoreRejected) {
		t.Fatalf("Qdrant 1.9: %v", err)
	}
	if !strings.Contains(log.String(), "endpoint=server.version") {
		t.Fatalf("an old server is not logged: %q", log.String())
	}
	mu.Lock()
	v = "1.12.0"
	mu.Unlock()
	for range 2 {
		if rebuild, err := x.SetModel(context.Background(), m); err != nil || rebuild {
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
	params := &pb.CollectionParams{VectorsConfig: pb.NewVectorsConfigMap(dense)}
	if sparse != nil {
		params.SparseVectorsConfig = pb.NewSparseVectorsConfig(sparse)
	}
	return &pb.GetCollectionInfoResponse{Result: &pb.CollectionInfo{PointsCount: count, Config: &pb.CollectionConfig{Params: params}}}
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
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newServer(t, version("1.12.0", func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
				switch {
				case method == collectionGet && c.collection != nil:
					return c.collection, nil
				case method == collectionGet || method == pointsGet:
					return nil, status.Error(codes.NotFound, "absent")
				}
				return nil, nil
			}))
			rebuild, err := s.index(t, secrets{keyRef: "k"}).SetModel(context.Background(), ports.EmbeddingModel{ID: "m", Dimensions: 4})
			deleted := slices.Contains(s.methods(), collectionDelete)
			if c.deleted {
				if err != nil || !rebuild || !deleted {
					t.Fatalf("rebuild %v, deleted %v, error %v", rebuild, deleted, err)
				}
				return
			}
			co, ok := errcode.As(err)
			if !ok || co.Code != errcode.KnowledgeStoreForeignCollection || co.Params["collection"] != "kleia" || deleted {
				t.Fatalf("error %v, deleted %v", err, deleted)
			}
		})
	}
}

// TestSetModelCreatesTheCollection: the dense vector by cosine at the
// model's size, the sparse vector weighted by IDF, the payload indexes,
// then the meta point, with no vector.
func TestSetModelCreatesTheCollection(t *testing.T) {
	s := newServer(t, version("1.12.0", func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
		if method == collectionGet || method == pointsGet {
			return nil, status.Error(codes.NotFound, "absent")
		}
		return nil, nil
	}))
	x := s.index(t, nil)
	if rebuild, err := x.SetModel(context.Background(), ports.EmbeddingModel{ID: "m", Dimensions: 4}); err != nil || !rebuild {
		t.Fatalf("rebuild %v, %v", rebuild, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var create *pb.CreateCollection
	var indexes []string
	var meta *pb.UpsertPoints
	for _, c := range s.calls {
		switch r := c.req.(type) {
		case *pb.CreateCollection:
			create = r
		case *pb.CreateFieldIndexCollection:
			indexes = append(indexes, r.GetFieldName()+":"+r.GetFieldType().String())
		case *pb.UpsertPoints:
			meta = r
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
	p := meta.GetPoints()[0]
	if p.GetId().GetUuid() != metaID || len(p.GetVectors().GetVectors().GetVectors()) != 0 || p.GetPayload()["dimensions"].GetIntegerValue() != 4 ||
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
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			log := captureLog(t)
			s := newServer(t, version(c.version, func(_ context.Context, method string, _ proto.Message) (proto.Message, error) {
				switch {
				case method != collectionGet:
					t.Errorf("the check called %s", method)
					return nil, nil
				case c.status != codes.OK:
					return nil, status.Error(c.status, "no")
				case c.collection != nil:
					return c.collection, nil
				}
				return nil, status.Error(codes.NotFound, "absent")
			}))
			err := s.index(t, secrets{keyRef: "secret-key"}).Check(context.Background())
			out := log.String()
			if c.code == "" {
				if err != nil || out != "" {
					t.Fatalf("error %v, log %q", err, out)
				}
				return
			}
			wantCode(t, err, c.code, nil)
			if strings.Count(out, "level=WARN") != 1 || !strings.Contains(out, string(c.code)) || !strings.Contains(out, "kind=qdrant") ||
				strings.Contains(out, "secret-key") {
				t.Fatalf("log %q, want one warning with the kind and the code, never the key", out)
			}
		})
	}
	s := newServer(t, nil)
	_ = s.Close()
	wantCode(t, s.index(t, secrets{keyRef: "k"}).Check(context.Background()), errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
}

func TestRejectedRequestDropsTheCachedModel(t *testing.T) {
	s := newServer(t, fail(codes.InvalidArgument))
	x := s.index(t, secrets{keyRef: "k"})
	ctx := context.Background()
	m := ports.EmbeddingModel{ID: "m", Dimensions: 1}
	x.remember(m)
	if _, err := x.Search(ctx, ports.KnowledgeQuery{Vector: []float32{1}}); !isCode(err, errcode.KnowledgeStoreRejected) {
		t.Fatalf("search: %v", err)
	}
	if _, ok := x.cachedModel(); ok {
		t.Fatal("a rejected search keeps the cached model")
	}
	x.remember(m)
	src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}}
	if err := x.Upsert(ctx, src, []ports.KnowledgeChunk{{Text: "a", Vector: []float32{1}}}); !isCode(err, errcode.KnowledgeStoreRejected) {
		t.Fatalf("upsert: %v", err)
	}
	if _, ok := x.cachedModel(); ok {
		t.Fatal("a rejected upsert keeps the cached model")
	}
	u := newServer(t, fail(codes.Unavailable))
	y := u.index(t, secrets{keyRef: "k"})
	y.remember(m)
	if _, err := y.Search(ctx, ports.KnowledgeQuery{Vector: []float32{1}}); !isCode(err, errcode.KnowledgeStoreUnreachable) {
		t.Fatalf("search: %v", err)
	}
	if got, ok := y.cachedModel(); !ok || got != m {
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
func (s *server) upserted() []map[string]*pb.Value {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]*pb.Value
	for _, c := range s.calls {
		if u, ok := c.req.(*pb.UpsertPoints); ok {
			for _, p := range u.GetPoints() {
				if p.GetPayload()["type"].GetStringValue() == typeChunk {
					out = append(out, p.GetPayload())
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
	s := newServer(t, answering(&pb.ScoredPoint{Score: 0.5, Payload: map[string]*pb.Value{
		"kind": pb.NewValueString("file"), "ref": pb.NewValueString("/a.pdf"), "ord": pb.NewValueInt(1), "text": pb.NewValueString("b"),
		"page": pb.NewValueInt(2), "chapter": pb.NewValueString("Arrival"), "date": pb.NewValueInt(date.Unix()),
		"account": pb.NewValueString("work"), "sender": pb.NewValueString("a@b.c"), "project": pb.NewValueString("p"),
	}}))
	x := s.index(t, secrets{keyRef: "k"})
	x.remember(ports.EmbeddingModel{ID: "m", Dimensions: 1})
	chunks := []ports.KnowledgeChunk{{Text: "a", Vector: []float32{1}}, {Text: "b b", Vector: []float32{0.5}, Meta: ports.KnowledgeMeta{
		Page: 2, Chapter: "Arrival", Date: date, Account: "work", Sender: "a@b.c", SenderDomain: "b.c", Project: "p", Folders: []string{"INBOX", "Work"},
	}}}
	src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a.pdf"}, Fingerprint: "fp"}
	if err := x.Upsert(context.Background(), src, chunks); err != nil {
		t.Fatal(err)
	}
	payloads := s.upserted()
	if len(payloads) != 2 || payloads[0]["page"] != nil || payloads[0]["chapter"] != nil || payloads[1]["page"].GetIntegerValue() != 2 ||
		payloads[1]["chapter"].GetStringValue() != "Arrival" || payloads[1]["date"].GetIntegerValue() != date.Unix() ||
		len(payloads[1]["folder"].GetListValue().GetValues()) != 2 || payloads[1]["sender_domain"].GetStringValue() != "b.c" {
		t.Fatalf("payloads %v", payloads)
	}
	s.mu.Lock()
	var vectors *pb.NamedVectors
	for _, c := range s.calls {
		if u, ok := c.req.(*pb.UpsertPoints); ok && len(u.GetPoints()) == 2 {
			vectors = u.GetPoints()[1].GetVectors().GetVectors()
		}
	}
	s.mu.Unlock()
	//nolint:staticcheck // the fields the index writes, for Qdrant 1.10
	if v := vectors.GetVectors(); len(v[denseVector].GetData()) != 1 || len(v[sparseName].GetIndices().GetData()) != 1 || v[sparseName].GetData()[0] != 2 {
		t.Fatalf("vectors %v", vectors)
	}
	hits, err := x.Search(context.Background(), ports.KnowledgeQuery{Vector: []float32{1}})
	if err != nil || len(hits) != 1 || hits[0].Meta.Page != 2 || hits[0].Meta.Chapter != "Arrival" || hits[0].Chunk != 1 || hits[0].Score != 0.5 ||
		!hits[0].Meta.Date.Equal(date) || hits[0].Meta.Account != "work" || hits[0].Meta.Project != "p" {
		t.Fatalf("hits %+v, %v", hits, err)
	}
}

// TestExceptRefsAreAMustNotOfEachPrefetch: the references a clause
// excludes (ADR 0066) are a must_not of the clause, on each prefetch: the
// candidates are outside them before fusion.
func TestExceptRefsAreAMustNotOfEachPrefetch(t *testing.T) {
	q := ports.KnowledgeQuery{Text: "hotel", Vector: []float32{1}, Filter: &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{
		{Kind: ports.KnowledgeConversation, ExceptRefs: []string{"conv-1"}},
	}}}
	query := searchQuery("kleia", q, 3, 20)
	if !fusesByRRF(query) || len(query.GetPrefetch()) != 2 {
		t.Fatalf("query %v", query)
	}
	for _, p := range query.GetPrefetch() {
		clause := p.GetFilter().GetMust()[1].GetFilter().GetShould()[0].GetFilter()
		if len(clause.GetMustNot()) != 1 || !proto.Equal(clause.GetMustNot()[0], pb.NewMatchKeywords("ref", "conv-1")) {
			t.Fatalf("prefetch %v: the excluded reference is not filtered out", p)
		}
	}
}

// TestFoldersOfOldAndNewPoints: a chunk point written before folders were
// multi-valued holds one string; a newer one a list (ADR 0068).
func TestFoldersOfOldAndNewPoints(t *testing.T) {
	s := newServer(t, answering(
		&pb.ScoredPoint{Score: 2, Payload: map[string]*pb.Value{"kind": pb.NewValueString("email"), "ref": pb.NewValueString("a"), "folder": pb.NewValueString("INBOX")}},
		&pb.ScoredPoint{Score: 1, Payload: map[string]*pb.Value{
			"kind": pb.NewValueString("email"), "ref": pb.NewValueString("b"),
			"folder":        pb.NewValueFromList(pb.NewValueString("INBOX"), pb.NewValueString("Work"), pb.NewValueInt(3)),
			"sender_domain": pb.NewValueString("corp.example"),
		}},
		&pb.ScoredPoint{Score: 0, Payload: map[string]*pb.Value{"kind": pb.NewValueString("file"), "ref": pb.NewValueString("c")}},
	))
	hits, err := s.index(t, secrets{keyRef: "k"}).Search(context.Background(), ports.KnowledgeQuery{Text: "x"})
	if err != nil || len(hits) != 3 {
		t.Fatalf("hits %+v, %v", hits, err)
	}
	if !slices.Equal(hits[0].Meta.Folders, []string{"INBOX"}) || !slices.Equal(hits[1].Meta.Folders, []string{"INBOX", "Work"}) ||
		hits[1].Meta.SenderDomain != "corp.example" || hits[2].Meta.Folders != nil || !hits[2].Meta.Date.IsZero() {
		t.Fatalf("metadata %+v", hits)
	}
}
