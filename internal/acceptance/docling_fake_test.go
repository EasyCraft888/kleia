package acceptance_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/modules/providers/cassette"
)

// The fake docling-serve of the Kleia toolkit's scenarios: the gateway's
// document upstream (toolkit_jobs_gateway_test.go). It is an httptest
// server on this machine that replays, in order, the hand-written cassettes
// of internal/adapters/docling/testdata and keeps what each request
// carried. No network.

// doclingCassettes is where docling-serve's answers are.
var doclingCassettes = filepath.Join("..", "adapters", "docling", "testdata", "handwritten")

// doclingSilence is the answer of a server that never answers.
const doclingSilence = "silence"

// doclingRequest is what one request to docling-serve carried.
type doclingRequest struct {
	method, path, apiKey string
	host                 string
	fields               map[string][]string
	fileName             string
	fileSum              [sha256.Size]byte
	files                int
	formErr              error
}

// doclingFake is docling-serve: request i gets the cassette i.
type doclingFake struct {
	srv *httptest.Server

	mu       sync.Mutex
	answers  []string
	requests []doclingRequest
}

func newDoclingFake() *doclingFake {
	f := &doclingFake{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

func (f *doclingFake) received() []doclingRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]doclingRequest(nil), f.requests...)
}

func (f *doclingFake) serve(w http.ResponseWriter, r *http.Request) {
	req := readDoclingRequest(r)
	f.mu.Lock()
	f.requests = append(f.requests, req)
	n := len(f.requests)
	var answer string
	if n <= len(f.answers) {
		answer = f.answers[n-1]
	}
	f.mu.Unlock()
	switch answer {
	case "":
		http.Error(w, "docling-serve: no answer left for the request "+strconv.Itoa(n)+" (a retry?)", http.StatusTeapot)
		return
	case doclingSilence:
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
		return
	}
	resp, err := (&cassette.Transport{Path: filepath.Join(doclingCassettes, answer+".cassette")}).RoundTrip(r)
	if err != nil {
		http.Error(w, "docling-serve: "+err.Error(), http.StatusTeapot)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// readDoclingRequest reads the multipart form of a conversion request.
func readDoclingRequest(r *http.Request) doclingRequest {
	req := doclingRequest{method: r.Method, path: r.URL.Path, apiKey: r.Header.Get("X-Api-Key"), host: r.Host, fields: map[string][]string{}}
	mr, err := r.MultipartReader()
	if err != nil {
		req.formErr = fmt.Errorf("the request is not a multipart form: %w", err)
		return req
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return req
		}
		if err != nil {
			req.formErr = fmt.Errorf("reading the form: %w", err)
			return req
		}
		data, err := io.ReadAll(part)
		if err != nil {
			req.formErr = fmt.Errorf("reading the form: %w", err)
			return req
		}
		if part.FormName() == "files" {
			req.files++
			req.fileName, req.fileSum = part.FileName(), sha256.Sum256(data)
			continue
		}
		req.fields[part.FormName()] = append(req.fields[part.FormName()], string(data))
	}
}

// mib is n MiB.
func mib(n int64) int64 { return n << 20 }

// conversionRequest checks a conversion request: one file, of extension
// ext, holding data as it is (data nil: any bytes; name names them),
// asking for Markdown with OCR and the images as placeholders.
func conversionRequest(r doclingRequest, data []byte, name, ext string) error {
	if r.formErr != nil {
		return r.formErr
	}
	if r.files != 1 || (data != nil && r.fileSum != sha256.Sum256(data)) {
		return fmt.Errorf("the form holds %d files %q, want the bytes of %s alone", r.files, r.fileName, name)
	}
	if !strings.HasSuffix(r.fileName, "."+ext) {
		return fmt.Errorf("the file is named %q, want a %q file", r.fileName, ext)
	}
	if f := fmt.Sprint(r.fields["to_formats"]); f != "[md]" {
		return fmt.Errorf("the request asked for the formats %s, want [md]", f)
	}
	if o := fmt.Sprint(r.fields["do_ocr"]); o != "[true]" {
		return fmt.Errorf("the request asked for OCR %s, want [true]", o)
	}
	if m := fmt.Sprint(r.fields["image_export_mode"]); m != "[placeholder]" {
		return fmt.Errorf("the request asked for the images as %s, want [placeholder]", m)
	}
	return nil
}
