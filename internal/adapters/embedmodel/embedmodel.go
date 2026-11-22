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

// Progress is the state of a download.
type Progress struct {
	Done  int64 // bytes on disk
	Total int64 // size of the file
}

// Downloader keeps the models of a folder. It is safe for concurrent use:
// one download at a time, and a file checked once is trusted for the life
// of the Downloader.
type Downloader struct {
	dir    string
	client *http.Client

	mu      sync.Mutex
	checked map[string]bool // paths verified by this Downloader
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
	return &Downloader{dir: dir, client: client, checked: map[string]bool{}}
}

// Path is where the model's file lives once downloaded.
func (d *Downloader) Path(s Spec) string { return filepath.Join(d.dir, s.File) }

// Present tells whether the model's file is in place (not checked).
func (d *Downloader) Present(s Spec) bool {
	info, err := os.Stat(d.Path(s))
	return err == nil && info.Mode().IsRegular()
}

// Ensure returns the path of the model's file, downloading it first if it
// is missing, and checking it once. progress, if set, is called as bytes
// arrive (and once at the start of a resumed download).
func (d *Downloader) Ensure(ctx context.Context, s Spec, progress func(Progress)) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	path := d.Path(s)
	if d.checked[path] {
		return path, nil
	}
	if _, err := os.Stat(path); err == nil {
		sum, err := fileSum(path)
		if err == nil && sum == s.SHA256 {
			d.checked[path] = true
			return path, nil
		}
		// A file in place that does not match: never used, downloaded again.
		if err := os.Remove(path); err != nil {
			return "", fmt.Errorf("embedmodel: removing a corrupted model: %w", err)
		}
	}
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		return "", fmt.Errorf("embedmodel: %w", err)
	}
	if err := d.download(ctx, s, path+".part", progress); err != nil {
		return "", err
	}
	if err := os.Rename(path+".part", path); err != nil {
		return "", fmt.Errorf("embedmodel: %w", err)
	}
	d.checked[path] = true
	return path, nil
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
		_, copyErr := io.Copy(io.MultiWriter(f, h, w), io.LimitReader(resp.Body, s.Size-offset+1))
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
