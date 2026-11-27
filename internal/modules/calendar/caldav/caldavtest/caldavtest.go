// Package caldavtest is an in-memory CalDAV server over TLS on loopback,
// for the tests of calendar/caldav and the acceptance scenarios: the
// go-webdav CalDAV handler on a backend of one user, behind HTTP basic
// authentication, that honours If-Match and If-None-Match on PUT and
// DELETE. It ignores the time range of a query: the client expands
// locally. Nothing reaches the network.
package caldavtest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	goical "github.com/emersion/go-ical"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/caldav"
)

// Paths of the server's one user.
const (
	Principal = "/alice/"
	Home      = "/alice/calendars/"
)

// Request is one request the server answered.
type Request struct {
	Method, Path, IfMatch, IfNoneMatch string
	// Expand: a REPORT that asked the server to expand recurrences.
	Expand bool
}

// Server is the fake CalDAV server.
type Server struct {
	*httptest.Server
	User, Password string

	mu        sync.Mutex
	calendars map[string]caldav.Calendar
	objects   map[string]object // by path
	seq       int
	requests  []Request
	// Redirects answers a path with a redirection to its URL.
	Redirects map[string]string
	// WeakETags answers the ETag headers as weak ones (W/"…"), as a
	// proxy that compresses does.
	WeakETags bool
}

// weakWriter answers the ETag header of the handler as a weak one.
type weakWriter struct {
	http.ResponseWriter
	done bool
}

func (w *weakWriter) WriteHeader(status int) {
	if !w.done {
		w.done = true
		if v := w.Header().Get("ETag"); v != "" && !strings.HasPrefix(v, "W/") {
			w.Header().Set("ETag", "W/"+v)
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *weakWriter) Write(b []byte) (int, error) {
	if !w.done {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b) //nolint:wrapcheck // the test server's writer
}

type object struct {
	data    []byte
	etag    string
	modTime time.Time
}

// New starts a server of user and password with no calendar.
func New(user, password string) *Server {
	s := &Server{User: user, Password: password, calendars: map[string]caldav.Calendar{}, objects: map[string]object{}, Redirects: map[string]string{}}
	h := &caldav.Handler{Backend: backend{s}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.serve(h, w, r)
	}))
	return s
}

func (s *Server) serve(h http.Handler, w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	r.Body = io.NopCloser(bytes.NewReader(body))
	s.mu.Lock()
	s.requests = append(s.requests, Request{
		Method: r.Method, Path: r.URL.Path, IfMatch: r.Header.Get("If-Match"), IfNoneMatch: r.Header.Get("If-None-Match"),
		Expand: r.Method == "REPORT" && bytes.Contains(body, []byte("expand")),
	})
	to, redirect := s.Redirects[r.URL.Path]
	weak := s.WeakETags
	s.mu.Unlock()
	if weak {
		w = &weakWriter{ResponseWriter: w}
	}
	if redirect {
		http.Redirect(w, r, to, http.StatusTemporaryRedirect)
		return
	}
	user, password, ok := r.BasicAuth()
	if !ok || user != s.User || password != s.Password {
		w.Header().Set("WWW-Authenticate", `Basic realm="caldavtest"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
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
}

// AddCalendar adds the calendar collection name under the home set.
func (s *Server) AddCalendar(name, display string, readOnly bool) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := Home + name + "/"
	s.calendars[p] = caldav.Calendar{Path: p, Name: display, ReadOnly: readOnly, SupportedComponentSet: []string{goical.CompEvent}}
	return p
}

// Put stores an iCalendar resource at p, as another client would: a new
// ETag.
func (s *Server) Put(p, ics string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.store(p, []byte(strings.ReplaceAll(strings.ReplaceAll(ics, "\r\n", "\n"), "\n", "\r\n")))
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

// Objects are the paths of the resources of a calendar, sorted.
func (s *Server) Objects(cal string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for p := range s.objects {
		if path.Dir(p)+"/" == cal {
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

func (b backend) CalendarHomeSetPath(context.Context) (string, error) { return Home, nil }

func (b backend) CreateCalendar(context.Context, *caldav.Calendar) error {
	return httpError(http.StatusForbidden, errors.New("no new calendar"))
}

func (b backend) ListCalendars(context.Context) ([]caldav.Calendar, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	out := make([]caldav.Calendar, 0, len(b.s.calendars))
	for _, c := range b.s.calendars {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func (b backend) GetCalendar(_ context.Context, p string) (*caldav.Calendar, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	c, ok := b.s.calendars[dir(p)]
	if !ok {
		return nil, notFound("no calendar")
	}
	return &c, nil
}

func dir(p string) string { return strings.TrimSuffix(p, "/") + "/" }

func (o object) calendarObject(p string) (*caldav.CalendarObject, error) {
	cal, err := goical.NewDecoder(bytes.NewReader(o.data)).Decode()
	if err != nil {
		return nil, fmt.Errorf("caldavtest: %w", err)
	}
	return &caldav.CalendarObject{Path: p, ModTime: o.modTime, ContentLength: int64(len(o.data)), ETag: o.etag, Data: cal}, nil
}

func (b backend) GetCalendarObject(_ context.Context, p string, _ *caldav.CalendarCompRequest) (*caldav.CalendarObject, error) {
	b.s.mu.Lock()
	o, ok := b.s.objects[p]
	b.s.mu.Unlock()
	if !ok {
		return nil, notFound("no object")
	}
	return o.calendarObject(p)
}

func (b backend) ListCalendarObjects(_ context.Context, p string, _ *caldav.CalendarCompRequest) ([]caldav.CalendarObject, error) {
	var out []caldav.CalendarObject
	for _, op := range b.s.Objects(dir(p)) {
		b.s.mu.Lock()
		o := b.s.objects[op]
		b.s.mu.Unlock()
		co, err := o.calendarObject(op)
		if err != nil {
			return nil, err
		}
		out = append(out, *co)
	}
	return out, nil
}

func (b backend) QueryCalendarObjects(ctx context.Context, p string, _ *caldav.CalendarQuery) ([]caldav.CalendarObject, error) {
	return b.ListCalendarObjects(ctx, p, nil)
}

func (b backend) PutCalendarObject(_ context.Context, p string, cal *goical.Calendar, opts *caldav.PutCalendarObjectOptions) (*caldav.CalendarObject, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	if _, ok := b.s.calendars[path.Dir(p)+"/"]; !ok {
		return nil, httpError(http.StatusConflict, errors.New("no calendar"))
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
	var buf bytes.Buffer
	if err := goical.NewEncoder(&buf).Encode(cal); err != nil {
		return nil, httpError(http.StatusBadRequest, err)
	}
	o := b.s.store(p, buf.Bytes())
	return &caldav.CalendarObject{Path: p, ETag: o.etag, ModTime: o.modTime}, nil
}

func (b backend) DeleteCalendarObject(_ context.Context, p string) error {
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
