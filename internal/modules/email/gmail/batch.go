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

	"github.com/easycraft/kleia/internal/modules/email"
)

// batchSize is how many requests one batch holds: Google takes 100, but
// advises 50 to stay within the per-user rate.
const batchSize = 50

// batchPath is the path of the batch endpoint of the Gmail API, under the
// API's host.
const batchPath = "/batch/gmail/v1"

// batch sends GET requests, each a path under the API's base with its
// query, as one batch request, and decodes each answer: nil for a message
// gone (404), in the order of paths. A batch or one of its requests
// refused fails the whole batch, as readError classifies it.
func (c *client) batch(ctx context.Context, paths []string) ([]*gmailMessage, error) {
	base, err := url.Parse(c.base)
	if err != nil {
		return nil, fmt.Errorf("gmail: base URL: %w", err)
	}
	tok, err := c.tokens.Token(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the port's errors, wrapped by oauth
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for i, p := range paths {
		pw, err := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/http"}, "Content-Id": {"<" + strconv.Itoa(i) + ">"}})
		if err != nil {
			return nil, fmt.Errorf("gmail: batch: %w", err)
		}
		_, _ = fmt.Fprintf(pw, "GET %s/%s HTTP/1.1\r\nAccept: application/json\r\n\r\n", base.Path, p)
	}
	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("gmail: batch: %w", err)
	}
	endpoint := url.URL{Scheme: base.Scheme, Host: base.Host, Path: batchPath}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), &body)
	if err != nil {
		return nil, fmt.Errorf("gmail: request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok.Access)
	req.Header.Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
		se := &statusError{status: resp.StatusCode, authenticate: resp.Header.Get("WWW-Authenticate")}
		_ = json.Unmarshal(data, &se.body) // best effort: the status is what counts
		return nil, readError(se)
	}
	return c.answers(ctx, resp, len(paths))
}

// answers reads the parts of a batch's answer, each matched to its request
// by its Content-ID (response-<n>), else by its rank. Every request must be
// answered exactly once: an answer cut short, or a request left unanswered,
// is a transport error, never a message gone — a gone message is forgotten
// from the index, a transient fault must not be.
func (c *client) answers(ctx context.Context, resp *http.Response, n int) ([]*gmailMessage, error) {
	_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || params["boundary"] == "" {
		return nil, errors.New("gmail: unreadable batch answer: not multipart")
	}
	out := make([]*gmailMessage, n)
	answered := make([]bool, n)
	reader := multipart.NewReader(io.LimitReader(resp.Body, maxResponse), params["boundary"])
	for rank := 0; ; rank++ {
		part, err := reader.NextPart()
		// The closing boundary is a bare io.EOF; a wrapped one is an answer cut
		// short, a transport error.
		if err == io.EOF { //nolint:errorlint // a bare EOF only, see above
			if slices.Contains(answered, false) {
				return nil, fmt.Errorf("gmail: batch answer: %w", email.ErrUnreachable)
			}
			return out, nil
		}
		if err != nil {
			return nil, transportError(ctx, err)
		}
		i := rank
		if id, ok := strings.CutPrefix(strings.Trim(part.Header.Get("Content-Id"), "<>"), "response-"); ok {
			if v, err := strconv.Atoi(id); err == nil {
				i = v
			}
		}
		if i < 0 || i >= n || answered[i] {
			return nil, errors.New("gmail: unreadable batch answer: unknown or repeated request")
		}
		answered[i] = true
		if out[i], err = answer(part); err != nil {
			return nil, err
		}
	}
}

// answer is one answer of a batch: the message, nil when it is gone.
func answer(part io.Reader) (*gmailMessage, error) {
	resp, err := http.ReadResponse(bufio.NewReader(part), nil)
	if err != nil {
		return nil, fmt.Errorf("gmail: unreadable batch answer: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, fmt.Errorf("gmail: unreadable batch answer: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		se := &statusError{status: resp.StatusCode}
		_ = json.Unmarshal(data, &se.body) // best effort: the status is what counts
		return nil, readError(se)
	}
	var msg gmailMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return nil, fmt.Errorf("gmail: unreadable answer: %w", err)
	}
	return &msg, nil
}
