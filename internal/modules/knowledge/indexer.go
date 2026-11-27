// Package knowledge is the semantic search module (E16): a background
// indexer of the files and folders the user chose and of the sources fed
// to it through ports.KnowledgeFeed — Kleia's own content (the notes, the
// conversations, the memory, ADR 0066) and the mail (ADR 0068) —, and the
// knowledge.search tool over the index.
//
// Every path goes through fsguard: the guard's allowed roots are the user's
// sources, its protected zones those of the application, so a source that
// contains Kleia's own folders never indexes them, and a symbolic link
// cannot lead outside the sources.
package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// ID is the module, and the prefix of its tools.
const ID = "knowledge"

// Defaults of the indexer.
const (
	// DefaultBatch is the number of chunks per embedding request.
	DefaultBatch = 16
	// DefaultMaxFileSize: a larger file is not indexed.
	DefaultMaxFileSize = 2 << 20
	// DefaultRescan is the delay between two passes when nothing asks
	// for one: a file changed by hand is seen within it.
	DefaultRescan = 5 * time.Minute
)

// State of the indexer.
type State string

// States of the indexer.
const (
	Idle     State = "idle"
	Indexing State = "indexing"
	Failed   State = "failed"
)

// Progress is the state of the indexer, as the interface shows it.
type Progress struct {
	State State `json:"state"`
	// Files is the number of items of the sources (files, notes…), Done
	// how many are up to date in the index.
	Files int `json:"files"`
	Done  int `json:"done"`
	// Current is the file being embedded.
	Current string `json:"current,omitempty"`
	// Accounts are the counts of the sources the feeds list, by kind and
	// account (the mail of an email account): Total is what the sources
	// keep, Done how many are up to date in the index.
	Accounts []AccountProgress `json:"accounts,omitempty"`
	// Failures are the accounts a feed could not list or read in the
	// pass: their indexed items are held, and the pass goes on.
	Failures []Failure `json:"failures,omitempty"`
	// Error is the code of the failure that stopped the last pass: the
	// embedder's or the store's, never an account's.
	Error errcode.Code `json:"error,omitempty"`
	// Failed are the files of the sources the pass could not index (a
	// document unreadable, encrypted, over a limit…), at most MaxFailed;
	// FailedCount counts them all.
	Failed      []NotIndexed `json:"failed,omitempty"`
	FailedCount int          `json:"failedCount,omitempty"`
}

// AccountProgress is the progress of one account of a feed.
type AccountProgress struct {
	Kind    string `json:"kind"`
	Account string `json:"account"`
	Total   int    `json:"total"`
	Done    int    `json:"done"`
	// Skipped counts the documents of its items the pass skipped (the
	// attachments of the mail, ADR 0068): over the size or of a type the
	// limits leave out, no module to read them, their text not extracted.
	Skipped int `json:"skipped,omitempty"`
}

// Failure is an account a feed could not list or read: its code names the
// account (email.auth_failed {account}…). It is also an email rule naming
// a contact or a group that no longer resolves, in the source of the
// account: knowledge.contact_unresolved, with Rule and Dimension (ADR
// 0081); the pass goes on, the rule includes nothing.
type Failure struct {
	Kind    string       `json:"kind"`
	Account string       `json:"account"`
	Code    errcode.Code `json:"code"`
	// Rule and Dimension are the reference and the dimension of an email
	// rule that did not resolve (knowledge.contact_unresolved).
	Rule      string `json:"rule,omitempty"`
	Dimension string `json:"dimension,omitempty"`
}

// Deps are what the indexer needs; the composition root provides them.
type Deps struct {
	Index ports.KnowledgeIndex
	// Embedder returns the embedder of the current settings, or why there
	// is none (a provider no longer in the settings).
	Embedder func() (ports.Embedder, error)
	// Sources returns the file sources of every scope the user made
	// (ADR 0064): a file kept by one of them is indexed, once.
	Sources func() []scope.FileSource
	// Scopes returns the scopes the user made: the sources of the feeds'
	// kinds. nil is no scope.
	Scopes func() []ports.KnowledgeScope
	// Content are the feeds of Kleia's own content (ADR 0066, 0068): the
	// notes, the conversations, the memory. They are indexed before the
	// files, and counted with them.
	Content []ports.KnowledgeFeed
	// Feeds are the feeds of other modules (ADR 0068): the mail, the
	// contacts (ADR 0081). They are indexed after the files, in order, and
	// counted by account.
	Feeds []ports.KnowledgeFeed
	// Contacts resolves the email rules naming a contact or a group, again
	// at every pass (ADR 0081); nil resolves none.
	Contacts *ContactRules
	// Protected are the protected zones of the application.
	Protected []string
	// Code maps an embedding failure to its error code.
	Code func(error) errcode.Code
	// Changed, if set, receives every progress.
	Changed func(Progress)
	// Extractor reads the text of the documents (.pdf, .docx, .xlsx,
	// .pptx): the document analysis router (ADR 0057, 0066). Nil: they are
	// not indexed.
	Extractor ports.TextExtractor
	// DocumentLimits, read at each pass, are the limits of a document;
	// nil, or a zero field, is the default.
	DocumentLimits func() DocumentLimits
	// AttachmentLimits, read at each pass, are the limits of the documents
	// the feeds hand (the attachments of the mail, ADR 0068); nil, or a
	// zero field, is the default.
	AttachmentLimits func() ports.KnowledgeAttachmentLimits
	// Batch, MaxFileSize and Rescan: zero is the default.
	Batch       int
	MaxFileSize int64
	Rescan      time.Duration
}

// Indexer keeps the index in sync with the user's sources. A pass embeds
// the files whose content changed since they were indexed (a SHA-256 of the
// content), each one stored as soon as it is embedded: a pass stopped by a
// restart resumes with the files left. Files no longer in the sources,
// deleted or in a source the user removed, are forgotten first, and so are
// the items of Kleia's own content no longer listed; that content is
// indexed before the files. Then each feed of another module is indexed
// the same way (feed.go).
type Indexer struct {
	deps    Deps
	trigger chan struct{}

	run      sync.Mutex // one pass at a time
	mu       sync.Mutex
	progress Progress
	stop     context.CancelFunc // cancels the running pass, if any

	write   sync.Mutex                  // an item of a feed stored, or deleted
	deleted map[ports.KnowledgeRef]bool // items deleted since the pass listed
	// failures are the documents that could not be indexed, by reference;
	// generation counts the Retry calls that forgot them.
	failures   map[string]failure
	generation int
}

// New returns an idle indexer.
func New(d Deps) *Indexer {
	if d.Batch <= 0 {
		d.Batch = DefaultBatch
	}
	if d.MaxFileSize <= 0 {
		d.MaxFileSize = DefaultMaxFileSize
	}
	if d.Rescan <= 0 {
		d.Rescan = DefaultRescan
	}
	if d.Code == nil {
		d.Code = func(error) errcode.Code { return errcode.KnowledgeEmbedderUnavailable }
	}
	return &Indexer{deps: d, trigger: make(chan struct{}, 1), progress: Progress{State: Idle}}
}

// Progress returns the current state.
func (ix *Indexer) Progress() Progress {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	return ix.progress
}

func (ix *Indexer) set(p Progress) {
	// A copy: the pass goes on counting in its own.
	p.Failed, p.Accounts, p.Failures = slices.Clone(p.Failed), slices.Clone(p.Accounts), slices.Clone(p.Failures)
	ix.mu.Lock()
	ix.progress = p
	ix.mu.Unlock()
	if ix.deps.Changed != nil {
		ix.deps.Changed(p)
	}
}

// Trigger asks for a pass as soon as possible (the sources or the embedder
// changed). It cancels the running pass, which read the old settings: a
// source the user removed is not read any further, and no more text is sent
// to an embedder the user switched away from. Every file embedded so far is
// stored, so the next pass, with the new settings, loses nothing.
func (ix *Indexer) Trigger() {
	ix.mu.Lock()
	if ix.stop != nil {
		ix.stop()
	}
	ix.mu.Unlock()
	ix.Nudge()
}

// Nudge asks for a pass after the running one, which it never cancels: an
// item of Kleia's own content was written (ADR 0066).
func (ix *Indexer) Nudge() {
	select {
	case ix.trigger <- struct{}{}:
	default:
	}
}

// Start runs passes in the background until ctx ends: one at once, then
// one on each Trigger or Nudge, or after the rescan delay.
func (ix *Indexer) Start(ctx context.Context) {
	go func() {
		for {
			// A pass cancelled by Trigger is not a failure: the next one
			// starts at once.
			if err := ix.Run(ctx); err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				slog.Warn("knowledge: indexing failed", "err", err)
			}
			timer := time.NewTimer(ix.deps.Rescan)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-ix.trigger:
				timer.Stop()
			case <-timer.C:
			}
		}
	}()
}

// file is a file of the sources.
type file struct {
	ref  string // the path under the source, as the user sees it
	real string // the path resolved by the guard, to read
}

// Run makes one pass, until ctx ends or Trigger cancels it.
func (ix *Indexer) Run(ctx context.Context) error {
	ix.run.Lock()
	defer ix.run.Unlock()
	// The pass is cancellable before it reads the settings: a Trigger that
	// comes earlier finds no pass to cancel, and this one reads the new
	// settings.
	ctx, cancel := context.WithCancel(ctx)
	ix.mu.Lock()
	ix.stop = cancel
	ix.mu.Unlock()
	defer func() {
		ix.mu.Lock()
		ix.stop = nil
		ix.mu.Unlock()
		cancel()
	}()
	emb, err := ix.deps.Embedder()
	if err != nil {
		return ix.fail(ctx, Progress{}, fmt.Errorf("knowledge: embedder: %w", err))
	}
	if _, err := ix.deps.Index.SetModel(ctx, emb.Model()); err != nil {
		return ix.fail(ctx, Progress{}, fmt.Errorf("knowledge: model: %w", err))
	}
	files := ix.collect()
	indexed, err := ix.deps.Index.Sources(ctx)
	if err != nil {
		return ix.fail(ctx, Progress{}, fmt.Errorf("knowledge: sources: %w", err))
	}
	// Forget first: what the user removed leaves the index before anything
	// is embedded.
	wanted := map[string]bool{}
	for _, f := range files {
		wanted[f.ref] = true
	}
	fingerprints := map[string]string{}
	for _, s := range indexed {
		if s.Kind != ports.KnowledgeFile {
			continue
		}
		if !wanted[s.Ref] {
			if err := ix.deps.Index.Forget(ctx, s.KnowledgeRef); err != nil {
				return ix.fail(ctx, Progress{}, fmt.Errorf("knowledge: forget %s: %w", s.Ref, err))
			}
			continue
		}
		fingerprints[s.Ref] = s.Fingerprint
	}
	content, items, err := ix.listContent(ctx, indexed)
	if err != nil {
		return ix.fail(ctx, Progress{}, err)
	}

	docs := &documentPass{emb: emb, limits: ix.documentLimits(), attachments: ix.attachmentLimits()}
	var generation int
	docs.failures, generation = ix.remembered()
	defer ix.remember(docs.failures, generation, wanted)
	p := Progress{State: Indexing, Files: items + len(files)}
	ix.set(p)
	for _, l := range content {
		if err := ix.items(ctx, docs, l, &p); err != nil {
			return ix.fail(ctx, p, err)
		}
	}
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return ix.stopped(p, err)
		}
		if _, ok := mediaTypeOf(f.ref); ok {
			if err := ix.document(ctx, docs, f, fingerprints[f.ref], &p); err != nil {
				return ix.fail(ctx, p, err)
			}
			p.Done++
			p.Current = ""
			ix.set(p)
			continue
		}
		text, ok := ix.read(f.real)
		if !ok {
			// Not indexable (too large, not text): nothing to wait for, and
			// what an earlier version left is forgotten.
			if _, was := fingerprints[f.ref]; was {
				if err := ix.deps.Index.Forget(ctx, ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: f.ref}); err != nil {
					return ix.fail(ctx, p, fmt.Errorf("knowledge: forget %s: %w", f.ref, err))
				}
			}
			p.Done++
			continue
		}
		sum := sha256.Sum256([]byte(text))
		fp := hex.EncodeToString(sum[:])
		if fingerprints[f.ref] == fp {
			p.Done++
			continue
		}
		p.Current = f.ref
		ix.set(p)
		src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: f.ref}, Fingerprint: fp}
		if err := ix.embedAndStore(ctx, emb, src, text, ports.KnowledgeMeta{}); err != nil {
			return ix.fail(ctx, p, err)
		}
		p.Done++
		p.Current = ""
		ix.set(p)
	}
	// Then the feeds of other modules: the mail (ADR 0068).
	for _, f := range ix.deps.Feeds {
		if err := ix.feed(ctx, docs, f, indexed, wanted, &p); err != nil {
			return err
		}
	}
	p.State, p.Current = Idle, ""
	ix.set(p)
	return nil
}

// listContent lists Kleia's own content, forgetting the items indexed no
// longer listed, and counts the items listed.
func (ix *Indexer) listContent(ctx context.Context, indexed []ports.KnowledgeSource) ([]listing, int, error) {
	// What was deleted before this pass lists is not listed.
	ix.write.Lock()
	ix.deleted = nil
	ix.write.Unlock()
	out := make([]listing, 0, len(ix.deps.Content))
	count := 0
	for _, f := range ix.deps.Content {
		l, err := ix.list(ctx, f, indexed)
		if err != nil {
			return nil, 0, err
		}
		l.own = true
		out = append(out, l)
		count += len(l.Items)
	}
	return out, count, nil
}

// stopped ends a pass cancelled between two sources: idle, with the counts
// so far.
func (ix *Indexer) stopped(p Progress, err error) error {
	p.State, p.Current = Idle, ""
	ix.set(p)
	return fmt.Errorf("knowledge: %w", err)
}

// embedAndStore chunks and embeds the text of a source, then replaces the
// source in the index, its chunks carrying meta.
func (ix *Indexer) embedAndStore(ctx context.Context, emb ports.Embedder, src ports.KnowledgeSource, text string, meta ports.KnowledgeMeta) error {
	chunks, err := ix.embed(ctx, emb, Chunk(text))
	if err == nil {
		// The settings may have changed during the embedding: what the
		// old ones produced is not stored.
		err = ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("knowledge: index %s: %w", src.Ref, err)
	}
	for i := range chunks {
		chunks[i].Meta = meta
	}
	if err := ix.deps.Index.Upsert(ctx, src, chunks); err != nil {
		return fmt.Errorf("knowledge: store %s: %w", src.Ref, err)
	}
	return nil
}

// documentLimits are the limits of the documents for a pass.
func (ix *Indexer) documentLimits() DocumentLimits {
	if ix.deps.DocumentLimits == nil {
		return DocumentLimits{}.withDefaults()
	}
	return ix.deps.DocumentLimits().withDefaults()
}

// fail ends a pass. A pass cancelled (shutdown, Trigger) is not failed,
// whatever error its cancellation caused.
func (ix *Indexer) fail(ctx context.Context, p Progress, err error) error {
	if ctx.Err() != nil && !errors.Is(err, ctx.Err()) {
		err = fmt.Errorf("%w (%w)", ctx.Err(), err)
	}
	p.State, p.Current, p.Error = Failed, "", ix.deps.Code(err)
	if errors.Is(err, context.Canceled) {
		p.State, p.Error = Idle, ""
	}
	ix.set(p)
	return err
}

// embed embeds the chunks of a file in batches.
func (ix *Indexer) embed(ctx context.Context, emb ports.Embedder, texts []string) ([]ports.KnowledgeChunk, error) {
	out := make([]ports.KnowledgeChunk, 0, len(texts))
	for start := 0; start < len(texts); start += ix.deps.Batch {
		batch := texts[start:min(start+ix.deps.Batch, len(texts))]
		vectors, err := emb.Embed(ctx, ports.EmbedDocument, batch)
		if err != nil {
			return nil, fmt.Errorf("knowledge: embed: %w", err)
		}
		if len(vectors) != len(batch) {
			return nil, fmt.Errorf("knowledge: %d vectors for %d chunks: %w", len(vectors), len(batch), ports.ErrEmbeddingMismatch)
		}
		for i, t := range batch {
			out = append(out, ports.KnowledgeChunk{Text: t, Vector: vectors[i]})
		}
	}
	return out, nil
}

// collect lists the text and Markdown files of the sources, through the
// guard: never in a protected zone, never through a link that leads outside
// the sources. Hidden folders (.git…) are skipped, and so is what a source
// excludes; a file kept by another source is still listed, once.
func (ix *Indexer) collect() []file {
	sources := ix.deps.Sources()
	if len(sources) == 0 {
		return nil
	}
	roots := make([]string, 0, len(sources))
	for _, s := range sources {
		roots = append(roots, s.Root)
	}
	guard, err := fsguard.New(roots, ix.deps.Protected)
	if err != nil {
		slog.Warn("knowledge: sources", "err", err)
		return nil
	}
	seen := map[string]bool{}
	var out []file
	add := func(ref string) {
		if _, document := mediaTypeOf(ref); !indexable(ref) && (!document || ix.deps.Extractor == nil) {
			return
		}
		real, err := guard.Check(ref, fsguard.Read)
		if err != nil || seen[real] {
			return
		}
		if info, err := os.Stat(real); err != nil || !info.Mode().IsRegular() {
			return
		}
		seen[real] = true
		out = append(out, file{ref: ref, real: real})
	}
	for _, src := range sources {
		info, err := os.Stat(src.Root)
		if err != nil {
			continue // a source that is gone: its files are forgotten
		}
		if !info.IsDir() {
			add(src.Root)
			continue
		}
		_ = filepath.WalkDir(src.Root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil //nolint:nilerr // an unreadable entry is skipped, the walk goes on
			}
			if src.Excludes(path) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if path != src.Root && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				if _, err := guard.Check(path, fsguard.Read); err != nil {
					return filepath.SkipDir // a protected zone
				}
				return nil
			}
			add(path)
			return nil
		})
	}
	slices.SortFunc(out, func(a, b file) int { return strings.Compare(a.ref, b.ref) })
	return out
}

// indexable: a plain-text file (ports.KnowledgeTextType), read as it is
// (read still skips a file that is not UTF-8).
func indexable(path string) bool {
	return ports.KnowledgeTextType(extOf(path))
}

// extOf is the extension of a file name, lowercase and without its dot.
func extOf(name string) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
}

// read returns the text of a file, or false for a file too large, not
// readable or not UTF-8 text.
func (ix *Indexer) read(path string) (string, bool) {
	data, err := readAtMost(path, ix.deps.MaxFileSize)
	if err != nil || !utf8.Valid(data) || slices.Contains(data, 0) {
		return "", false
	}
	return string(data), true
}
