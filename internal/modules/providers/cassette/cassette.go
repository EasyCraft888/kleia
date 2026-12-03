// Package cassette records and replays real HTTP responses of the model
// providers, to test the adapters without a network.
//
// By default, the transport replays the cassette (no network access). With
// the KLEIA_RECORD=1 environment variable, it sends the real request, then
// records the response in the cassette. Authentication headers are never
// recorded.
//
// A cassette is a status line ("HTTP 429 application/json"), the response
// headers worth replaying ("Retry-After: 30", one per line, optional), a
// blank line, then the body.
package cassette

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RecordEnv is the environment variable that enables recording.
const RecordEnv = "KLEIA_RECORD"

// recordedHeaders are the only response headers a cassette keeps: what the
// adapters read, never an authentication or a tracking header.
var recordedHeaders = []string{"Retry-After"}

// Recording tells whether the tests must record new cassettes.
func Recording() bool {
	return os.Getenv(RecordEnv) == "1"
}

// Transport replays or records a cassette.
type Transport struct {
	Path string            // cassette file (.cassette)
	Real http.RoundTripper // real transport, for recording; nil: http.DefaultTransport
}

// RoundTrip implements http.RoundTripper.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if Recording() {
		return t.record(req)
	}
	return t.replay(req)
}

func (t *Transport) replay(req *http.Request) (*http.Response, error) {
	data, err := os.ReadFile(t.Path)
	if err != nil {
		return nil, fmt.Errorf("cassette: %w (record with %s=1)", err, RecordEnv)
	}
	head, body, ok := bytes.Cut(data, []byte("\n\n"))
	if !ok {
		return nil, errors.New("cassette: invalid format")
	}
	statusLine, headerLines, _ := strings.Cut(string(head), "\n")
	var status int
	var contentType string
	if _, err := fmt.Sscanf(statusLine, "HTTP %d %s", &status, &contentType); err != nil {
		return nil, fmt.Errorf("cassette: invalid header: %w", err)
	}
	header := http.Header{"Content-Type": []string{contentType}}
	for line := range strings.Lines(headerLines) {
		name, value, found := strings.Cut(strings.TrimSpace(line), ":")
		if !found || strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("cassette: invalid header line %q", strings.TrimSpace(line))
		}
		header.Add(strings.TrimSpace(name), strings.TrimSpace(value))
	}
	return &http.Response{
		StatusCode:    status,
		Status:        strconv.Itoa(status) + " " + http.StatusText(status),
		Header:        header,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
		Proto:         "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
	}, nil
}

func (t *Transport) record(req *http.Request) (*http.Response, error) {
	real := t.Real
	if real == nil {
		real = http.DefaultTransport
	}
	var reqBody []byte
	if req.Body != nil {
		reqBody, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(reqBody))
	}
	resp, err := real.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("cassette: %w", err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("cassette: %w", err)
	}
	contentType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if err := os.MkdirAll(filepath.Dir(t.Path), 0o750); err != nil {
		return nil, fmt.Errorf("cassette: %w", err)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "HTTP %d %s\n", resp.StatusCode, contentType)
	for _, name := range recordedHeaders {
		if value := resp.Header.Get(name); value != "" {
			fmt.Fprintf(&b, "%s: %s\n", name, value)
		}
	}
	b.WriteString("\n")
	b.Write(body)
	if err := os.WriteFile(t.Path, b.Bytes(), 0o600); err != nil {
		return nil, fmt.Errorf("cassette: %w", err)
	}
	if err := writeRequest(strings.TrimSuffix(t.Path, ".cassette")+".request.json", req, reqBody); err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// writeRequest keeps the request sent, without authentication, for rereading.
func writeRequest(path string, req *http.Request, body []byte) error {
	var pretty bytes.Buffer
	if json.Indent(&pretty, body, "", "  ") != nil {
		pretty.Reset()
		pretty.Write(body)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s %s\n", req.Method, req.URL.Path)
	w := bufio.NewWriter(&b)
	_, _ = w.Write(pretty.Bytes())
	_ = w.Flush()
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		return fmt.Errorf("cassette: %w", err)
	}
	return nil
}
