package gmail

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
)

// mailbox is a fake Gmail account for the listing of ids: labels.list,
// messages.list in pages of one, and the batch endpoint answering
// messages.get in the metadata format.
type mailbox struct {
	labels   []map[string]string
	messages map[string]map[string]any // by id
	listed   map[string][]string       // ids by labelIds ("" for all)
	// status, when set, answers a batch's part with it.
	status int
	// throttle answers a message's part 429 that many times first.
	throttle map[string]int
	// refuse answers whole batches with these statuses first, in order.
	refuse []int
	// parts counts the parts of each batch received.
	parts []int
}

func (b *mailbox) serve(t *testing.T) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/batch/gmail/v1":
			b.batch(t, w, r)
		case strings.HasSuffix(r.URL.Path, "/labels"):
			writeJSON(w, 200, map[string]any{"labels": b.labels})
		case strings.HasSuffix(r.URL.Path, "/messages"):
			ids := b.listed[r.URL.Query().Get("labelIds")]
			start := 0
			if tok := r.URL.Query().Get("pageToken"); tok != "" {
				start = slices.Index(ids, tok)
			}
			page := map[string]any{"messages": []map[string]string{{"id": ids[start]}}}
			if start+1 < len(ids) {
				page["nextPageToken"] = ids[start+1]
			}
			writeJSON(w, 200, page)
		default:
			writeJSON(w, 404, nil)
		}
	}
}

func (b *mailbox) batch(t *testing.T, w http.ResponseWriter, r *http.Request) {
	if len(b.refuse) > 0 {
		status := b.refuse[0]
		b.refuse = b.refuse[1:]
		writeJSON(w, status, nil)
		return
	}
	b.parts = append(b.parts, 0)
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		t.Errorf("batch content type: %v", err)
	}
	reader := multipart.NewReader(r.Body, params["boundary"])
	var out bytes.Buffer
	mw := multipart.NewWriter(&out)
	for {
		part, err := reader.NextPart()
		if err != nil {
			break
		}
		inner, err := http.ReadRequest(bufio.NewReader(part))
		if err != nil {
			t.Fatalf("batch part: %v", err)
		}
		if inner.Method != http.MethodGet || inner.URL.Query().Get("format") != "metadata" {
			t.Errorf("batch part %s %s", inner.Method, inner.URL)
		}
		b.parts[len(b.parts)-1]++
		id := inner.URL.Path[strings.LastIndex(inner.URL.Path, "/")+1:]
		status, body := 200, []byte(nil)
		if msg, ok := b.messages[id]; ok {
			body, _ = json.Marshal(msg)
		} else {
			status = 404
		}
		if b.status != 0 {
			status = b.status
		}
		if b.throttle[id] > 0 {
			b.throttle[id]--
			status, body = 429, nil
		}
		pw, _ := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type": {"application/http"}, "Content-Id": {"<response-" + strings.Trim(part.Header.Get("Content-Id"), "<>") + ">"},
		})
		_, _ = fmt.Fprintf(pw, "HTTP/1.1 %d %s\r\nContent-Type: application/json\r\n\r\n%s", status, http.StatusText(status), body)
	}
	_ = mw.Close()
	w.Header().Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
	_, _ = w.Write(out.Bytes())
}

func idsMailbox() *mailbox {
	return &mailbox{
		labels: []map[string]string{
			{"id": "INBOX", "name": "INBOX", "type": "system"}, {"id": "UNREAD", "name": "UNREAD", "type": "system"},
			{"id": "Label_1", "name": "Work", "type": "user"}, {"id": "TRASH", "name": "TRASH", "type": "system"},
		},
		messages: map[string]map[string]any{
			"m1": meta("m1", "1773133200000", []string{"INBOX", "Label_1", "UNREAD"}, "text/plain"),
			"m2": meta("m2", "1773230400000", []string{"INBOX"}, "text/plain"),
		},
		listed: map[string][]string{"INBOX": {"m1", "m2", "gone"}, "Label_1": {"m1"}},
	}
}

func TestListIDsGivesEachMessageOnceWithAllItsLabels(t *testing.T) {
	a := newAPI(t, idsMailbox().serve(t))
	mb, err := New(acc, allowed, a.opts()...)
	if err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, 3, 1, 15, 0, 0, 0, time.UTC)
	got, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"INBOX", "Work", "Nope"}, Since: since})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "m1" || got[1].ID != "m2" {
		t.Fatalf("entries %+v", got)
	}
	if !slices.Equal(got[0].Folders, []string{"INBOX", "Work"}) || !slices.Equal(got[1].Folders, []string{"INBOX"}) {
		t.Errorf("folders %q %q", got[0].Folders, got[1].Folders)
	}
	if got[0].From.Email != "rene@example.test" || !got[0].Date.Equal(time.UnixMilli(1773133200000)) {
		t.Errorf("entry %+v", got[0])
	}
	var lists, batches int
	for _, r := range a.requests {
		switch {
		case strings.HasSuffix(r.URL.Path, "/messages"):
			lists++
			q := r.URL.Query()
			if q.Get("maxResults") != "500" || q.Get("q") != fmt.Sprintf("after:%d", time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Unix()-1) {
				t.Errorf("listing %s", r.URL.RawQuery)
			}
		case r.URL.Path == "/batch/gmail/v1":
			batches++
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("batch %s %q", r.Method, r.Header.Get("Authorization"))
			}
		}
	}
	if lists != 4 || batches != 1 {
		t.Errorf("%d listings (3 pages of INBOX, 1 of Work), %d batches: %q", lists, batches, a.paths())
	}
}

func TestListIDsOfEveryLabelAndOfTheTrash(t *testing.T) {
	b := idsMailbox()
	b.listed[""] = []string{"m2"}
	b.listed["TRASH"] = []string{"m1"}
	a := newAPI(t, b.serve(t))
	mb, _ := New(acc, allowed, a.opts()...)
	got, err := mb.ListIDs(context.Background(), email.IDQuery{})
	if err != nil || len(got) != 1 || got[0].ID != "m2" {
		t.Fatalf("every label: %+v, %v", got, err)
	}
	if _, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"TRASH"}}); err != nil {
		t.Fatal(err)
	}
	for _, r := range a.requests {
		q := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "/messages") && (q.Get("labelIds") == "TRASH") != (q.Get("includeSpamTrash") == "true") {
			t.Errorf("listing %s", r.URL.RawQuery)
		}
		if strings.HasSuffix(r.URL.Path, "/messages") && q.Has("q") {
			t.Errorf("no since, yet %q", q.Get("q"))
		}
	}
}

func TestListIDsErrors(t *testing.T) {
	b := idsMailbox()
	b.status = 429
	a := newAPI(t, b.serve(t))
	mb, _ := New(acc, allowed, a.opts()...)
	if _, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"Work"}}); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("429 in a batch: %v", err)
	}
	for status, want := range map[int]error{401: email.ErrAuthFailed, 429: email.ErrUnreachable} {
		a := newAPI(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/batch/gmail/v1" {
				writeJSON(w, status, nil)
				return
			}
			idsMailbox().serve(t)(w, r)
		})
		mb, _ := New(acc, allowed, a.opts()...)
		if _, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"Work"}}); !errors.Is(err, want) {
			t.Errorf("batch %d: %v, want %v", status, err, want)
		}
	}
	a = newAPI(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 429, nil) })
	mb, _ = New(acc, allowed, a.opts()...)
	if _, err := mb.ListIDs(context.Background(), email.IDQuery{}); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("429 on labels: %v", err)
	}
	if _, err := mb.Folders(context.Background()); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("429 on folders: %v", err)
	}
	a = newAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/batch/gmail/v1" {
			writeJSON(w, 200, nil) // not multipart
			return
		}
		idsMailbox().serve(t)(w, r)
	})
	mb, _ = New(acc, allowed, a.opts()...)
	if _, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"Work"}}); err == nil {
		t.Error("a batch answer that is not multipart")
	}
}

func TestFoldersAreTheLabelsButTheStateOnes(t *testing.T) {
	a := newAPI(t, idsMailbox().serve(t))
	mb, _ := New(acc, allowed, a.opts()...)
	got, err := mb.Folders(context.Background())
	if err != nil || !slices.Equal(got, []string{"INBOX", "TRASH", "Work"}) {
		t.Errorf("folders %q, %v", got, err)
	}
}

// A batch answer cut short — no part for a request, no closing boundary, a
// request answered twice — is an error, never a message gone: a gone message
// is forgotten from the index, a transient fault must not be.
func TestListIDsRefusesABatchAnswerCutShort(t *testing.T) {
	part := func(id string) string {
		body, _ := json.Marshal(meta("m1", "1773133200000", []string{"Label_1"}, "text/plain"))
		return "--b\r\nContent-Type: application/http\r\nContent-Id: <response-" + id + ">\r\n\r\n" +
			"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n" + string(body) + "\r\n"
	}
	for name, answer := range map[string]string{
		"no part":            "--b--\r\n",
		"no closing":         part("0"),
		"answered twice":     part("0") + part("0") + "--b--\r\n",
		"an unknown request": part("7") + "--b--\r\n",
	} {
		a := newAPI(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/batch/gmail/v1" {
				w.Header().Set("Content-Type", "multipart/mixed; boundary=b")
				_, _ = w.Write([]byte(answer))
				return
			}
			idsMailbox().serve(t)(w, r)
		})
		mb, _ := New(acc, allowed, a.opts()...)
		if got, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"Work"}}); err == nil {
			t.Errorf("%s: %v, want an error", name, got)
		}
	}
	a := newAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/batch/gmail/v1" {
			w.Header().Set("Content-Type", "multipart/mixed; boundary=b")
			_, _ = w.Write([]byte(part("0") + "--b--\r\n"))
			return
		}
		idsMailbox().serve(t)(w, r)
	})
	mb, _ := New(acc, allowed, a.opts()...)
	if got, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"Work"}}); err != nil || len(got) != 1 {
		t.Errorf("a whole answer: %v, %v", got, err)
	}
}

// manyMessages is a mailbox whose INBOX lists n messages, one page each.
func manyMessages(n int) *mailbox {
	b := idsMailbox()
	b.listed = map[string][]string{}
	for i := range n {
		id := fmt.Sprintf("x%02d", i)
		b.messages[id] = meta(id, "1773133200000", []string{"INBOX"}, "text/plain")
		b.listed["INBOX"] = append(b.listed["INBOX"], id)
	}
	return b
}

// Gmail runs a batch's requests concurrently and refuses with 429 those
// past its per-user concurrency: batches stay small, and only the requests
// refused are sent again, after a wait that doubles.
func TestListIDsSendsAgainTheRequestsAThrottledBatchRefused(t *testing.T) {
	b := manyMessages(23)
	b.throttle = map[string]int{"x03": 2, "x15": 1}
	a := newAPI(t, b.serve(t))
	mb, _ := New(acc, allowed, a.opts()...)
	got, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"INBOX"}})
	if err != nil || len(got) != 23 {
		t.Fatalf("%d entries, %v", len(got), err)
	}
	for i, e := range got {
		if want := fmt.Sprintf("x%02d", i); string(e.ID) != want {
			t.Errorf("entry %d is %s, want %s", i, e.ID, want)
		}
	}
	if !slices.Equal(b.parts, []int{10, 1, 1, 10, 1, 3}) {
		t.Errorf("parts per batch %v: 10, then x03 twice; 10, then x15; the last 3", b.parts)
	}
	if !slices.Equal(a.waits, []time.Duration{time.Second, 2 * time.Second, time.Second}) {
		t.Errorf("waits %v", a.waits)
	}
}

func TestListIDsSendsAgainAWholeBatchRefusedForItsRate(t *testing.T) {
	b := manyMessages(3)
	b.refuse = []int{503, 429}
	a := newAPI(t, b.serve(t))
	mb, _ := New(acc, allowed, a.opts()...)
	if got, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"INBOX"}}); err != nil || len(got) != 3 {
		t.Fatalf("%d entries, %v", len(got), err)
	}
	if !slices.Equal(a.waits, []time.Duration{time.Second, 2 * time.Second}) {
		t.Errorf("waits %v", a.waits)
	}
}

// Still throttled after batchAttempts, the listing fails as the server
// unreachable; a batch refused otherwise is never sent again.
func TestListIDsGivesUpOnARequestStillThrottled(t *testing.T) {
	b := manyMessages(2)
	b.throttle = map[string]int{"x01": batchAttempts}
	a := newAPI(t, b.serve(t))
	mb, _ := New(acc, allowed, a.opts()...)
	if _, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"INBOX"}}); !errors.Is(err, email.ErrUnreachable) {
		t.Errorf("still throttled: %v", err)
	}
	if len(b.parts) != batchAttempts || len(a.waits) != batchAttempts-1 || a.waits[len(a.waits)-1] != 8*time.Second {
		t.Errorf("%d batches, waits %v", len(b.parts), a.waits)
	}

	b = manyMessages(2)
	b.refuse = []int{401}
	a = newAPI(t, b.serve(t))
	mb, _ = New(acc, allowed, a.opts()...)
	if _, err := mb.ListIDs(context.Background(), email.IDQuery{Mailboxes: []string{"INBOX"}}); !errors.Is(err, email.ErrAuthFailed) || len(a.waits) != 0 {
		t.Errorf("refused: %v, waits %v", err, a.waits)
	}
}

func TestListIDsStopsWaitingWhenThePassIsCancelled(t *testing.T) {
	b := manyMessages(2)
	b.throttle = map[string]int{"x00": 1}
	a := newAPI(t, b.serve(t))
	ctx, cancel := context.WithCancel(context.Background())
	mb, _ := New(acc, allowed, append(a.opts(), withSleep(func(context.Context, time.Duration) error {
		cancel()
		return context.Canceled
	}))...)
	if _, err := mb.ListIDs(ctx, email.IDQuery{Mailboxes: []string{"INBOX"}}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestSleepWaitsOrStopsWithItsContext(t *testing.T) {
	if err := sleep(context.Background(), time.Millisecond); err != nil {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
