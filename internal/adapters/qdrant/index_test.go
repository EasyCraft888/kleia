package qdrant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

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

func newIndex(t *testing.T, url string, s ports.Secrets) *Index {
	t.Helper()
	x, err := New(Options{URL: url, APIKey: keyRef, Secrets: s})
	if err != nil {
		t.Fatal(err)
	}
	return x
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

func TestSearchQueryShape(t *testing.T) {
	vec := []float32{1, 0}
	hybrid, _ := json.Marshal(searchQuery(ports.KnowledgeQuery{Text: "budget", Vector: vec}, 3, 20))
	if !strings.Contains(string(hybrid), `"fusion":"rrf"`) || strings.Count(string(hybrid), `"using"`) != 2 || strings.Contains(string(hybrid), "budget") {
		t.Fatalf("hybrid query %s", hybrid)
	}
	dense := searchQuery(ports.KnowledgeQuery{Vector: vec}, 3, 20)
	if dense["using"] != denseVector || dense["prefetch"] != nil || dense["limit"] != 3 {
		t.Fatalf("dense query %v", dense)
	}
	sparse := searchQuery(ports.KnowledgeQuery{Text: "budget"}, 3, 20)
	if sparse["using"] != sparseName || sparse["prefetch"] != nil {
		t.Fatalf("sparse query %v", sparse)
	}
	if searchQuery(ports.KnowledgeQuery{Text: "***"}, 3, 20) != nil {
		t.Fatal("a query with no word and no vector sends something")
	}
}

func TestNewChecksTheOptions(t *testing.T) {
	for _, u := range []string{"", "qdrant:6333", "ftp://host", "http://", "http://h/?a=b"} {
		if _, err := New(Options{URL: u}); err == nil {
			t.Fatalf("URL %q accepted", u)
		}
	}
	if _, err := New(Options{URL: "http://h", APIKey: keyRef}); err == nil {
		t.Fatal("a key reference without a keychain accepted")
	}
	if _, err := New(Options{URL: "http://h", APIKey: "Not a ref", Secrets: secrets{}}); err == nil {
		t.Fatal("an invalid key reference accepted")
	}
	x, err := New(Options{URL: "http://h:6333/"})
	if err != nil || x.base != "http://h:6333/collections/kleia" || x.http == nil || x.now == nil {
		t.Fatalf("defaults %+v, %v", x, err)
	}
}

// server answers every request with status and body, and records them.
type server struct {
	mu     sync.Mutex
	srv    *httptest.Server
	bodies []string
}

func newServer(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) *server {
	t.Helper()
	s := &server{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.bodies = append(s.bodies, r.Header.Get("api-key")+" "+r.URL.String()+" "+string(b))
		s.mu.Unlock()
		handle(w, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func status(code int, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}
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

func TestFailuresMapToCodesAndLogOneWarningWithoutContent(t *testing.T) {
	cases := []struct {
		name     string
		handle   func(http.ResponseWriter, *http.Request)
		code     errcode.Code
		sentinel error
	}{
		{"server error", status(http.StatusServiceUnavailable, `{"status":{"error":"down"}}`), errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{"bad request", status(http.StatusBadRequest, `{}`), errcode.KnowledgeStoreRejected, nil},
		{"redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://127.0.0.1:1/elsewhere", http.StatusTemporaryRedirect)
		}, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{"not JSON", status(http.StatusOK, `<html>gateway</html>`), errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{"result of another shape", status(http.StatusOK, `{"result":42}`), errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable},
		{"refused key", status(http.StatusUnauthorized, `no`), errcode.KnowledgeStoreUnauthorized, ports.ErrKnowledgeStoreUnauthorized},
		{"read-only key", status(http.StatusForbidden, `no`), errcode.KnowledgeStoreUnauthorized, ports.ErrKnowledgeStoreUnauthorized},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			log := captureLog(t)
			s := newServer(t, c.handle)
			x := newIndex(t, s.srv.URL, secrets{keyRef: "secret-key"})
			_, err := x.Search(context.Background(), ports.KnowledgeQuery{Text: "confidential budget"})
			wantCode(t, err, c.code, c.sentinel)
			out := log.String()
			if strings.Count(out, "level=WARN") != 1 || !strings.Contains(out, "endpoint=points.query") || !strings.Contains(out, string(c.code)) {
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
	s := newServer(t, status(http.StatusOK, `{}`))
	s.srv.Close()
	x := newIndex(t, s.srv.URL, secrets{keyRef: "k"})
	err := x.Forget(context.Background(), ports.KnowledgeRef{Kind: "file", Ref: "/a"})
	wantCode(t, err, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
	if strings.Count(log.String(), "level=WARN") != 1 {
		t.Fatalf("log %q", log.String())
	}
}

func TestCancelledCallIsNotAFailureOfTheStore(t *testing.T) {
	log := captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	s := newServer(t, func(w http.ResponseWriter, _ *http.Request) { cancel(); w.WriteHeader(http.StatusOK) })
	x := newIndex(t, s.srv.URL, secrets{keyRef: "k"})
	err := x.Forget(ctx, ports.KnowledgeRef{Kind: "file", Ref: "/a"})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
		t.Fatalf("error %v, want cancelled", err)
	}
	if log.Len() != 0 {
		t.Fatalf("a cancelled call is logged: %q", log.String())
	}
}

func TestKeyFailures(t *testing.T) {
	s := newServer(t, status(http.StatusOK, `{"result":true}`))
	ref := ports.KnowledgeRef{Kind: "file", Ref: "/a"}
	err := newIndex(t, s.srv.URL, secrets{}).Forget(context.Background(), ref)
	wantCode(t, err, errcode.SettingsProviderKeyMissing, ports.ErrSecretNotFound)
	if c, _ := errcode.As(err); c.Params["id"] != "qdrant" {
		t.Fatalf("params %v", c.Params)
	}
	if !errors.Is(err, ports.ErrKnowledgeStoreKey) {
		t.Fatalf("a missing key is no failure of the store: %v", err)
	}
	wantCode(t, newIndex(t, s.srv.URL, secrets{keyRef: ""}).Forget(context.Background(), ref), errcode.SettingsProviderKeyMissing, ports.ErrKnowledgeStoreKey)
	wantCode(t, newIndex(t, s.srv.URL, failingSecrets{}).Forget(context.Background(), ref), errcode.SettingsKeychainUnavailable, ports.ErrKnowledgeStoreKey)
	if len(s.bodies) != 0 {
		t.Fatalf("requests sent without a key: %v", s.bodies)
	}
	open, err := New(Options{URL: s.srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := open.Forget(context.Background(), ref); err != nil || !strings.HasPrefix(s.bodies[0], " ") {
		t.Fatalf("a server without a key: %v, %v", err, s.bodies)
	}
}

func TestMissingCollectionIsAnEmptyIndex(t *testing.T) {
	s := newServer(t, status(http.StatusNotFound, `{"status":{"error":"Not found"}}`))
	x := newIndex(t, s.srv.URL, secrets{keyRef: "k"})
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
	v := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			status(http.StatusOK, `{"version":"1.12.0"}`)(w, r)
			return
		}
		status(http.StatusNotFound, `{}`)(w, r)
	})
	if _, err := newIndex(t, v.srv.URL, secrets{keyRef: "k"}).SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 2}); !errors.Is(err, ports.ErrKnowledgeStoreUnreachable) {
		t.Fatalf("a collection that cannot be created: %v", err)
	}
}

func TestCollectionGoneUnderAnUpsert(t *testing.T) {
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			status(http.StatusNotFound, `{}`)(w, r)
			return
		}
		status(http.StatusOK, `{"result":{}}`)(w, r)
	})
	x := newIndex(t, s.srv.URL, secrets{keyRef: "k"})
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
	s := newServer(t, status(http.StatusOK, `{"result":{"points":[]}}`))
	x := newIndex(t, s.srv.URL, secrets{keyRef: "k"})
	x.remember(ports.EmbeddingModel{ID: "m", Dimensions: 2})
	if _, err := x.Search(context.Background(), ports.KnowledgeQuery{Vector: []float32{1, 2, 3}}); !errors.Is(err, ports.ErrKnowledgeModelMismatch) {
		t.Fatalf("error %v", err)
	}
	if len(s.bodies) != 0 {
		t.Fatalf("a query of another model was sent: %v", s.bodies)
	}
}

func TestSourcesFollowTheScrollPages(t *testing.T) {
	pages := []string{
		`{"result":{"points":[{"id":1,"payload":{"kind":"file","ref":"/b","fingerprint":"f","indexed_at":5,"chunks":2}}],"next_page_offset":2}}`,
		`{"result":{"points":[{"id":2,"payload":{"kind":"file","ref":"/a","chunks":1}}],"next_page_offset":null}}`,
	}
	n := 0
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		status(http.StatusOK, pages[min(n, 1)])(w, r)
		n++
	})
	src, err := newIndex(t, s.srv.URL, secrets{keyRef: "k"}).Sources(context.Background())
	if err != nil || len(src) != 2 || src[0].Ref != "/a" || src[1].Ref != "/b" || src[1].Chunks != 2 || src[1].IndexedAt.UnixNano() != 5 {
		t.Fatalf("sources %+v, %v", src, err)
	}
	if n != 2 || !strings.Contains(s.bodies[1], `"offset":2`) {
		t.Fatalf("pages %d: %v", n, s.bodies)
	}
}

func isCode(err error, code errcode.Code) bool {
	c, ok := errcode.As(err)
	return ok && c.Code == code
}

func TestRedirectsAreNeverFollowed(t *testing.T) {
	for _, injected := range []bool{false, true} {
		other := newServer(t, status(http.StatusOK, `{"result":true}`))
		s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.srv.URL+r.URL.Path, http.StatusTemporaryRedirect)
		})
		o := Options{URL: s.srv.URL, APIKey: keyRef, Secrets: secrets{keyRef: "secret-key"}}
		if injected {
			o.HTTP = &http.Client{}
		}
		x, err := New(o)
		if err != nil {
			t.Fatal(err)
		}
		err = x.Forget(context.Background(), ports.KnowledgeRef{Kind: "file", Ref: "/a"})
		wantCode(t, err, errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
		if len(other.bodies) != 0 {
			t.Fatalf("the redirect was followed: %v", other.bodies)
		}
		if injected && o.HTTP.CheckRedirect != nil {
			t.Fatal("the injected client was changed")
		}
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
	version := "1.9.0"
	roots := 0
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			roots++
			status(http.StatusOK, `{"title":"qdrant","version":"`+version+`"}`)(w, r)
		case "/collections/kleia/points/" + metaID:
			status(http.StatusOK, `{"result":{"payload":{"model":"m","dimensions":2}}}`)(w, r)
		default:
			status(http.StatusOK, `{"result":true}`)(w, r)
		}
	})
	x := newIndex(t, s.srv.URL, secrets{keyRef: "k"})
	m := ports.EmbeddingModel{ID: "m", Dimensions: 2}
	if _, err := x.SetModel(context.Background(), m); !isCode(err, errcode.KnowledgeStoreRejected) {
		t.Fatalf("Qdrant 1.9: %v", err)
	}
	version = "1.12.0"
	for range 2 {
		if rebuild, err := x.SetModel(context.Background(), m); err != nil || rebuild {
			t.Fatalf("Qdrant 1.12: %v, %v", rebuild, err)
		}
	}
	if roots != 2 {
		t.Fatalf("the version was read %d times, want once per refusal and once after", roots)
	}
}

func TestSetModelNeverDeletesAForeignCollection(t *testing.T) {
	cases := []struct {
		name, collection string
		deleted          bool
	}{
		{"absent", ``, true},
		{"empty", `{"points_count":0,"config":{"params":{"vectors":{"size":4,"distance":"Dot"}}}}`, true},
		{"Kleia's shape", `{"points_count":3,"config":{"params":{"vectors":{"dense":{"size":4,"distance":"Cosine"}},"sparse_vectors":{"bm25":{"modifier":"idf"}}}}}`, true},
		{"unnamed vector", `{"points_count":3,"config":{"params":{"vectors":{"size":4,"distance":"Cosine"}}}}`, false},
		{"other names", `{"points_count":3,"config":{"params":{"vectors":{"dense":{"size":4,"distance":"Cosine"},"image":{"size":2,"distance":"Dot"}},"sparse_vectors":{"bm25":{}}}}}`, false},
		{"no count", `{"config":{"params":{"vectors":{"image":{"size":4,"distance":"Dot"}}}}}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			deleted := false
			s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/":
					status(http.StatusOK, `{"version":"1.12.0"}`)(w, r)
				case r.Method == http.MethodGet && r.URL.Path == "/collections/kleia" && c.collection != "":
					status(http.StatusOK, `{"result":`+c.collection+`}`)(w, r)
				case r.Method == http.MethodGet:
					status(http.StatusNotFound, `{}`)(w, r)
				case r.Method == http.MethodDelete:
					deleted = true
					status(http.StatusOK, `{"result":true}`)(w, r)
				default:
					status(http.StatusOK, `{"result":true}`)(w, r)
				}
			})
			rebuild, err := newIndex(t, s.srv.URL, secrets{keyRef: "k"}).SetModel(context.Background(), ports.EmbeddingModel{ID: "m", Dimensions: 4})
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

func TestCheckOnlyReadsAndMapsEachFailure(t *testing.T) {
	kleia := `{"points_count":3,"config":{"params":{"vectors":{"dense":{"size":4,"distance":"Cosine"}},"sparse_vectors":{"bm25":{"modifier":"idf"}}}}}`
	foreign := `{"points_count":1,"config":{"params":{"vectors":{"image":{"size":4,"distance":"Dot"}}}}}`
	cases := []struct {
		name, version, collection string
		status                    int
		code                      errcode.Code
	}{
		{"absent collection", "1.12.0", "", 0, ""},
		{"Kleia's collection", "1.12.0", kleia, 0, ""},
		{"foreign collection", "1.12.0", foreign, 0, errcode.KnowledgeStoreForeignCollection},
		{"old server", "1.9.0", "", 0, errcode.KnowledgeStoreRejected},
		{"refused key", "1.12.0", "", http.StatusUnauthorized, errcode.KnowledgeStoreUnauthorized},
		{"server error", "1.12.0", "", http.StatusBadGateway, errcode.KnowledgeStoreUnreachable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			log := captureLog(t)
			s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method != http.MethodGet:
					t.Errorf("the check wrote: %s %s", r.Method, r.URL)
					status(http.StatusOK, `{"result":true}`)(w, r)
				case r.URL.Path == "/":
					status(http.StatusOK, `{"version":"`+c.version+`"}`)(w, r)
				case c.status != 0:
					status(c.status, `{}`)(w, r)
				case c.collection != "":
					status(http.StatusOK, `{"result":`+c.collection+`}`)(w, r)
				default:
					status(http.StatusNotFound, `{}`)(w, r)
				}
			})
			err := newIndex(t, s.srv.URL, secrets{keyRef: "secret-key"}).Check(context.Background())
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
	s := newServer(t, status(http.StatusOK, `{}`))
	s.srv.Close()
	wantCode(t, newIndex(t, s.srv.URL, secrets{keyRef: "k"}).Check(context.Background()), errcode.KnowledgeStoreUnreachable, ports.ErrKnowledgeStoreUnreachable)
}

func TestRejectedRequestDropsTheCachedModel(t *testing.T) {
	s := newServer(t, status(http.StatusBadRequest, `{}`))
	x := newIndex(t, s.srv.URL, secrets{keyRef: "k"})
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
	x.remember(m)
	u := newServer(t, status(http.StatusServiceUnavailable, `{}`))
	y := newIndex(t, u.srv.URL, secrets{keyRef: "k"})
	y.remember(m)
	if _, err := y.Search(ctx, ports.KnowledgeQuery{Vector: []float32{1}}); !isCode(err, errcode.KnowledgeStoreUnreachable) {
		t.Fatalf("search: %v", err)
	}
	if got, ok := y.cachedModel(); !ok || got != m {
		t.Fatal("an unreachable server drops the cached model")
	}
}

// The page of a chunk (ADR 0066) is a payload field, written when there is
// one and read back with the hit.
func TestPageIsAPayloadFieldReadBack(t *testing.T) {
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/points/query") {
			status(http.StatusOK, `{"result":{"points":[{"score":1,"payload":{"kind":"file","ref":"/a.pdf","ord":1,"text":"b","page":2}}]}}`)(w, r)
			return
		}
		status(http.StatusOK, `{"result":{}}`)(w, r)
	})
	x := newIndex(t, s.srv.URL, secrets{keyRef: "k"})
	x.remember(ports.EmbeddingModel{ID: "m", Dimensions: 1})
	chunks := []ports.KnowledgeChunk{{Text: "a", Vector: []float32{1}}, {Text: "b", Vector: []float32{1}, Meta: ports.KnowledgeMeta{Page: 2}}}
	if err := x.Upsert(context.Background(), ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a.pdf"}}, chunks); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(s.bodies, "\n")
	if strings.Count(all, `"page":`) != 1 || !strings.Contains(all, `"page":2`) {
		t.Fatalf("the page is not the payload of the paged chunk only: %s", all)
	}
	hits, err := x.Search(context.Background(), ports.KnowledgeQuery{Vector: []float32{1}})
	if err != nil || len(hits) != 1 || hits[0].Meta.Page != 2 {
		t.Fatalf("hits %+v, %v", hits, err)
	}
}

// The references a clause excludes (ADR 0066) are a must_not of the
// clause, on each prefetch: the candidates are outside them before fusion.
func TestExceptRefsAreAMustNotOfEachPrefetch(t *testing.T) {
	q := ports.KnowledgeQuery{Text: "hotel", Vector: []float32{1}, Filter: &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{
		{Kind: ports.KnowledgeConversation, ExceptRefs: []string{"conv-1"}},
	}}}
	raw, err := json.Marshal(searchQuery(q, 3, 20))
	if err != nil {
		t.Fatal(err)
	}
	const except = `"must_not":[{"key":"ref","match":{"any":["conv-1"]}}]`
	if strings.Count(string(raw), except) != 2 || !strings.Contains(string(raw), `"fusion":"rrf"`) {
		t.Fatalf("query %s: the excluded reference is not filtered out of each prefetch", raw)
	}
}

// The chapter of a chunk (ADR 0067) is a payload field, written when there
// is one and read back with the hit.
func TestChapterIsAPayloadFieldReadBack(t *testing.T) {
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/points/query") {
			status(http.StatusOK, `{"result":{"points":[{"score":1,"payload":{"kind":"file","ref":"/a.epub","ord":1,"text":"b","chapter":"Arrival"}}]}}`)(w, r)
			return
		}
		status(http.StatusOK, `{"result":{}}`)(w, r)
	})
	x := newIndex(t, s.srv.URL, secrets{keyRef: "k"})
	x.remember(ports.EmbeddingModel{ID: "m", Dimensions: 1})
	chunks := []ports.KnowledgeChunk{{Text: "a", Vector: []float32{1}}, {Text: "b", Vector: []float32{1}, Meta: ports.KnowledgeMeta{Chapter: "Arrival"}}}
	if err := x.Upsert(context.Background(), ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a.epub"}}, chunks); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(s.bodies, "\n")
	if strings.Count(all, `"chapter":`) != 1 || !strings.Contains(all, `"chapter":"Arrival"`) {
		t.Fatalf("the chapter is not the payload of the book's chunk only: %s", all)
	}
	hits, err := x.Search(context.Background(), ports.KnowledgeQuery{Vector: []float32{1}})
	if err != nil || len(hits) != 1 || hits[0].Meta.Chapter != "Arrival" {
		t.Fatalf("hits %+v, %v", hits, err)
	}
}

// TestFoldersOfOldAndNewPoints: a chunk point written before folders were
// multi-valued holds one string; a newer one an array (ADR 0068).
func TestFoldersOfOldAndNewPoints(t *testing.T) {
	s := newServer(t, status(http.StatusOK, `{"result":{"points":[
		{"score":2,"payload":{"kind":"email","ref":"a","text":"x","folder":"INBOX"}},
		{"score":1,"payload":{"kind":"email","ref":"b","text":"y","folder":["INBOX","Work"],"sender_domain":"corp.example"}},
		{"score":0,"payload":{"kind":"file","ref":"c","text":"z"}}]}}`))
	hits, err := newIndex(t, s.srv.URL, secrets{keyRef: "k"}).Search(context.Background(), ports.KnowledgeQuery{Text: "x"})
	if err != nil || len(hits) != 3 {
		t.Fatalf("hits %+v, %v", hits, err)
	}
	if !slices.Equal(hits[0].Meta.Folders, []string{"INBOX"}) || !slices.Equal(hits[1].Meta.Folders, []string{"INBOX", "Work"}) ||
		hits[1].Meta.SenderDomain != "corp.example" || hits[2].Meta.Folders != nil {
		t.Fatalf("metadata %+v", hits)
	}
	var f folders
	if err := json.Unmarshal([]byte(`{"no":"folder"}`), &f); err == nil {
		t.Fatal("an object read as folders")
	}
}
