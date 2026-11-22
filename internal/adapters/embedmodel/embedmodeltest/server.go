// Package embedmodeltest serves a model file over HTTP for the tests: Range
// requests, an interruption after a number of bytes, a stall, a server that
// ignores ranges, and the requests it received.
package embedmodeltest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
)

// Server serves one model file.
type Server struct {
	*httptest.Server
	Content []byte

	mu          sync.Mutex
	cutAfter    int64 // > 0: the next response stops after this many bytes
	stallAfter  int64 // > 0: the next response stalls after this many bytes
	resume      chan struct{}
	ignoreRange bool
	status      int
	ranges      []string // the Range header of each request, "" for none
}

// New serves content at /model.gguf.
func New(content []byte) *Server {
	s := &Server{Content: content}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// Spec is a model spec pointing at the server, with the content's checksum.
func (s *Server) Spec() embedmodel.Spec {
	sum := sha256.Sum256(s.Content)
	return embedmodel.Spec{
		ID: "test-model", URL: s.URL + "/model.gguf", SHA256: hex.EncodeToString(sum[:]),
		Size: int64(len(s.Content)), File: "model.gguf", Dimensions: 64,
	}
}

// CutAfter makes the next response stop after n bytes, as a lost
// connection.
func (s *Server) CutAfter(n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cutAfter = n
}

// StallAfter makes the next response send n bytes, then nothing until
// Resume, or until the client leaves.
func (s *Server) StallAfter(n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stallAfter = n
	s.resume = make(chan struct{})
}

// Resume lets a stalled response send the rest of the file.
func (s *Server) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resume != nil {
		close(s.resume)
		s.resume = nil
	}
}

// Close resumes a stalled response, then stops the server.
func (s *Server) Close() {
	s.Resume()
	s.Server.Close()
}

// IgnoreRange makes the server answer every request with the whole file.
func (s *Server) IgnoreRange() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ignoreRange = true
}

// Fail makes every request answer status.
func (s *Server) Fail(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

// Ranges returns the Range header of every request so far.
func (s *Server) Ranges() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.ranges...)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.ranges = append(s.ranges, r.Header.Get("Range"))
	cut, ignore, status := s.cutAfter, s.ignoreRange, s.status
	stall, resume := s.stallAfter, s.resume
	s.cutAfter, s.stallAfter = 0, 0
	s.mu.Unlock()
	if status != 0 {
		http.Error(w, http.StatusText(status), status)
		return
	}
	if ignore {
		r.Header.Del("Range")
	}
	if cut > 0 {
		w.Header().Set("Content-Length", strconv.Itoa(len(s.Content)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(s.Content[:cut])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		panic(http.ErrAbortHandler) // drops the connection mid-body
	}
	if stall > 0 {
		w.Header().Set("Content-Length", strconv.Itoa(len(s.Content)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(s.Content[:stall])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-resume:
			_, _ = w.Write(s.Content[stall:])
		case <-r.Context().Done():
		}
		return
	}
	http.ServeContent(w, r, "model.gguf", time.Time{}, bytes.NewReader(s.Content))
}
