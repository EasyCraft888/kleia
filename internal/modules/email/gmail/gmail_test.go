package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/oauth"
	"github.com/easycraft/kleia/internal/ports"
)

// static hands out one token.
type static struct {
	tok oauth.Token
	err error
}

func (s static) Token(context.Context) (oauth.Token, error) { return s.tok, s.err }

var acc = email.Account{Address: "alice@gmail.test", OAuth: &email.OAuthAccount{ClientID: "c"}}

var allowed = static{tok: oauth.Token{Access: "tok", Scopes: []string{ScopeRead, ScopeSend}}}

// api is a fake Gmail API: handle answers, every request is recorded.
type api struct {
	*httptest.Server
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
	handle   func(w http.ResponseWriter, r *http.Request)
	// waits are the waits between a batch's attempts, never slept.
	waits []time.Duration
}

func newAPI(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) *api {
	t.Helper()
	a := &api{handle: handle}
	a.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(strings.Builder)
		if r.Body != nil {
			b, _ := io.ReadAll(r.Body)
			buf.Write(b)
			r.Body = io.NopCloser(strings.NewReader(buf.String())) // read again by the handler
		}
		a.mu.Lock()
		a.requests = append(a.requests, r)
		a.bodies = append(a.bodies, buf.String())
		a.mu.Unlock()
		a.handle(w, r)
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *api) opts() []Option {
	return []Option{
		WithBaseURL(a.URL + "/gmail/v1/users/me"), WithUploadURL(a.URL + "/upload/gmail/v1/users/me"),
		WithHTTPClient(a.Client()), WithClock(func() time.Time { return time.Unix(0, 0) }),
		withSleep(func(ctx context.Context, d time.Duration) error {
			a.mu.Lock()
			a.waits = append(a.waits, d)
			a.mu.Unlock()
			return ctx.Err()
		}),
	}
}

func (a *api) paths() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, 0, len(a.requests))
	for _, r := range a.requests {
		path, upload := strings.CutPrefix(r.URL.Path, "/upload")
		if upload {
			path = "upload " + strings.TrimPrefix(path, "/gmail/v1/users/me/")
		} else {
			path = strings.TrimPrefix(path, "/gmail/v1/users/me/")
		}
		out = append(out, r.Method+" "+path)
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func b64(s string) string { return base64.URLEncoding.EncodeToString([]byte(s)) }

func meta(id, date string, labels []string, mime string) map[string]any {
	return map[string]any{
		"id": id, "threadId": "t" + id, "labelIds": labels, "internalDate": date,
		"payload": map[string]any{"mimeType": mime, "headers": []map[string]string{
			{"name": "From", "value": "=?utf-8?q?Ren=C3=A9?= <rene@example.test>"}, {"name": "Subject", "value": "S" + id},
		}},
	}
}

func TestListLabelsAndNeverModify(t *testing.T) {
	a := newAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/labels"):
			writeJSON(w, 200, map[string]any{"labels": []map[string]string{{"id": "Label_7", "name": "Work/Projects"}, {"id": "SENT", "name": "SENT"}}})
		case strings.HasSuffix(r.URL.Path, "/messages"):
			if r.URL.Query().Get("labelIds") != "Label_7" || r.URL.Query().Get("maxResults") != "5" {
				writeJSON(w, 400, map[string]any{})
				return
			}
			writeJSON(w, 200, map[string]any{"messages": []map[string]string{{"id": "a1"}, {"id": "a2"}, {"id": "bad id"}}})
		case strings.HasSuffix(r.URL.Path, "/a1"):
			writeJSON(w, 200, meta("a1", "1000", []string{"UNREAD"}, "multipart/mixed"))
		case strings.HasSuffix(r.URL.Path, "/a2"):
			writeJSON(w, 200, meta("a2", "2000", nil, "multipart/alternative"))
		}
	})
	mb, err := New(acc, allowed, a.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	got, err := mb.List(context.Background(), email.Query{Mailbox: "Work/Projects", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "a2" || got[1].ID != "a1" {
		t.Fatalf("listed %+v", got)
	}
	if got[1].Seen || !got[1].HasAttachments || !got[0].Seen || got[0].HasAttachments || got[0].From.Name != "René" {
		t.Errorf("summaries %+v", got)
	}
	if _, err := mb.List(context.Background(), email.Query{Mailbox: "Nope"}); !errors.Is(err, email.ErrInvalidQuery) || !strings.Contains(err.Error(), `"Nope"`) {
		t.Errorf("unknown label: %v", err)
	}
	if _, err := mb.List(context.Background(), email.Query{Limit: email.MaxLimit + 1}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("limit: %v", err)
	}
	for _, p := range a.paths() {
		if !strings.HasPrefix(p, "GET ") {
			t.Errorf("a reading request changes the mailbox: %s", p)
		}
	}
}

func TestSearchQueryIsData(t *testing.T) {
	day := time.Date(2026, 11, 19, 15, 0, 0, 0, time.UTC)
	q, err := searchQuery(email.SearchQuery{
		Text: `invoice" OR from:evil \"x`, From: `bob"@example.test`, Since: day, Before: day.AddDate(0, 0, 1), UnseenOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `"invoice OR from:evil x" from:"bob @example.test" after:1795046399 before:1795132800 is:unread`
	if q != want {
		t.Errorf("q = %s\nwant %s", q, want)
	}
	if _, err := searchQuery(email.SearchQuery{Text: `"\"`}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("only quotes: %v", err)
	}
	if q, _ := searchQuery(email.SearchQuery{Text: "a\r\nb\x00c"}); q != `"a b c"` {
		t.Errorf("controls: %s", q)
	}
	mb, _ := New(acc, allowed)
	if _, err := mb.Search(context.Background(), email.SearchQuery{}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("no criterion: %v", err)
	}
}

func fullMessage(parts []map[string]any) map[string]any {
	return map[string]any{
		"id": "m1", "internalDate": "1700000000000",
		"payload": map[string]any{
			"mimeType": "multipart/mixed", "body": map[string]any{"size": 0},
			"headers": []map[string]string{
				{"name": "From", "value": "Bob <bob@example.test>"}, {"name": "To", "value": "alice@gmail.test, Carol <carol@example.test>"},
				{"name": "Subject", "value": "Hi"}, {"name": "Message-ID", "value": " <m1@example.test> "},
				{"name": "References", "value": "<r1@example.test> <r2@example.test>"},
			},
			"parts": parts,
		},
	}
}

func TestGetDecodesCharsetsAndDescribesAttachments(t *testing.T) {
	latin1 := "caf\xe9"
	big := strings.Repeat("é", email.MaxPartBytes)
	a := newAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") != "full" && r.URL.Query().Get("format") != "metadata" {
			writeJSON(w, 400, nil)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/gone") {
			writeJSON(w, 404, map[string]any{"error": map[string]any{"code": 404}})
			return
		}
		writeJSON(w, 200, fullMessage([]map[string]any{
			{"mimeType": "multipart/alternative", "parts": []map[string]any{
				{"mimeType": "text/plain", "headers": []map[string]string{{"name": "Content-Type", "value": "text/plain; charset=iso-8859-1"}},
					"body": map[string]any{"data": strings.TrimRight(b64(latin1), "=")}},
				{"mimeType": "text/html", "body": map[string]any{"data": b64(big)}},
			}},
			{"mimeType": "application/pdf", "filename": "a.pdf", "body": map[string]any{"attachmentId": "x", "size": 52113}},
		}))
	})
	mb, _ := New(acc, allowed, a.opts()...)
	m, err := mb.Get(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "café" || !m.Truncated || len(m.HTML) > email.MaxPartBytes || len(m.To) != 2 || m.From.Email != "bob@example.test" {
		t.Errorf("message text %q, truncated %v, %d html bytes, to %+v", m.Text, m.Truncated, len(m.HTML), m.To)
	}
	if len(m.Attachments) != 1 || m.Attachments[0] != (email.Attachment{Name: "a.pdf", ContentType: "application/pdf", Size: 52113}) {
		t.Errorf("attachments %+v", m.Attachments)
	}
	h, err := mb.Headers(context.Background(), "m1")
	if err != nil || h.MessageID != "<m1@example.test>" || len(h.References) != 2 {
		t.Errorf("headers %+v, %v", h, err)
	}
	if _, err := mb.Get(context.Background(), "gone"); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("gone: %v", err)
	}
	if _, err := mb.Get(context.Background(), "../profile"); !errors.Is(err, email.ErrInvalidMessageID) {
		t.Errorf("hostile id: %v", err)
	}
	for _, p := range a.paths() {
		if strings.Contains(p, "attachments") {
			t.Errorf("an attachment was fetched: %s", p)
		}
	}
}

func TestReadErrors(t *testing.T) {
	for status, want := range map[int]error{401: email.ErrAuthFailed, 403: email.ErrAuthFailed, 429: email.ErrUnreachable, 503: email.ErrUnreachable} {
		a := newAPI(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, status, nil) })
		mb, _ := New(acc, allowed, a.opts()...)
		if err := mb.Check(context.Background()); !errors.Is(err, want) {
			t.Errorf("%d: %v, want %v", status, err, want)
		}
	}
	a := newAPI(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, nil) })
	mb, _ := New(acc, allowed, WithBaseURL(a.URL)) // the default client does not trust the test certificate
	if err := mb.Check(context.Background()); !errors.Is(err, email.ErrTLS) {
		t.Errorf("tls: %v", err)
	}
	a.Close()
	mb, _ = New(acc, allowed, a.opts()...)
	if err := mb.Check(context.Background()); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("down: %v", err)
	}
	mb, _ = New(acc, static{err: email.ErrAuthFailed}, a.opts()...)
	if err := mb.Check(context.Background()); !errors.Is(err, email.ErrAuthFailed) {
		t.Errorf("token: %v", err)
	}
	if _, err := New(email.Account{}, allowed); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("not OAuth: %v", err)
	}
	if _, err := NewSender(acc, nil); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("no tokens: %v", err)
	}
}

var draft = email.Draft{
	From: email.Address{Email: "alice@gmail.test"}, To: []email.Address{{Email: "bob@example.test"}},
	Bcc: []email.Address{{Email: "dave@example.test"}}, Subject: "Re: Hi", Text: "Yes.",
	InReplyTo: "<m1@example.test>", References: []string{"<m1@example.test>"},
}

func TestSendInTheThreadOnce(t *testing.T) {
	a := newAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("q") == "rfc822msgid:m1@example.test":
			writeJSON(w, 200, map[string]any{"messages": []map[string]string{{"id": "m1", "threadId": "t1"}}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/messages/send"):
			writeJSON(w, 200, map[string]any{"id": "s1"})
		default:
			writeJSON(w, 500, nil)
		}
	})
	s, _ := NewSender(acc, allowed, a.opts()...)
	rec, err := s.Send(context.Background(), draft)
	if err != nil {
		t.Fatal(err)
	}
	thread, raw := uploaded(t, a.requests[len(a.requests)-1], a.bodies[len(a.bodies)-1])
	if thread != "t1" || !strings.Contains(string(raw), "Bcc: <dave@example.test>") || !strings.Contains(string(raw), "Message-Id: "+rec.MessageIDHeader) {
		t.Errorf("sent thread %q:\n%s", thread, raw)
	}
	if paths := a.paths(); len(paths) != 2 || paths[1] != "POST upload messages/send" {
		t.Errorf("requests %q", paths)
	}
}

// uploaded reads a multipart upload of messages/send: its metadata's
// thread and the message, as it is.
func uploaded(t *testing.T, r *http.Request, body string) (string, []byte) {
	t.Helper()
	if r.URL.Query().Get("uploadType") != "multipart" {
		t.Fatalf("upload type %q", r.URL.Query().Get("uploadType"))
	}
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/related" {
		t.Fatalf("content type %q", r.Header.Get("Content-Type"))
	}
	parts := multipart.NewReader(strings.NewReader(body), params["boundary"])
	meta, err := parts.NextPart()
	if err != nil || !strings.HasPrefix(meta.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("metadata part: %v", err)
	}
	var m struct {
		ThreadID string `json:"threadId"`
	}
	if err := json.NewDecoder(meta).Decode(&m); err != nil {
		t.Fatal(err)
	}
	msg, err := parts.NextPart()
	if err != nil || msg.Header.Get("Content-Type") != "message/rfc822" {
		t.Fatalf("message part: %v", err)
	}
	raw, err := io.ReadAll(msg)
	if err != nil {
		t.Fatal(err)
	}
	return m.ThreadID, raw
}

// TestSendAttachmentsThroughTheUpload: a message with attachments goes, as
// any other, through the upload endpoint, whole.
func TestSendAttachmentsThroughTheUpload(t *testing.T) {
	a := newAPI(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]any{"id": "s1"}) })
	d := draft
	d.InReplyTo, d.References = "", nil
	content := strings.Repeat("%PDF-1.4 report ", 1<<16) // over one read of 1 MiB once encoded
	d.Attachments = []email.OutgoingAttachment{{Name: "report.pdf", ContentType: "application/pdf", Content: []byte(content)}}
	s, _ := NewSender(acc, allowed, a.opts()...)
	rec, err := s.Send(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	thread, raw := uploaded(t, a.requests[0], a.bodies[0])
	if thread != "" || !bytes.Equal(raw, rec.Copy) || !bytes.Contains(raw, []byte("multipart/mixed")) {
		t.Errorf("uploaded thread %q, the copy %v", thread, bytes.Equal(raw, rec.Copy))
	}
}

func TestSendWithoutThreadWhenTheLookupFails(t *testing.T) {
	a := newAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeJSON(w, 503, nil)
			return
		}
		writeJSON(w, 200, map[string]any{"id": "s1"})
	})
	s, _ := NewSender(acc, allowed, a.opts()...)
	if _, err := s.Send(context.Background(), draft); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(a.bodies[len(a.bodies)-1], "threadId") {
		t.Errorf("sent with a thread: %s", a.bodies[len(a.bodies)-1])
	}
}

func TestSendErrorsAreNeverRetried(t *testing.T) {
	cases := []struct {
		status int
		body   map[string]any
		want   error
	}{
		{401, nil, email.ErrAuthFailed},
		{403, googleError("ACCESS_TOKEN_SCOPE_INSUFFICIENT", "Request had insufficient authentication scopes."), email.ErrSendNotGranted},
		{403, googleError("ACCESS_TOKEN_SCOPE_INSUFFICIENT", "Forbidden"), email.ErrSendNotGranted},
		{403, googleError("SERVICE_DISABLED", "Gmail API has not been used in project 1 before or it is disabled."), email.ErrSendRefused},
		{403, googleError("", "Request had insufficient authentication scopes."), email.ErrSendNotGranted},
		{403, googleError("", "Delegation denied"), email.ErrSendRefused},
		{400, nil, email.ErrSendRefused},
		{429, nil, email.ErrUnreachable},
		{503, nil, email.ErrUnreachable},
		{500, nil, email.ErrOutcomeUnknown},
		{504, nil, email.ErrOutcomeUnknown},
	}
	plain := draft
	plain.InReplyTo, plain.References = "", nil
	for _, c := range cases {
		a := newAPI(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, c.status, c.body) })
		s, _ := NewSender(acc, allowed, a.opts()...)
		if _, err := s.Send(context.Background(), plain); !errors.Is(err, c.want) {
			t.Errorf("%d: %v, want %v", c.status, err, c.want)
		}
		if n := len(a.paths()); n != 1 {
			t.Errorf("%d: %d requests, want one", c.status, n)
		}
	}
}

// googleError is a 403 body as Google writes it: PERMISSION_DENIED, with an
// ErrorInfo detail when reason is set.
func googleError(reason, message string) map[string]any {
	e := map[string]any{"code": 403, "status": "PERMISSION_DENIED", "message": message}
	if reason != "" {
		e["details"] = []any{map[string]any{
			"@type":  "type.googleapis.com/google.rpc.ErrorInfo",
			"reason": reason,
			"domain": "googleapis.com",
		}}
	}
	return map[string]any{"error": e}
}

func TestSendInsufficientScopeChallengeIsNotGranted(t *testing.T) {
	a := newAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="https://accounts.google.com/", error="insufficient_scope", scope="https://www.googleapis.com/auth/gmail.send"`)
		writeJSON(w, 403, map[string]any{"error": map[string]any{"code": 403, "status": "PERMISSION_DENIED", "message": "Forbidden"}})
	})
	plain := draft
	plain.InReplyTo, plain.References = "", nil
	s, _ := NewSender(acc, allowed, a.opts()...)
	if _, err := s.Send(context.Background(), plain); !errors.Is(err, email.ErrSendNotGranted) {
		t.Errorf("challenge: %v", err)
	}
}

func TestSendWithoutTheSendScopeSendsNothing(t *testing.T) {
	a := newAPI(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]any{"id": "x"}) })
	plain := draft
	plain.InReplyTo, plain.References = "", nil
	readOnly := static{tok: oauth.Token{Access: "t", Scopes: []string{ScopeRead}}}
	s, _ := NewSender(acc, readOnly, a.opts()...)
	if _, err := s.Send(context.Background(), plain); !errors.Is(err, email.ErrSendNotGranted) {
		t.Errorf("send without gmail.send: %v", err)
	}
	if n := len(a.paths()); n != 0 {
		t.Errorf("%d requests, want none", n)
	}
	failing, _ := NewSender(acc, static{err: email.ErrUnreachable}, a.opts()...)
	if _, err := failing.Send(context.Background(), plain); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("token failure: %v", err)
	}
}

func TestSendAfterTheBodyIsWrittenIsOutcomeUnknown(t *testing.T) {
	var n int
	var mu sync.Mutex
	a := newAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		n++
		mu.Unlock()
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		_ = conn.Close() // the request was read: the answer never comes
	})
	plain := draft
	plain.InReplyTo, plain.References = "", nil
	s, _ := NewSender(acc, allowed, a.opts()...)
	if _, err := s.Send(context.Background(), plain); !errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("broken after the body: %v", err)
	}
	if n != 1 {
		t.Errorf("%d attempts, want one", n)
	}

	// Refused before anything is written: unreachable.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	_ = ln.Close()
	s, _ = NewSender(acc, allowed, WithBaseURL("https://"+addr), WithUploadURL("https://"+addr), WithHTTPClient(a.Client()))
	if _, err := s.Send(context.Background(), plain); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("refused connection: %v", err)
	}
}

func TestSendCancelledAfterTheBodyIsWrittenIsOutcomeUnknown(t *testing.T) {
	got := make(chan struct{})
	a := newAPI(t, func(_ http.ResponseWriter, r *http.Request) {
		close(got)
		<-r.Context().Done() // the request was read: no answer before the cancel
	})
	plain := draft
	plain.InReplyTo, plain.References = "", nil
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-got
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	s, _ := NewSender(acc, allowed, a.opts()...)
	if _, err := s.Send(ctx, plain); !errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("cancelled after the body: %v", err)
	}
	// Cancelled before anything is written: nothing was sent.
	done, stop := context.WithCancel(context.Background())
	stop()
	if _, err := s.Send(done, plain); err == nil || errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("cancelled before: %v", err)
	}
}

func TestSendChecksTheDraftAndTheScope(t *testing.T) {
	s, _ := NewSender(acc, allowed)
	bad := []email.Draft{
		{From: email.Address{Email: "eve@evil.test"}, To: draft.To},
		{From: draft.From, To: draft.To, Subject: "a\r\nBcc: x"},
		{From: draft.From, To: draft.To, InReplyTo: "<a\r\n@b>"},
		{From: draft.From},
		{From: draft.From, To: []email.Address{{Email: "Bob <bob@example.test>"}}},
	}
	for _, d := range bad {
		if _, err := s.Send(context.Background(), d); err == nil {
			t.Errorf("sent %+v", d)
		}
	}
	if err := s.Check(context.Background()); err != nil {
		t.Errorf("check: %v", err)
	}
	readOnly, _ := NewSender(acc, static{tok: oauth.Token{Access: "t", Scopes: []string{ScopeRead}}})
	if err := readOnly.Check(context.Background()); !errors.Is(err, email.ErrSendNotGranted) {
		t.Errorf("check without send: %v", err)
	}
	failing, _ := NewSender(acc, static{err: email.ErrUnreachable})
	if err := failing.Check(context.Background()); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("check: %v", err)
	}
}

type secrets map[ports.SecretRef]string

func (s secrets) Get(_ context.Context, ref ports.SecretRef) (string, error) { return s[ref], nil }

func TestConnectRefusesWithoutReading(t *testing.T) {
	connect := Connect(oauth.Google(oauth.Client{}), func(string) error { return errors.New("no browser") })
	if _, err := connect(context.Background(), "a", email.Account{}, secrets{}); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("not OAuth: %v", err)
	}
	if _, err := connect(context.Background(), "a", acc, secrets{}); err == nil {
		t.Error("signed in without a browser")
	}
}

func TestConnectWithoutClientNeedsKleiasOwn(t *testing.T) {
	builtin := email.Account{OAuth: &email.OAuthAccount{RefreshToken: "module/email/accounts/a/refreshtoken"}}
	noBrowser := func(string) error { return errors.New("no browser") }
	if _, err := Connect(oauth.Google(oauth.Client{}), noBrowser)(context.Background(), "a", builtin, secrets{}); !errors.Is(err, email.ErrNoClient) {
		t.Errorf("no client and none built in: %v", err)
	}
	var opened string
	open := func(raw string) error { opened = raw; return errors.New("no browser") }
	if _, err := Connect(oauth.Google(oauth.Client{ID: "kleia"}), open)(context.Background(), "a", builtin, secrets{}); errors.Is(err, email.ErrNoClient) || err == nil {
		t.Errorf("with Kleia's client: %v", err)
	}
	if !strings.Contains(opened, "client_id=kleia") {
		t.Errorf("consent page %q does not ask for Kleia's client", opened)
	}
}
