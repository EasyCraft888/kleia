// Package docextract extracts the text of documents with anydoc (Firecrawl,
// MIT) compiled to WASI and run in-process under wazero (ADR 0030): no
// process, no network, no file system. The module is embedded, gzip
// compressed, with its SHA-256; tools/anydoc-wasm holds its source and
// `task anydoc:build` rebuilds it.
package docextract

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"

	"github.com/easycraft/kleia/internal/ports"
)

//go:embed anydoc.wasm.gz
var module []byte

//go:embed anydoc.wasm.sha256
var moduleSum string

// The defaults of an Extractor.
const (
	// DefaultMemoryBytes bounds the memory of one extraction.
	DefaultMemoryBytes = 512 << 20
	// DefaultConcurrency is the number of extractions run at once.
	DefaultConcurrency = 2
	// DefaultTimeout bounds one extraction.
	DefaultTimeout = time.Minute
	// DefaultCacheBytes bounds the texts kept from the last extractions.
	DefaultCacheBytes = 16 << 20
)

// wasmPage is the size of a WebAssembly memory page.
const wasmPage = 64 << 10

// The exit codes of the module (tools/anydoc-wasm/src/main.rs).
const (
	exitEncrypted = 4
)

// pageBreak separates the pages of a PDF in the module's output.
const pageBreak = "\f"

// Options tunes an Extractor; a zero field takes its default.
type Options struct {
	// CacheDir is where wazero keeps the module compiled to machine code,
	// so that only the first start compiles it (seconds); empty: in
	// memory only. It holds code Kleia runs: it must be a protected zone.
	CacheDir    string
	MemoryBytes int64
	Concurrency int
	Timeout     time.Duration
	CacheBytes  int
}

// Extractor is the ports.TextExtractor of anydoc. The module is compiled
// once, at the first extraction or by Warm; every extraction runs in a
// fresh instance, with stdin and stdout only.
type Extractor struct {
	opts  Options
	slots chan struct{}

	mu       sync.Mutex
	runtime  wazero.Runtime
	compiled wazero.CompiledModule

	cache *textCache
}

var _ ports.TextExtractor = (*Extractor)(nil)

// New returns an Extractor; nothing is compiled yet.
func New(opts Options) *Extractor {
	if opts.MemoryBytes <= 0 {
		opts.MemoryBytes = DefaultMemoryBytes
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = DefaultConcurrency
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.CacheBytes <= 0 {
		opts.CacheBytes = DefaultCacheBytes
	}
	return &Extractor{opts: opts, slots: make(chan struct{}, opts.Concurrency), cache: newTextCache(opts.CacheBytes)}
}

// Warm compiles the module ahead of the first extraction: the application
// calls it in the background at startup.
func (e *Extractor) Warm(ctx context.Context) error {
	_, _, err := e.compile(ctx)
	return err
}

// Close frees the runtime and its compiled module.
func (e *Extractor) Close(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.runtime == nil {
		return nil
	}
	err := e.runtime.Close(ctx)
	e.runtime, e.compiled = nil, nil
	if err != nil {
		return fmt.Errorf("docextract: %w", err)
	}
	return nil
}

// Extract returns the text of a document: page by page for a PDF. An
// encrypted document is ports.ErrDocumentEncrypted; one the module cannot
// read, over its memory or its time, is ports.ErrDocumentUnreadable. The
// texts of the last documents are kept: the same bytes are not extracted
// twice in a row.
func (e *Extractor) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	sum := sha256.Sum256(data)
	key := hex.EncodeToString(sum[:])
	if text, ok := e.cache.get(key); ok {
		return text, nil
	}
	out, err := e.run(ctx, data)
	if err != nil {
		return ports.ExtractedText{}, err
	}
	var text ports.ExtractedText
	if isPDF(mediaType) {
		text.Pages = strings.Split(out, pageBreak)
	} else {
		text.Text = out
	}
	e.cache.put(key, text)
	return text, nil
}

func isPDF(mediaType string) bool {
	base, _, _ := strings.Cut(mediaType, ";")
	return strings.TrimSpace(base) == "application/pdf"
}

// run runs the module once on data, within a slot, and returns its output.
func (e *Extractor) run(ctx context.Context, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("docextract: %w", err)
	}
	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	case <-ctx.Done():
		return "", fmt.Errorf("docextract: %w", ctx.Err())
	}
	rt, compiled, err := e.compile(ctx)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, e.opts.Timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	// No file system, no environment, no clock beyond the defaults: the
	// bytes in, the text out.
	cfg := wazero.NewModuleConfig().WithName("").WithArgs("anydoc").
		WithStdin(bytes.NewReader(data)).WithStdout(&stdout).WithStderr(&stderr)
	mod, err := rt.InstantiateModule(ctx, compiled, cfg)
	if mod != nil {
		_ = mod.Close(ctx)
	}
	var exit *sys.ExitError
	switch {
	case err == nil:
		return stdout.String(), nil
	case ctx.Err() != nil:
		// Cancelled, or over the time of one extraction.
		return "", fmt.Errorf("docextract: %w", errors.Join(ports.ErrDocumentUnreadable, ctx.Err()))
	case errors.As(err, &exit) && exit.ExitCode() == exitEncrypted:
		return "", fmt.Errorf("docextract: %w", ports.ErrDocumentEncrypted)
	case errors.As(err, &exit):
		return "", fmt.Errorf("docextract: exit %d %s: %w", exit.ExitCode(), strings.TrimSpace(stderr.String()), ports.ErrDocumentUnreadable)
	}
	// A trap: the memory cap reached, a panic of the module.
	return "", fmt.Errorf("docextract: %w", errors.Join(ports.ErrDocumentUnreadable, err))
}

// compile builds the runtime and compiles the module, once; a failure is
// tried again at the next call.
func (e *Extractor) compile(ctx context.Context) (wazero.Runtime, wazero.CompiledModule, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.compiled != nil {
		return e.runtime, e.compiled, nil
	}
	wasm, err := Module()
	if err != nil {
		return nil, nil, err
	}
	cfg := wazero.NewRuntimeConfigCompiler().
		WithMemoryLimitPages(uint32(e.opts.MemoryBytes / wasmPage)). //nolint:gosec // G115: bounded by the option, a few GiB at most
		WithCloseOnContextDone(true)
	if e.opts.CacheDir != "" {
		if cache, err := wazero.NewCompilationCacheWithDir(e.opts.CacheDir); err == nil {
			cfg = cfg.WithCompilationCache(cache)
		}
	}
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		_ = rt.Close(ctx)
		return nil, nil, fmt.Errorf("docextract: wasi: %w", err)
	}
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, nil, fmt.Errorf("docextract: compile: %w", err)
	}
	e.runtime, e.compiled = rt, compiled
	return rt, compiled, nil
}

// Module returns the embedded module, decompressed and checked against its
// SHA-256.
func Module() ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(module))
	if err != nil {
		return nil, fmt.Errorf("docextract: module: %w", err)
	}
	wasm, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("docextract: module: %w", err)
	}
	want, _, _ := strings.Cut(strings.TrimSpace(moduleSum), " ")
	sum := sha256.Sum256(wasm)
	if got := hex.EncodeToString(sum[:]); got != want {
		return nil, fmt.Errorf("docextract: module checksum %s, want %s", got, want)
	}
	return wasm, nil
}
