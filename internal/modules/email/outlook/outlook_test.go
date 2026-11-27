package outlook

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/oauth"
	"github.com/easycraft/kleia/internal/modules/module"
)

// static hands out one token, or fails.
type static struct {
	tok oauth.Token
	err error
}

func (s static) Token(context.Context) (oauth.Token, error) { return s.tok, s.err }

var (
	acc = email.Account{Address: "alice@contoso.test", OAuth: &email.OAuthAccount{
		ClientID: "kleia-entra", Tenant: "common", RefreshToken: "module/email/accounts/office/refreshtoken",
	}}
	allowed = static{tok: oauth.Token{Access: "tok", Scopes: []string{"User.Read", "Mail.Read", "Mail.Send"}}}
	draft   = email.Draft{
		From: email.Address{Name: "Alice", Email: "alice@contoso.test"}, To: []email.Address{{Email: "bob@example.test"}},
		Bcc: []email.Address{{Email: "carol@example.test"}}, Subject: "Hello", Text: "Hi Bob.",
	}
)

// graph is a fake Microsoft Graph: handle answers, every request is
// recorded with its body.
type graph struct {
	*httptest.Server
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
	handle   func(w http.ResponseWriter, r *http.Request)
}

func newGraph(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) *graph {
	t.Helper()
	g := &graph{handle: handle}
	g.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		g.mu.Lock()
		g.requests = append(g.requests, r)
		g.bodies = append(g.bodies, string(body))
		g.mu.Unlock()
		g.handle(w, r)
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *graph) opts() []Option {
	return []Option{WithBaseURL(g.URL + "/v1.0/me"), WithHTTPClient(g.Client())}
}

// request is the i-th request.
func (g *graph) request(i int) *http.Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.requests[i]
}

// body is the body of the i-th request.
func (g *graph) body(i int) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.bodies[i]
}

// calls are the requests as "METHOD /path?query", the base cut.
func (g *graph) calls() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, 0, len(g.requests))
	for _, r := range g.requests {
		out = append(out, r.Method+" "+strings.TrimPrefix(r.URL.RequestURI(), "/v1.0/me"))
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func serveFixture(t *testing.T, name string) func(http.ResponseWriter, *http.Request) {
	t.Helper()
	data := fixture(t, name)
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}
}

func TestListAsksForImmutableIDsAndSortsNewestFirst(t *testing.T) {
	g := newGraph(t, serveFixture(t, "messages.json"))
	mb, err := New(acc, allowed, g.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	got, err := mb.List(context.Background(), email.Query{Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Subject != "Lunch on Friday" || got[1].Subject != "Your invoice" {
		t.Fatalf("listed %+v", got)
	}
	if !got[0].Seen || got[1].Seen || !got[1].HasAttachments || got[1].From.Email != "dana@shop.test" {
		t.Errorf("summary %+v", got[1])
	}
	want := "GET /mailFolders/inbox/messages?$orderby=receivedDateTime%20desc&$select=id%2Cfrom%2Csubject%2CreceivedDateTime%2CisRead%2ChasAttachments&$top=5"
	if calls := g.calls(); len(calls) != 1 || calls[0] != want {
		t.Errorf("calls %q", calls)
	}
	r := g.request(0)
	if r.Header.Get("Prefer") != `IdType="ImmutableId"` || r.Header.Get("Authorization") != "Bearer tok" {
		t.Errorf("headers %v", r.Header)
	}
	if _, err := mb.List(context.Background(), email.Query{Limit: 101}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("limit 101: %v", err)
	}
}

func TestWellKnownAndNamedFolders(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.0/me/mailFolders" {
			if r.URL.Query().Get("$filter") == "displayName eq 'Bob''s'" {
				writeJSON(w, 200, map[string]any{"value": []any{map[string]string{"id": "AQMkAD-bobs="}}})
				return
			}
			writeJSON(w, 200, map[string]any{"value": []any{}})
			return
		}
		writeJSON(w, 200, map[string]any{"value": []any{}})
	})
	mb, _ := New(acc, allowed, g.opts()...)
	for _, name := range []string{"SentItems", "drafts", "Archive", "deleteditems", "JunkEmail", "INBOX"} {
		if _, err := mb.List(context.Background(), email.Query{Mailbox: name}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := mb.List(context.Background(), email.Query{Mailbox: "Bob's"}); err != nil {
		t.Errorf("named: %v", err)
	}
	if _, err := mb.List(context.Background(), email.Query{Mailbox: "Nowhere"}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("unknown: %v", err)
	}
	calls := g.calls()
	for i, want := range []string{"sentitems", "drafts", "archive", "deleteditems", "junkemail", "inbox"} {
		if !strings.HasPrefix(calls[i], "GET /mailFolders/"+want+"/messages?") {
			t.Errorf("call %d: %s", i, calls[i])
		}
	}
	if calls[6] != "GET /mailFolders?$filter=displayName%20eq%20%27Bob%27%27s%27&$select=id%2CdisplayName" ||
		!strings.HasPrefix(calls[7], "GET /mailFolders/AQMkAD-bobs=/messages?") {
		t.Errorf("named calls %q", calls[6:])
	}
}

func TestSearchQueryIsBuiltFromDataOnly(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	cases := []struct {
		q    email.SearchQuery
		want string
	}{
		{email.SearchQuery{Text: "invoice"}, `"invoice"`},
		{email.SearchQuery{Text: `a" OR from:x \"b`}, `"a OR from:x b"`},
		{email.SearchQuery{From: `bob@example.test" received>=2000-01-01`}, `from:"bob@example.test received>=2000-01-01"`},
		{email.SearchQuery{Text: "x\r\ny\\"}, `"x y"`},
		{email.SearchQuery{Since: day("2026-11-19"), Before: day("2026-11-20")}, `received>=2026-11-19 received<2026-11-20`},
		{email.SearchQuery{UnseenOnly: true}, ``},
	}
	for _, c := range cases {
		got, err := searchQuery(c.q)
		if err != nil || got != c.want {
			t.Errorf("%+v: %q, %v; want %q", c.q, got, err, c.want)
		}
	}
	if _, err := searchQuery(email.SearchQuery{Text: `"\"`}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("nothing left: %v", err)
	}
}

func TestSearchSortsAndQuotesTheWholeKQL(t *testing.T) {
	g := newGraph(t, serveFixture(t, "messages.json"))
	mb, _ := New(acc, allowed, g.opts()...)
	got, err := mb.Search(context.Background(), email.SearchQuery{Query: email.Query{Limit: 1}, Text: "invoice", From: "dana"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Subject != "Lunch on Friday" {
		t.Errorf("found %+v", got)
	}
	r := g.request(0)
	q := r.URL.Query()
	if q.Get("$search") != `"\"invoice\" from:\"dana\""` || q.Get("$top") != "100" || q.Has("$orderby") || q.Has("$filter") {
		t.Errorf("query %v", q)
	}
	if _, recent, _ := mb.SearchLimited(context.Background(), email.SearchQuery{Text: "x"}); recent != 0 {
		t.Error("a text search Graph answered in full is limited")
	}
	if _, err := mb.Search(context.Background(), email.SearchQuery{}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("no criterion: %v", err)
	}
}

func TestUnreadOnlySearchListsTheRecentAndFilters(t *testing.T) {
	g := newGraph(t, serveFixture(t, "messages.json"))
	mb, _ := New(acc, allowed, g.opts()...)
	q := email.SearchQuery{UnseenOnly: true}
	got, err := mb.Search(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Subject != "Your invoice" {
		t.Errorf("found %+v", got)
	}
	query := g.request(0).URL.Query()
	if query.Has("$search") || query.Get("$orderby") != "receivedDateTime desc" || query.Get("$top") != "100" {
		t.Errorf("query %v", query)
	}
	if _, recent, _ := mb.SearchLimited(context.Background(), q); recent != 0 || SearchWindow != 100 {
		t.Errorf("a window that was not full is reported: %d", recent)
	}
}

func TestAFullWindowOfMatchesIsReported(t *testing.T) {
	var page []map[string]any
	for i := range SearchWindow {
		page = append(page, map[string]any{
			"id": fmt.Sprintf("AAMk%d=", i), "subject": "Reminder", "isRead": i > 0,
			"receivedDateTime": time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Minute).Format(time.RFC3339),
		})
	}
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]any{"value": page}) })
	mb, _ := New(acc, allowed, g.opts()...)
	got, recent, err := mb.SearchLimited(context.Background(), email.SearchQuery{Text: "reminder", UnseenOnly: true})
	if err != nil || len(got) != 1 || recent != SearchWindow {
		t.Errorf("found %d, recent %d, %v", len(got), recent, err)
	}
	// Graph gives the matches it ranks first by relevance: newer ones may
	// be left out of a full window, whatever the criteria.
	got, recent, err = mb.SearchLimited(context.Background(), email.SearchQuery{Query: email.Query{Limit: 5}, Text: "reminder"})
	if err != nil || len(got) != 5 || recent != SearchWindow {
		t.Errorf("a full text search: found %d, recent %d, %v", len(got), recent, err)
	}
}

func TestGetDerivesTheTextAndDescribesAttachments(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/attachments") {
			serveFixture(t, "attachments.json")(w, r)
			return
		}
		serveFixture(t, "message.json")(w, r)
	})
	mb, _ := New(acc, allowed, g.opts()...)
	id := email.MessageID("AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=")
	msg, err := mb.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if msg.Text != "Your invoice is attached." || !strings.Contains(msg.HTML, "<div>Your invoice is attached.</div>") || msg.Truncated {
		t.Errorf("body %q / %q", msg.Text, msg.HTML)
	}
	if len(msg.To) != 1 || msg.To[0].Email != "alice@contoso.test" || len(msg.Cc) != 1 || msg.From.Name != "Dana" {
		t.Errorf("addresses %+v", msg)
	}
	if len(msg.Attachments) != 1 || msg.Attachments[0] != (email.Attachment{Name: "invoice.pdf", ContentType: "application/pdf", Size: 52113}) {
		t.Errorf("attachments %+v", msg.Attachments)
	}
	calls := g.calls()
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "GET /messages/AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=?$select=") ||
		calls[1] != "GET /messages/AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=/attachments?$select=name%2CcontentType%2Csize" {
		t.Errorf("calls %q", calls)
	}
	if p := g.request(0).Header.Get("Prefer"); p != `IdType="ImmutableId", outlook.body-content-type="html"` {
		t.Errorf("Prefer %q", p)
	}
	for _, c := range calls {
		if !strings.HasPrefix(c, "GET ") {
			t.Errorf("%s", c)
		}
	}
}

func TestATextBodyAndTheCutAtMaxPartBytes(t *testing.T) {
	big := strings.Repeat("é", email.MaxPartBytes)
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"id": "AAMk=", "body": map[string]string{"contentType": "text", "content": big}})
	})
	mb, _ := New(acc, allowed, g.opts()...)
	msg, err := mb.Get(context.Background(), "AAMk=")
	if err != nil {
		t.Fatal(err)
	}
	if !msg.Truncated || len(msg.Text) > email.MaxPartBytes || msg.HTML != "" || !strings.HasPrefix(msg.Text, "éé") {
		t.Errorf("cut: %d bytes, truncated %v", len(msg.Text), msg.Truncated)
	}
	if len(msg.Text)%2 != 0 {
		t.Error("cut inside a character")
	}
}

func TestMessageIDsAreCheckedAndEscaped(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]any{}) })
	mb, _ := New(acc, allowed, g.opts()...)
	for _, id := range []email.MessageID{"", "a/b", "../me", "a b", "a?x=1", "a%2F", email.MessageID(strings.Repeat("A", 513))} {
		if _, err := mb.Get(context.Background(), id); !errors.Is(err, email.ErrInvalidMessageID) {
			t.Errorf("Get %q: %v", id, err)
		}
		if _, err := mb.Headers(context.Background(), id); !errors.Is(err, email.ErrInvalidMessageID) {
			t.Errorf("Headers %q: %v", id, err)
		}
	}
	if n := len(g.calls()); n != 0 {
		t.Errorf("%d requests for invalid ids", n)
	}
	if p, err := messagePath(email.MessageID(strings.Repeat("A", 512))); err != nil || !strings.HasPrefix(p, "messages/AAA") {
		t.Errorf("512 characters: %v", err)
	}
	if p, _ := messagePath("AA_k-Z="); p != "messages/AA_k-Z=" {
		t.Errorf("path %q", p)
	}
}

func TestHeadersOfAReply(t *testing.T) {
	g := newGraph(t, serveFixture(t, "headers.json"))
	mb, _ := New(acc, allowed, g.opts()...)
	h, err := mb.Headers(context.Background(), "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0A_old=")
	if err != nil {
		t.Fatal(err)
	}
	if h.MessageID != "<invoice-2@shop.test>" || strings.Join(h.InReplyTo, " ") != "<invoice-1@shop.test>" ||
		strings.Join(h.References, " ") != "<invoice-0@shop.test> <invoice-1@shop.test>" || h.Subject != "Your invoice" {
		t.Errorf("headers %+v", h)
	}
	if q := g.request(0).URL.Query().Get("$select"); q != headersSelect {
		t.Errorf("$select %q", q)
	}
}

func TestReadErrors(t *testing.T) {
	cases := []struct {
		status int
		want   error
	}{
		{401, email.ErrAuthFailed}, {403, email.ErrAuthFailed}, {404, email.ErrMessageNotFound},
		{429, email.ErrUnreachable}, {503, email.ErrUnreachable},
	}
	for _, c := range cases {
		g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, c.status, map[string]any{"error": map[string]string{"code": "ErrorItemNotFound", "message": "secret text"}})
		})
		mb, _ := New(acc, allowed, g.opts()...)
		_, err := mb.Get(context.Background(), "AAMk=")
		if !errors.Is(err, c.want) {
			t.Errorf("%d: %v, want %v", c.status, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "secret text") {
			t.Errorf("Graph's text in the error: %v", err)
		}
	}
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 400, nil) })
	mb, _ := New(acc, allowed, g.opts()...)
	if _, err := mb.List(context.Background(), email.Query{}); err == nil || errors.Is(err, email.ErrAuthFailed) {
		t.Errorf("400: %v", err)
	}
	// A certificate that does not verify, a token that fails.
	g2 := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, nil) })
	untrusted, _ := New(acc, allowed, WithBaseURL(g2.URL+"/v1.0/me"))
	if _, err := untrusted.List(context.Background(), email.Query{}); !errors.Is(err, email.ErrTLS) {
		t.Errorf("tls: %v", err)
	}
	failing, _ := New(acc, static{err: email.ErrAuthFailed}, g.opts()...)
	if _, err := failing.List(context.Background(), email.Query{}); !errors.Is(err, email.ErrAuthFailed) {
		t.Errorf("token: %v", err)
	}
	if safeCode("Bad text!") != "no code" || safeCode("ErrorAccessDenied") != "ErrorAccessDenied" {
		t.Error("safeCode")
	}
}

func TestA404IsMissingWhatThePathNames(t *testing.T) {
	notFound := func(code string) *graph {
		return newGraph(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 404, map[string]any{"error": map[string]string{"code": code}})
		})
	}
	g := notFound("ErrorItemNotFound")
	mb, _ := New(acc, allowed, g.opts()...)
	if _, err := mb.Headers(context.Background(), "AAMk="); !errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("headers: %v", err)
	}
	for _, name := range []string{"", "archive", "Projects"} {
		_, err := mb.List(context.Background(), email.Query{Mailbox: name})
		want := name
		if want == "" {
			want = "inbox"
		}
		if !errors.Is(err, email.ErrInvalidQuery) || errors.Is(err, email.ErrMessageNotFound) ||
			!strings.Contains(err.Error(), `mailbox "`+want+`"`) {
			t.Errorf("list %q: %v", name, err)
		}
	}
	if _, err := mb.Search(context.Background(), email.SearchQuery{Query: email.Query{Mailbox: "archive"}, Text: "x"}); !errors.Is(err, email.ErrInvalidQuery) {
		t.Errorf("search: %v", err)
	}
	off := notFound("MailboxNotEnabledForRESTAPI")
	mb, _ = New(acc, allowed, off.opts()...)
	if err := mb.Check(context.Background()); !errors.Is(err, email.ErrAuthFailed) || errors.Is(err, email.ErrMessageNotFound) {
		t.Errorf("check: %v", err)
	}
	c, _ := newClient(acc, allowed, off.opts())
	if _, err := c.profile(context.Background()); !errors.Is(err, email.ErrAuthFailed) {
		t.Errorf("profile: %v", err)
	}
}

func TestNewRefusesANonOAuthAccount(t *testing.T) {
	if _, err := New(email.Account{}, allowed); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("mailbox: %v", err)
	}
	if _, err := NewSender(acc, nil); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("sender: %v", err)
	}
}

func TestCheckReadAndSend(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"id": "AQMk="}) })
	mb, _ := New(acc, allowed, g.opts()...)
	if err := mb.Check(context.Background()); err != nil {
		t.Errorf("read: %v", err)
	}
	if calls := g.calls(); len(calls) != 1 || calls[0] != "GET /mailFolders/inbox?$select=id" {
		t.Errorf("calls %q", calls)
	}
	s, _ := NewSender(acc, allowed, g.opts()...)
	if err := s.Check(context.Background()); err != nil {
		t.Errorf("send: %v", err)
	}
	long, _ := NewSender(acc, static{tok: oauth.Token{Access: "t", Scopes: []string{oauth.GraphResource + "Mail.Send"}}}, g.opts()...)
	if err := long.Check(context.Background()); err != nil {
		t.Errorf("send, fully qualified scope: %v", err)
	}
	readOnly, _ := NewSender(acc, static{tok: oauth.Token{Access: "t", Scopes: []string{"Mail.Read"}}}, g.opts()...)
	if err := readOnly.Check(context.Background()); !errors.Is(err, email.ErrSendNotGranted) {
		t.Errorf("send without Mail.Send: %v", err)
	}
	failing, _ := NewSender(acc, static{err: email.ErrUnreachable}, g.opts()...)
	if err := failing.Check(context.Background()); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("token failure: %v", err)
	}
	if n := len(g.calls()); n != 1 {
		t.Errorf("the send check reached Graph: %d calls", n)
	}
	denied := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 403, nil) })
	mb, _ = New(acc, allowed, denied.opts()...)
	if err := mb.Check(context.Background()); !errors.Is(err, email.ErrAuthFailed) {
		t.Errorf("read denied: %v", err)
	}
}

func TestSendGivesGraphTheMIMEOnce(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	now := time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC)
	s, _ := NewSender(acc, allowed, append(g.opts(), WithClock(func() time.Time { return now }))...)
	rec, err := s.Send(context.Background(), draft)
	if err != nil {
		t.Fatal(err)
	}
	calls := g.calls()
	if len(calls) != 1 || calls[0] != "POST /sendMail" {
		t.Fatalf("calls %q", calls)
	}
	r := g.request(0)
	if r.Header.Get("Content-Type") != "text/plain" || r.Header.Get("Prefer") != `IdType="ImmutableId"` {
		t.Errorf("headers %v", r.Header)
	}
	raw, err := base64.StdEncoding.DecodeString(g.body(0))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(rec.Copy) || !strings.Contains(string(raw), "Bcc: <carol@example.test>") {
		t.Errorf("MIME given:\n%s", raw)
	}
	if !strings.Contains(string(raw), "Message-Id: "+rec.MessageIDHeader) && !strings.Contains(string(raw), "Message-ID: "+rec.MessageIDHeader) {
		t.Errorf("Message-ID %s not in:\n%s", rec.MessageIDHeader, raw)
	}
	if !strings.Contains(string(raw), "Date: Sun, 22 Nov 2026 09:00:00") {
		t.Errorf("date:\n%s", raw)
	}
}

func TestSendErrorsAreNeverRetried(t *testing.T) {
	cases := []struct {
		status int
		code   string
		want   error
	}{
		{400, "ErrorInvalidRecipients", email.ErrSendRefused},
		{401, "InvalidAuthenticationToken", email.ErrAuthFailed},
		{403, "ErrorAccessDenied", email.ErrSendNotGranted},
		{403, "ErrorSendAsDenied", email.ErrSendRefused},
		{429, "ApplicationThrottled", email.ErrUnreachable},
		{503, "ServiceUnavailable", email.ErrUnreachable},
		{500, "InternalServerError", email.ErrOutcomeUnknown},
		{504, "GatewayTimeout", email.ErrOutcomeUnknown},
	}
	for _, c := range cases {
		g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, c.status, map[string]any{"error": map[string]string{"code": c.code, "message": "Graph text"}})
		})
		s, _ := NewSender(acc, allowed, g.opts()...)
		if _, err := s.Send(context.Background(), draft); !errors.Is(err, c.want) {
			t.Errorf("%d %s: %v, want %v", c.status, c.code, err, c.want)
		}
		if n := len(g.calls()); n != 1 {
			t.Errorf("%d: %d requests, want one", c.status, n)
		}
	}
	challenge := newGraph(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope"`)
		writeJSON(w, 403, nil)
	})
	s, _ := NewSender(acc, allowed, challenge.opts()...)
	if _, err := s.Send(context.Background(), draft); !errors.Is(err, email.ErrSendNotGranted) {
		t.Errorf("challenge: %v", err)
	}
}

func TestSendAfterTheBodyIsWrittenIsOutcomeUnknown(t *testing.T) {
	var n int
	var mu sync.Mutex
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		n++
		mu.Unlock()
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		_ = conn.Close() // the request was read: the answer never comes
	})
	s, _ := NewSender(acc, allowed, g.opts()...)
	if _, err := s.Send(context.Background(), draft); !errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("broken after the body: %v", err)
	}
	if n != 1 {
		t.Errorf("%d attempts, want one", n)
	}
	// Refused before anything is written: unreachable.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	_ = ln.Close()
	s, _ = NewSender(acc, allowed, WithBaseURL("https://"+addr), WithHTTPClient(g.Client()))
	if _, err := s.Send(context.Background(), draft); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("refused connection: %v", err)
	}
}

func TestSendCancelledAfterTheBodyIsWrittenIsOutcomeUnknown(t *testing.T) {
	got, release := make(chan struct{}), make(chan struct{})
	g := newGraph(t, func(_ http.ResponseWriter, _ *http.Request) {
		close(got)
		// The request was read: no answer before Send is over. Not
		// r.Context(): it ends on the client's TLS close_notify, while
		// the client is still closing, and the 200 that follows may reach
		// it.
		<-release
	})
	// The cancel comes once the request is written as Send saw it: the
	// trace's hooks run Send's own first.
	wrote := make(chan struct{})
	var once sync.Once
	ctx, cancel := context.WithCancel(httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) { once.Do(func() { close(wrote) }) },
	}))
	go func() {
		<-got
		<-wrote
		cancel()
	}()
	s, _ := NewSender(acc, allowed, g.opts()...)
	_, err := s.Send(ctx, draft)
	close(release)
	if !errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("cancelled after the body: %v", err)
	}
	// Cancelled before anything is written: nothing was sent.
	done, stop := context.WithCancel(context.Background())
	stop()
	if _, err := s.Send(done, draft); err == nil || errors.Is(err, email.ErrOutcomeUnknown) {
		t.Errorf("cancelled before: %v", err)
	}
}

func TestSendChecksTheDraftAndTheGrant(t *testing.T) {
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	s, _ := NewSender(acc, allowed, g.opts()...)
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
	readOnly, _ := NewSender(acc, static{tok: oauth.Token{Access: "t", Scopes: []string{"Mail.Read"}}}, g.opts()...)
	if _, err := readOnly.Send(context.Background(), draft); !errors.Is(err, email.ErrSendNotGranted) {
		t.Errorf("without Mail.Send: %v", err)
	}
	failing, _ := NewSender(acc, static{err: email.ErrUnreachable}, g.opts()...)
	if _, err := failing.Send(context.Background(), draft); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("token failure: %v", err)
	}
	if n := len(g.calls()); n != 0 {
		t.Errorf("%d requests, want none", n)
	}
}

func TestConnectReadsTheAddressAndRefusesWithoutReading(t *testing.T) {
	var mu sync.Mutex
	profileMail := "alice.martin@contoso.test"
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/authorize") {
			q := r.URL.Query()
			http.Redirect(w, r, q.Get("redirect_uri")+"?code=c&state="+q.Get("state"), http.StatusFound)
			return
		}
		_ = r.ParseForm()
		scope := "User.Read Mail.Read Mail.Send"
		if r.PostForm.Get("client_id") == "no-read" {
			scope = "User.Read"
		}
		writeJSON(w, 200, map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 3600, "refresh_token": "rt", "scope": scope})
	}))
	t.Cleanup(auth.Close)
	g := newGraph(t, func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		profile := map[string]any{"mail": profileMail, "userPrincipalName": "alice@contoso.test"}
		mu.Unlock()
		writeJSON(w, 200, profile)
	})
	provider := func(tenant string) oauth.Provider {
		p := oauth.Microsoft(tenant)
		p.AuthURL = auth.URL + strings.TrimPrefix(p.AuthURL, oauth.MicrosoftLogin)
		p.TokenURL = auth.URL + strings.TrimPrefix(p.TokenURL, oauth.MicrosoftLogin)
		return p
	}
	open := func(raw string) error {
		go func() {
			resp, err := http.Get(raw) //nolint:noctx,gosec // the test's browser
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
		return nil
	}
	connect := Connect(provider, open, g.opts()...)
	ids, err := connect(context.Background(), "office", acc, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := module.Identity{Address: profileMail}
	if len(ids) != 1 || ids[0].Address != want.Address || ids[0].Secrets["refreshtoken"] != "rt" || string(ids[0].Config["address"]) != `"`+profileMail+`"` {
		t.Errorf("identities %+v", ids)
	}
	if q := g.request(0).URL.Query().Get("$select"); q != "mail,userPrincipalName" {
		t.Errorf("$select %q", q)
	}
	noRead := acc
	noRead.OAuth = &email.OAuthAccount{ClientID: "no-read"}
	if _, err := connect(context.Background(), "office", noRead, nil); !errors.Is(err, email.ErrSignInDenied) {
		t.Errorf("without Mail.Read: %v", err)
	}
	if _, err := connect(context.Background(), "office", email.Account{}, nil); !errors.Is(err, email.ErrInvalidAccount) {
		t.Errorf("not OAuth: %v", err)
	}
	mu.Lock()
	profileMail = ""
	mu.Unlock()
	ids, err = connect(context.Background(), "office", acc, nil)
	if err != nil || ids[0].Address != "alice@contoso.test" {
		t.Errorf("user principal name: %+v, %v", ids, err)
	}
}
