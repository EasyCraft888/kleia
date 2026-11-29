package gmail

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
)

// batchSize is how many requests one batch holds. Google takes 100 and
// advises 50, but the requests of a batch run concurrently, and Gmail
// refuses with 429 those past its per-user concurrency: 10 stays under it.
const batchSize = 10

// batchAttempts is how many times a batch's throttled requests (429, 5xx)
// are sent, the wait doubling from batchBackoff between two attempts.
const (
	batchAttempts = 5
	batchBackoff  = time.Second
)

// throttled tells whether a status is worth sending again: a rate or
// concurrency limit, or a server fault.
func throttled(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}

// batchPath is the path of the batch endpoint of the Gmail API, under the
// API's host.
const batchPath = "/batch/gmail/v1"

// batch sends GET requests, each a path under the API's base with its
// query, as one batch request, and decodes each answer: nil for a message
// gone (404), in the order of paths. The requests throttled (429, 5xx),
// or the whole batch when it is, are sent again after a wait that doubles,
// batchAttempts times at most; still throttled, or refused otherwise, the
// batch fails as readError classifies it.
func (c *client) batch(ctx context.Context, paths []string) ([]*gmailMessage, error) {
	out := make([]*gmailMessage, len(paths))
	pending := make([]int, len(paths)) // the ranks of paths still unanswered
	for i := range pending {
		pending[i] = i
	}
	wait := batchBackoff
	for attempt := 1; ; attempt++ {
		sent := make([]string, len(pending))
		for i, rank := range pending {
			sent[i] = paths[rank]
		}
		msgs, again, err := c.batchOnce(ctx, sent)
		var se *statusError
		switch {
		case err == nil:
			next := make([]int, 0, len(again))
			for i, rank := range pending {
				if slices.Contains(again, i) {
					next = append(next, rank)
				} else {
					out[rank] = msgs[i]
				}
			}
			pending = next
			if len(pending) == 0 {
				return out, nil
			}
			err = readError(&statusError{status: http.StatusTooManyRequests})
		case !errors.As(err, &se) || !throttled(se.status):
			return nil, err
		}
		if attempt == batchAttempts {
			return nil, err
		}
		if err := c.sleep(ctx, wait); err != nil {
			return nil, transportError(ctx, err)
		}
		wait *= 2
	}
}

// batchOnce sends paths as one batch request: the answers in the order of
// paths, and the ranks of the requests throttled, left nil. The batch
// itself refused is readError's, its *statusError still reachable.
func (c *client) batchOnce(ctx context.Context, paths []string) ([]*gmailMessage, []int, error) {
	base, err := url.Parse(c.base)
	if err != nil {
		return nil, nil, fmt.Errorf("gmail: base URL: %w", err)
	}
	tok, err := c.tokens.Token(ctx)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // the port's errors, wrapped by oauth
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for i, p := range paths {
		pw, err := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/http"}, "Content-Id": {"<" + strconv.Itoa(i) + ">"}})
		if err != nil {
			return nil, nil, fmt.Errorf("gmail: batch: %w", err)
		}
		_, _ = fmt.Fprintf(pw, "GET %s/%s HTTP/1.1\r\nAccept: application/json\r\n\r\n", base.Path, p)
	}
	if err := mw.Close(); err != nil {
		return nil, nil, fmt.Errorf("gmail: batch: %w", err)
	}
	endpoint := url.URL{Scheme: base.Scheme, Host: base.Host, Path: batchPath}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), &body)
	if err != nil {
		return nil, nil, fmt.Errorf("gmail: request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok.Access)
	req.Header.Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
		se := &statusError{status: resp.StatusCode, authenticate: resp.Header.Get("WWW-Authenticate")}
		_ = json.Unmarshal(data, &se.body) // best effort: the status is what counts
		return nil, nil, readError(se)
	}
	return c.answers(ctx, resp, len(paths))
}

// answers reads the parts of a batch's answer, each matched to its request
// by its Content-ID (response-<n>), else by its rank. Every request must be
// answered exactly once: an answer cut short, or a request left unanswered,
// is a transport error, never a message gone — a gone message is forgotten
// from the index, a transient fault must not be. A request throttled (429,
// 5xx) is answered nil, its rank returned to be sent again.
func (c *client) answers(ctx context.Context, resp *http.Response, n int) ([]*gmailMessage, []int, error) {
	_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || params["boundary"] == "" {
		return nil, nil, errors.New("gmail: unreadable batch answer: not multipart")
	}
	out := make([]*gmailMessage, n)
	answered := make([]bool, n)
	var again []int
	reader := multipart.NewReader(io.LimitReader(resp.Body, maxResponse), params["boundary"])
	for rank := 0; ; rank++ {
		part, err := reader.NextPart()
		// The closing boundary is a bare io.EOF; a wrapped one is an answer cut
		// short, a transport error.
		if err == io.EOF { //nolint:errorlint // a bare EOF only, see above
			if slices.Contains(answered, false) {
				return nil, nil, fmt.Errorf("gmail: batch answer: %w", email.ErrUnreachable)
			}
			return out, again, nil
		}
		if err != nil {
			return nil, nil, transportError(ctx, err)
		}
		i := rank
		if id, ok := strings.CutPrefix(strings.Trim(part.Header.Get("Content-Id"), "<>"), "response-"); ok {
			if v, err := strconv.Atoi(id); err == nil {
				i = v
			}
		}
		if i < 0 || i >= n || answered[i] {
			return nil, nil, errors.New("gmail: unreadable batch answer: unknown or repeated request")
		}
		answered[i] = true
		msg, retry, err := answer(part)
		if err != nil {
			return nil, nil, err
		}
		if retry {
			again = append(again, i)
		}
		out[i] = msg
	}
}

// answer is one answer of a batch: the message, nil when it is gone, or
// retry when it was throttled (429, 5xx).
func answer(part io.Reader) (msg *gmailMessage, retry bool, err error) {
	resp, err := http.ReadResponse(bufio.NewReader(part), nil)
	if err != nil {
		return nil, false, fmt.Errorf("gmail: unreadable batch answer: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, false, fmt.Errorf("gmail: unreadable batch answer: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	if throttled(resp.StatusCode) {
		return nil, true, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		se := &statusError{status: resp.StatusCode}
		_ = json.Unmarshal(data, &se.body) // best effort: the status is what counts
		return nil, false, readError(se)
	}
	var m gmailMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, false, fmt.Errorf("gmail: unreadable answer: %w", err)
	}
	return &m, false, nil
}
