// Package embedmodel downloads the local embedding model on first use
// (ADR 0014): from a pinned revision, through a temporary file that resumes
// after an interruption, checked by SHA-256 before it is moved into place.
// A partial or corrupted file is never used.
package embedmodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Spec is an embedding model Kleia can download.
type Spec struct {
	// ID names the model in the index: a change of ID is a change of model.
	ID string
	// URL is the file at a pinned revision.
	URL string
	// SHA256 is the checksum of the file.
	SHA256 string
	// Size is the size of the file, in bytes.
	Size int64
	// File is the name of the file in the models folder.
	File string
	// Dimensions is the size of the model's vectors.
	Dimensions int
	// QueryPrefix and DocumentPrefix are added before a query and before a
	// document; empty for a model that needs none.
	QueryPrefix, DocumentPrefix string
	// Pooling is llama-server's --pooling for the model; empty keeps the
	// model's own.
	Pooling string
}

// Granite is the default local model: granite-embedding-311m-multilingual-r2
// (IBM, Apache-2.0), quantised to Q8_0. It needs no prefix.
var Granite = Spec{
	ID:         "granite-embedding-311m-multilingual-r2-q8_0",
	URL:        "https://huggingface.co/mykor/granite-embedding-311m-multilingual-r2-GGUF/resolve/4413a1d4c63ed0aeda030202ad982a613a91f9ea/granite-embedding-311M-multilingual-r2-Q8_0.gguf",
	SHA256:     "960116d274ff796e65713a984c4d3de52999795512c64a02bb162e231fa1f3f8",
	Size:       347018080,
	File:       "granite-embedding-311m-multilingual-r2-Q8_0.gguf",
	Dimensions: 768,
}

// Failures of a download.
var (
	// ErrUnavailable means the model could not be downloaded (network
	// failure, non-2xx status).
	ErrUnavailable = errors.New("embedmodel: download failed")
	// ErrCorrupted means the downloaded file does not match its checksum;
	// it was deleted.
	ErrCorrupted = errors.New("embedmodel: checksum mismatch")
)

// DefaultIdleTimeout is how long a download waits for its next bytes
// before it fails: a stalled connection fails with ErrUnavailable, and the
// next Ensure resumes from what arrived.
const DefaultIdleTimeout = 60 * time.Second

// errStalled is a download that received nothing for the idle timeout.
var errStalled = errors.New("embedmodel: no data received")

// Progress is the state of a download.
type Progress struct {
	Done  int64 // bytes on disk
	Total int64 // size of the file
}

// Downloader keeps the models of a folder. It is safe for concurrent use:
// one download per file, shared by every caller of Ensure, and a file
// checked once is trusted for the life of the Downloader.
type Downloader struct {
	dir    string
	client *http.Client
	idle   time.Duration

	mu      sync.Mutex
	checked map[string]bool    // paths verified by this Downloader
	flights map[string]*flight // downloads in progress, by path
}

// flight is a download in progress. It runs under its own context, so that
// a caller who leaves does not stop it for the others; it stops when the
// last one leaves.
type flight struct {
	done    chan struct{}
	err     error // set before done is closed
	waiters int   // callers waiting; 0 once all left, under Downloader.mu
	cancel  context.CancelFunc
}

// New returns a downloader into dir; nil client is a client without a
// global timeout (a download takes minutes), with a 30 s header timeout.
func New(dir string, client *http.Client) *Downloader {
	if client == nil {
		client = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ResponseHeaderTimeout: 30 * time.Second,
		}}
	}
	return &Downloader{dir: dir, client: client, idle: DefaultIdleTimeout,
		checked: map[string]bool{}, flights: map[string]*flight{}}
}

// SetIdleTimeout changes DefaultIdleTimeout; call it before any Ensure.
func (d *Downloader) SetIdleTimeout(t time.Duration) { d.idle = t }

// Path is where the model's file lives once downloaded.
func (d *Downloader) Path(s Spec) string { return filepath.Join(d.dir, s.File) }

// Present tells whether the model's file is in place (not checked).
func (d *Downloader) Present(s Spec) bool {
	info, err := os.Stat(d.Path(s))
	return err == nil && info.Mode().IsRegular()
}

// Ensure returns the path of the model's file, downloading it first if it
// is missing, and checking it once. progress, if set, is called as bytes
// arrive (and once at the start of a resumed download); a caller that joins
// a download in progress does not receive its progress.
//
// Ensure returns when ctx ends, without waiting for the download: the
// download goes on for the other callers, and stops when none is left.
func (d *Downloader) Ensure(ctx context.Context, s Spec, progress func(Progress)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("embedmodel: %w", err)
	}
	path := d.Path(s)
	d.mu.Lock()
	if d.checked[path] {
		d.mu.Unlock()
		return path, nil
	}
	f := d.flights[path]
	if f == nil || f.waiters == 0 {
		// None, or one every caller left, which is stopping: this one
		// starts once it has, and resumes from its partial file.
		f = d.launch(s, progress, f)
	}
	f.waiters++
	d.mu.Unlock()
	select {
	case <-f.done:
		if f.err != nil {
			return "", f.err
		}
		return path, nil
	case <-ctx.Done():
		d.mu.Lock()
		f.waiters--
		if f.waiters == 0 {
			f.cancel()
		}
		d.mu.Unlock()
		return "", fmt.Errorf("embedmodel: %w", ctx.Err())
	}
}

// launch starts a download of s, after prev if there is one. Called with
// d.mu held.
func (d *Downloader) launch(s Spec, progress func(Progress), prev *flight) *flight {
	path := d.Path(s)
	ctx, cancel := context.WithCancel(context.Background())
	f := &flight{done: make(chan struct{}), cancel: cancel}
	d.flights[path] = f
	go func() {
		defer cancel()
		if prev != nil {
			<-prev.done // one writer of the partial file at a time
		}
		err := d.fetch(ctx, s, progress)
		d.mu.Lock()
		if err == nil {
			d.checked[path] = true
		}
		if d.flights[path] == f {
			delete(d.flights, path)
		}
		f.err = err
		d.mu.Unlock()
		close(f.done)
	}()
	return f
}

// fetch checks the file in place, or downloads it.
func (d *Downloader) fetch(ctx context.Context, s Spec, progress func(Progress)) error {
	path := d.Path(s)
	if _, err := os.Stat(path); err == nil {
		sum, err := fileSum(path)
		if err == nil && sum == s.SHA256 {
			return nil
		}
		// A file in place that does not match: never used, downloaded again.
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("embedmodel: removing a corrupted model: %w", err)
		}
	}
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		return fmt.Errorf("embedmodel: %w", err)
	}
	if err := d.download(ctx, s, path+".part", progress); err != nil {
		return err
	}
	if err := os.Rename(path+".part", path); err != nil {
		return fmt.Errorf("embedmodel: %w", err)
	}
	return nil
}

// download completes part, resuming from its size, then checks it. A
// mismatch deletes it.
func (d *Downloader) download(ctx context.Context, s Spec, part string, progress func(Progress)) error {
	h := sha256.New()
	offset, err := hashExisting(part, h)
	if err != nil {
		return err
	}
	if offset > s.Size {
		_ = os.Remove(part)
		h.Reset()
		offset = 0
	}
	report := func(done int64) {
		if progress != nil {
			progress(Progress{Done: done, Total: s.Size})
		}
	}
	if offset < s.Size {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		if offset > 0 {
			req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
		}
		resp, err := d.client.Do(req)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		defer func() { _ = resp.Body.Close() }()
		flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
		switch {
		case offset > 0 && resp.StatusCode == http.StatusPartialContent:
		case resp.StatusCode == http.StatusOK:
			// The server ignored the range: start again from the beginning.
			flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
			h.Reset()
			offset = 0
		default:
			return fmt.Errorf("%w: %s", ErrUnavailable, resp.Status)
		}
		f, err := os.OpenFile(part, flags, 0o600) //nolint:gosec // our models folder
		if err != nil {
			return fmt.Errorf("embedmodel: %w", err)
		}
		report(offset)
		w := &progressWriter{done: offset, report: report}
		body := newIdleReader(resp.Body, d.idle, cancel)
		_, copyErr := io.Copy(io.MultiWriter(f, h, w), io.LimitReader(body, s.Size-offset+1))
		body.stop()
		if copyErr != nil && body.stalled.Load() {
			// Not the caller's cancellation: a failure, and the next Ensure
			// resumes from what arrived.
			copyErr = errStalled
		}
		closeErr := f.Close()
		if w.done != w.last {
			report(w.done)
		}
		if copyErr != nil {
			return fmt.Errorf("%w: %w", ErrUnavailable, copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("embedmodel: %w", closeErr)
		}
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != s.SHA256 {
		_ = os.Remove(part)
		return fmt.Errorf("%w: %s", ErrCorrupted, s.File)
	}
	return nil
}

// hashExisting feeds a partial file into h and returns its size; 0 when
// there is none.
func hashExisting(part string, h hash.Hash) (int64, error) {
	f, err := os.Open(part) //nolint:gosec // our models folder
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("embedmodel: %w", err)
	}
	defer func() { _ = f.Close() }()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, fmt.Errorf("embedmodel: %w", err)
	}
	return n, nil
}

func fileSum(path string) (string, error) {
	h := sha256.New()
	if _, err := hashExisting(path, h); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// idleReader cancels its request when no byte arrives for idle.
type idleReader struct {
	r       io.Reader
	idle    time.Duration
	timer   *time.Timer
	stalled atomic.Bool
}

func newIdleReader(r io.Reader, idle time.Duration, cancel context.CancelFunc) *idleReader {
	ir := &idleReader{r: r, idle: idle}
	ir.timer = time.AfterFunc(idle, func() {
		ir.stalled.Store(true)
		cancel()
	})
	return ir
}

func (ir *idleReader) Read(b []byte) (int, error) {
	n, err := ir.r.Read(b)
	if n > 0 {
		ir.timer.Reset(ir.idle)
	}
	return n, err //nolint:wrapcheck // an io.Reader returns io.EOF as is
}

func (ir *idleReader) stop() { ir.timer.Stop() }

// progressWriter reports the bytes written, at most every 256 KiB.
type progressWriter struct {
	done, last int64
	report     func(int64)
}

func (w *progressWriter) Write(b []byte) (int, error) {
	w.done += int64(len(b))
	if w.done-w.last >= 256<<10 {
		w.last = w.done
		w.report(w.done)
	}
	return len(b), nil
}
