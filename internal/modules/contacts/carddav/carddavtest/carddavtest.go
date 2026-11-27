// Package carddavtest is an in-memory CardDAV server over TLS on
// loopback, for the tests of contacts/carddav and the acceptance
// scenarios: the go-webdav CardDAV handler on a backend of one user,
// behind HTTP basic authentication, that honours If-Match and
// If-None-Match on PUT and DELETE, and the filters of an
// addressbook-query. Nothing reaches the network.
package carddavtest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	govcard "github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"
)

// Paths of the server's one user.
const (
	Principal = "/alice/"
	Home      = "/alice/contacts/"
)

// Request is one request the server answered.
type Request struct {
	Method, Path, IfMatch, IfNoneMatch string
}

// Server is the fake CardDAV server.
type Server struct {
	*httptest.Server
	User, Password string

	mu       sync.Mutex
	books    map[string]carddav.AddressBook
	objects  map[string]object // by path
	seq      int
	requests []Request
	// Redirects answers a path with a 307 redirection to its URL.
	Redirects map[string]string
	moves     map[string]move
	// WeakETags answers every ETag as a weak one: W/"…".
	WeakETags bool
	// NoETagOnGet answers a GET without its ETag header.
	NoETagOnGet bool
}

// move is a redirection of Redirect.
type move struct {
	to      string
	status  int
	methods []string
}

// Redirect answers the requests to from with a redirection of status to
// to (a path or a URL), for the given methods only, or every method.
func (s *Server) Redirect(from, to string, status int, methods ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.moves[from] = move{to: to, status: status, methods: methods}
}

type object struct {
	data    []byte
	etag    string
	modTime time.Time
}

// New starts a server of user and password with no address book.
func New(user, password string) *Server {
	s := &Server{User: user, Password: password, books: map[string]carddav.AddressBook{}, objects: map[string]object{}, Redirects: map[string]string{}, moves: map[string]move{}}
	h := &carddav.Handler{Backend: backend{s}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.serve(h, w, r)
	}))
	return s
}

func (s *Server) serve(h http.Handler, w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, Request{
		Method: r.Method, Path: r.URL.Path, IfMatch: r.Header.Get("If-Match"), IfNoneMatch: r.Header.Get("If-None-Match"),
	})
	to, redirect := s.Redirects[r.URL.Path]
	m, moved := s.moves[r.URL.Path]
	weak, noETag := s.WeakETags, s.NoETagOnGet
	s.mu.Unlock()
	if redirect {
		http.Redirect(w, r, to, http.StatusTemporaryRedirect)
		return
	}
	if moved && (len(m.methods) == 0 || slices.Contains(m.methods, r.Method)) {
		http.Redirect(w, r, m.to, m.status)
		return
	}
	user, password, ok := r.BasicAuth()
	if !ok || user != s.User || password != s.Password {
		w.Header().Set("WWW-Authenticate", `Basic realm="carddavtest"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if weak || noETag {
		w = &etags{ResponseWriter: w, weak: weak, drop: noETag && r.Method == http.MethodGet}
	}
	if r.Method == http.MethodPut && weak {
		// A weak ETag never matches If-Match (RFC 9110 § 13.1.1): the
		// server compares the tag the client sent back as it is.
		r.Header.Set("If-Match", strings.TrimPrefix(r.Header.Get("If-Match"), "W/"))
	}
	if r.Method == http.MethodGet {
		// The card as it was stored, byte for byte.
		s.mu.Lock()
		o, found := s.objects[r.URL.Path]
		s.mu.Unlock()
		if found {
			w.Header().Set("Content-Type", govcard.MIMEType)
			w.Header().Set("ETag", strconv.Quote(o.etag))
			_, _ = w.Write(o.data)
			return
		}
	}
	if r.Method == http.MethodPut {
		// The card is stored as it was sent, as a server stores it.
		raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		r = r.WithContext(context.WithValue(r.Context(), rawKey{}, raw))
	}
	if r.Method == http.MethodDelete {
		if want := r.Header.Get("If-Match"); want != "" {
			s.mu.Lock()
			o, found := s.objects[r.URL.Path]
			s.mu.Unlock()
			if !found || strconv.Quote(o.etag) != want {
				http.Error(w, "precondition failed", http.StatusPreconditionFailed)
				return
			}
		}
	}
	h.ServeHTTP(w, r)
	if e, ok := w.(*etags); ok {
		e.flush()
	}
}

// etags rewrites the ETags of an answer: weak ones, or none.
type etags struct {
	http.ResponseWriter
	weak, drop bool
	wrote      bool
	buf        *bytes.Buffer
	status     int
}

func (e *etags) WriteHeader(status int) {
	if e.wrote {
		return
	}
	e.wrote = true
	h := e.Header()
	if tag := h.Get("ETag"); tag != "" {
		switch {
		case e.drop:
			h.Del("ETag")
		case e.weak:
			h.Set("ETag", "W/"+tag)
		}
	}
	if e.weak && status == http.StatusMultiStatus {
		e.buf, e.status = &bytes.Buffer{}, status
		h.Del("Content-Length")
		return
	}
	e.ResponseWriter.WriteHeader(status)
}

func (e *etags) Write(b []byte) (int, error) {
	if !e.wrote {
		e.WriteHeader(http.StatusOK)
	}
	if e.buf != nil {
		return e.buf.Write(b) //nolint:wrapcheck // a buffer
	}
	return e.ResponseWriter.Write(b) //nolint:wrapcheck // the answer
}

// weakGetETag is the start of a getetag property's value.
var weakGetETag = regexp.MustCompile(`(<getetag[^>]*>)(&#34;|")`)

// flush writes a buffered multi-status, its getetag properties weak.
func (e *etags) flush() {
	if e.buf == nil {
		return
	}
	body := weakGetETag.ReplaceAllString(e.buf.String(), "${1}W/${2}")
	e.ResponseWriter.WriteHeader(e.status)
	_, _ = e.ResponseWriter.Write([]byte(body))
}

// AddBook adds the address book name under the home set, and returns its
// path.
func (s *Server) AddBook(name, display string, readOnly bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := Home + name + "/"
	s.books[p] = carddav.AddressBook{
		Path: p, Name: display, ReadOnly: readOnly,
		SupportedAddressData: []carddav.AddressDataType{{ContentType: govcard.MIMEType, Version: "3.0"}, {ContentType: govcard.MIMEType, Version: "4.0"}},
	}
	return p
}

// Put stores a vCard resource at p, as another client would: a new ETag.
func (s *Server) Put(p, vcf string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.store(p, []byte(strings.ReplaceAll(strings.ReplaceAll(vcf, "\r\n", "\n"), "\n", "\r\n")))
}

func (s *Server) store(p string, data []byte) object {
	s.seq++
	o := object{data: data, etag: fmt.Sprintf("etag-%d", s.seq), modTime: time.Unix(int64(s.seq), 0).UTC()}
	s.objects[p] = o
	return o
}

// Object is the resource at p, and whether there is one.
func (s *Server) Object(p string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objects[p]
	return string(o.data), ok
}

// Objects are the paths of the resources of an address book, sorted.
func (s *Server) Objects(book string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for p := range s.objects {
		if path.Dir(p)+"/" == book {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// Requests are the requests answered so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Client is an HTTP client that trusts the server's certificate.
func (s *Server) Client() *http.Client { return s.Server.Client() }

type backend struct{ s *Server }

func notFound(what string) error {
	return httpError(http.StatusNotFound, errors.New(what))
}

func (b backend) CurrentUserPrincipal(context.Context) (string, error) { return Principal, nil }

func (b backend) AddressBookHomeSetPath(context.Context) (string, error) { return Home, nil }

func (b backend) CreateAddressBook(context.Context, *carddav.AddressBook) error {
	return httpError(http.StatusForbidden, errors.New("no new address book"))
}

func (b backend) DeleteAddressBook(context.Context, string) error {
	return httpError(http.StatusForbidden, errors.New("no address book deleted"))
}

func (b backend) ListAddressBooks(context.Context) ([]carddav.AddressBook, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	out := make([]carddav.AddressBook, 0, len(b.s.books))
	for _, ab := range b.s.books {
		out = append(out, ab)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func (b backend) GetAddressBook(_ context.Context, p string) (*carddav.AddressBook, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	ab, ok := b.s.books[dir(p)]
	if !ok {
		return nil, notFound("no address book")
	}
	return &ab, nil
}

func dir(p string) string { return strings.TrimSuffix(p, "/") + "/" }

func (o object) addressObject(p string) (*carddav.AddressObject, error) {
	card, err := govcard.NewDecoder(bytes.NewReader(o.data)).Decode()
	if err != nil {
		return nil, fmt.Errorf("carddavtest: %w", err)
	}
	return &carddav.AddressObject{Path: p, ModTime: o.modTime, ContentLength: int64(len(o.data)), ETag: o.etag, Card: card}, nil
}

func (b backend) GetAddressObject(_ context.Context, p string, _ *carddav.AddressDataRequest) (*carddav.AddressObject, error) {
	b.s.mu.Lock()
	o, ok := b.s.objects[p]
	b.s.mu.Unlock()
	if !ok {
		return nil, notFound("no object")
	}
	return o.addressObject(p)
}

func (b backend) ListAddressObjects(_ context.Context, p string, _ *carddav.AddressDataRequest) ([]carddav.AddressObject, error) {
	var out []carddav.AddressObject
	for _, op := range b.s.Objects(dir(p)) {
		b.s.mu.Lock()
		o := b.s.objects[op]
		b.s.mu.Unlock()
		ao, err := o.addressObject(op)
		if err != nil {
			continue
		}
		out = append(out, *ao)
	}
	return out, nil
}

func (b backend) QueryAddressObjects(ctx context.Context, p string, q *carddav.AddressBookQuery) ([]carddav.AddressObject, error) {
	all, err := b.ListAddressObjects(ctx, p, nil)
	if err != nil {
		return nil, err
	}
	out, err := carddav.Filter(q, all)
	if err != nil {
		return nil, httpError(http.StatusBadRequest, err)
	}
	return out, nil
}

// rawKey is the context key of the text of a PUT.
type rawKey struct{}

func (b backend) PutAddressObject(ctx context.Context, p string, card govcard.Card, opts *carddav.PutAddressObjectOptions) (*carddav.AddressObject, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	ab, ok := b.s.books[path.Dir(p)+"/"]
	if !ok {
		return nil, httpError(http.StatusConflict, errors.New("no address book"))
	}
	if ab.ReadOnly {
		return nil, httpError(http.StatusForbidden, errors.New("read-only"))
	}
	cur, exists := b.s.objects[p]
	if opts != nil && opts.IfNoneMatch.IsWildcard() && exists {
		return nil, httpError(http.StatusPreconditionFailed, errors.New("exists"))
	}
	if opts != nil && opts.IfMatch.IsSet() {
		if ok, err := opts.IfMatch.MatchETag(cur.etag); err != nil || !ok || !exists {
			return nil, httpError(http.StatusPreconditionFailed, errors.New("changed"))
		}
	}
	raw, _ := ctx.Value(rawKey{}).([]byte)
	if raw == nil {
		var buf bytes.Buffer
		if err := govcard.NewEncoder(&buf).Encode(card); err != nil {
			return nil, httpError(http.StatusBadRequest, err)
		}
		raw = buf.Bytes()
	}
	o := b.s.store(p, raw)
	return &carddav.AddressObject{Path: p, ETag: o.etag, ModTime: o.modTime}, nil
}

func (b backend) DeleteAddressObject(_ context.Context, p string) error {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	if _, ok := b.s.objects[p]; !ok {
		return notFound("no object")
	}
	delete(b.s.objects, p)
	return nil
}

// httpError is the status the handler answers for err.
func httpError(status int, err error) error {
	return webdav.NewHTTPError(status, err) //nolint:wrapcheck // the status the handler answers
}
