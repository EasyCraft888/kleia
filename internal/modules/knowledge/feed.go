package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// listing is what a feed lists in a pass (ADR 0068), against the index.
type listing struct {
	feed ports.KnowledgeFeed
	ports.KnowledgeListing
	// wanted is the fingerprint of each item listed, indexed the one the
	// index holds of it.
	wanted, indexed map[string]string
	// own: Kleia's own content (Deps.Content), counted with the files;
	// otherwise the items are counted by account.
	own      bool
	accounts map[string]int // the index of each account in Progress.Accounts
	// unresolved are the email rules naming a contact or a group that did
	// not resolve in the pass (ADR 0081).
	unresolved []Unresolved
}

// list lists what the sources of f's kind keep, and forgets what the index
// holds of the kind that is neither listed nor held.
func (ix *Indexer) list(ctx context.Context, f ports.KnowledgeFeed, indexed []ports.KnowledgeSource) (listing, error) {
	kind := f.Kind()
	var sources []ports.KnowledgeScopeSource
	if ix.deps.Scopes != nil {
		for _, s := range ix.deps.Scopes() {
			for _, src := range s.Sources {
				if src.Kind == kind {
					sources = append(sources, src)
				}
			}
		}
	}
	var held []ports.KnowledgeSource
	for _, s := range indexed {
		if s.Kind == kind {
			held = append(held, s)
		}
	}
	var unresolved []Unresolved
	if kind == ports.KnowledgeEmail {
		// The rules naming a contact or a group, resolved again at every
		// pass, are sender rules for the feed (ADR 0081).
		var err error
		if sources, unresolved, err = ix.deps.Contacts.Refresh(ctx, sources); err != nil {
			return listing{}, fmt.Errorf("knowledge: resolve the contacts of the email rules: %w", err)
		}
	}
	got, err := f.List(ctx, sources, held)
	if err != nil {
		return listing{}, fmt.Errorf("knowledge: list the %s sources: %w", kind, err)
	}
	l := listing{
		feed: f, KnowledgeListing: got, wanted: make(map[string]string, len(got.Items)), indexed: map[string]string{},
		unresolved: unresolved,
	}
	for _, it := range got.Items {
		l.wanted[it.Ref] = fingerprint(it)
	}
	for _, s := range held {
		if _, ok := l.wanted[s.Ref]; !ok && !slices.Contains(got.Held, s.Ref) {
			if err := ix.deps.Index.Forget(ctx, s.KnowledgeRef); err != nil {
				return listing{}, fmt.Errorf("knowledge: forget %s %s: %w", s.Kind, s.Ref, err)
			}
			continue
		}
		l.indexed[s.Ref] = s.Fingerprint
	}
	return l, nil
}

// upToDate tells an item the pass does not read: indexed with its
// fingerprint, or still changing.
func (l listing) upToDate(it ports.KnowledgeItem) bool {
	return it.Later || l.indexed[it.Ref] == l.wanted[it.Ref]
}

// feed indexes the sources of one feed of another module, after the files
// (ADR 0068): their items are counted by account. A failing account is a
// failure of the progress, never of the pass; its items are held.
// The references listed join wanted: the failures of their documents are
// remembered after the pass.
func (ix *Indexer) feed(ctx context.Context, docs *documentPass, f ports.KnowledgeFeed, indexed []ports.KnowledgeSource, wanted map[string]bool, p *Progress) error {
	l, err := ix.list(ctx, f, indexed)
	if err != nil {
		return ix.fail(ctx, *p, err)
	}
	for _, it := range l.Items {
		wanted[it.Ref] = true
	}
	for _, fl := range l.Failures {
		p.Failures = append(p.Failures, Failure{Kind: f.Kind(), Account: fl.Account, Code: failureCode(fl.Err)})
	}
	for _, u := range l.unresolved {
		p.Failures = append(p.Failures, Failure{
			Kind: f.Kind(), Account: u.Account, Code: errcode.KnowledgeContactUnresolved,
			Rule: u.Rule.Value, Dimension: u.Rule.Dimension,
		})
	}
	l.accounts = map[string]int{}
	for _, it := range l.Items {
		i, ok := l.accounts[it.Meta.Account]
		if !ok {
			i = len(p.Accounts)
			l.accounts[it.Meta.Account] = i
			p.Accounts = append(p.Accounts, AccountProgress{Kind: f.Kind(), Account: it.Meta.Account})
		}
		if !it.Attached {
			p.Accounts[i].Total++
		}
	}
	ix.set(*p)
	if err := ix.items(ctx, docs, l, p); err != nil {
		// Stopped (Trigger, shutdown) or failed (the embedder, the store):
		// what was stored stays.
		return ix.fail(ctx, *p, err)
	}
	ix.set(*p)
	return nil
}

// done counts an item of l up to date in p; an attached one is not
// counted.
func (l listing) done(it ports.KnowledgeItem, p *Progress) {
	if it.Attached {
		return
	}
	if l.own {
		p.Done++
		return
	}
	p.Accounts[l.accounts[it.Meta.Account]].Done++
}

// skip counts in p the document of an item of l that was skipped: in its
// account, and in the list of what is not indexed unless the limits left
// it out.
func (l listing) skip(it ports.KnowledgeItem, f failure, p *Progress) {
	if !l.own {
		p.Accounts[l.accounts[it.Meta.Account]].Skipped++
	}
	if !f.quiet {
		p.notIndexed(f.why)
	}
}

// items reads, embeds and stores the items of l whose fingerprint changed,
// in one read of the feed, one at a time: each item is stored as soon as it
// is embedded, so a pass stopped half-way resumes with the items left. An
// item whose document the pass remembers skipping is counted, not read.
func (ix *Indexer) items(ctx context.Context, docs *documentPass, l listing, p *Progress) error {
	byRef := make(map[string]ports.KnowledgeItem, len(l.Items))
	var refs []string
	for _, it := range l.Items {
		if l.upToDate(it) {
			l.done(it, p)
			continue
		}
		if known, ok := docs.skipped(it.Ref, l.wanted[it.Ref]); ok {
			l.skip(it, known, p)
			l.done(it, p)
			continue
		}
		byRef[it.Ref] = it
		refs = append(refs, it.Ref)
	}
	ix.set(*p)
	if len(refs) == 0 {
		return nil
	}
	kind := l.feed.Kind()
	read := map[string]bool{}
	failures, err := l.feed.Read(ctx, refs, func(ref string, sections []ports.KnowledgeSection) error {
		it, ok := byRef[ref]
		if !ok {
			return fmt.Errorf("knowledge: the feed read %s, which it did not list", ref)
		}
		if !l.own {
			p.Current = ref
			ix.set(*p)
		}
		src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: kind, Ref: ref}, Fingerprint: l.wanted[ref]}
		if doc := documentOf(sections); doc != nil {
			if err := ix.attachment(ctx, docs, src, *doc, it.Meta, func(f failure) { l.skip(it, f, p) }); err != nil {
				return err
			}
		} else if err := ix.embedSections(ctx, docs.emb, src, sections, it.Meta); err != nil {
			return err
		}
		read[ref] = true
		l.done(it, p)
		p.Current = ""
		ix.set(*p)
		return nil
	})
	for _, fl := range failures {
		p.Failures = append(p.Failures, Failure{Kind: kind, Account: fl.Account, Code: failureCode(fl.Err)})
	}
	if err != nil {
		return err //nolint:wrapcheck // the callback's or the feed's, wrapped where they arise
	}
	if l.own {
		// Kleia's own content counts an item it could not read as done,
		// as a file that is not indexable: nothing to wait for.
		for _, ref := range refs {
			if !read[ref] {
				l.done(byRef[ref], p)
			}
		}
	}
	return nil
}

// embedSections chunks each section on its own and embeds the chunks, its
// chunks carrying its metadata, or meta when it has none; then it replaces
// the source in the index, unless it was deleted since the pass listed it.
func (ix *Indexer) embedSections(ctx context.Context, emb ports.Embedder, src ports.KnowledgeSource, sections []ports.KnowledgeSection, meta ports.KnowledgeMeta) error {
	var texts []string
	var metas []ports.KnowledgeMeta
	for _, s := range sections {
		m := s.Meta
		if reflect.ValueOf(m).IsZero() {
			m = meta
		}
		for _, c := range Chunk(s.Text) {
			texts = append(texts, c)
			metas = append(metas, m)
		}
	}
	chunks, err := ix.embed(ctx, emb, texts)
	if err == nil {
		// The settings may have changed during the embedding: what the
		// old ones produced is not stored.
		err = ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("knowledge: index %s %s: %w", src.Kind, src.Ref, err)
	}
	for i := range chunks {
		chunks[i].Meta = metas[i]
	}
	return ix.store(ctx, src, chunks)
}

// store stores an item, unless it was deleted since the pass listed it.
func (ix *Indexer) store(ctx context.Context, src ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	ix.write.Lock()
	defer ix.write.Unlock()
	if ix.deleted[src.KnowledgeRef] {
		return nil
	}
	if err := ix.deps.Index.Upsert(ctx, src, chunks); err != nil {
		return fmt.Errorf("knowledge: store %s %s: %w", src.Kind, src.Ref, err)
	}
	return nil
}

// Deleted tells the indexer an item of Kleia's own content was deleted,
// before its chunks are forgotten: the running pass, which may have listed
// it, does not store it again.
func (ix *Indexer) Deleted(ref ports.KnowledgeRef) {
	ix.write.Lock()
	defer ix.write.Unlock()
	if ix.deleted == nil {
		ix.deleted = map[ports.KnowledgeRef]bool{}
	}
	ix.deleted[ref] = true
}

// fingerprint is the item's own fingerprint, or else the SHA-256 of its
// reference, a frozen projection of its metadata and its version: the
// content behind such a reference changes only with its version, so the
// item is read again only when its metadata (a mail given another label)
// or its version did. The projection names its fields: one added to
// KnowledgeMeta later reads no indexed item again.
func fingerprint(it ports.KnowledgeItem) string {
	if it.Fingerprint != "" {
		return it.Fingerprint
	}
	folders := slices.Sorted(slices.Values(it.Meta.Folders))
	if folders == nil {
		folders = []string{}
	}
	var date int64
	if !it.Meta.Date.IsZero() {
		date = it.Meta.Date.Unix()
	}
	raw, _ := json.Marshal(fingerprinted{ //nolint:errchkjson // strings, ints and a slice of strings always marshal
		Ref: it.Ref, Account: it.Meta.Account, Folders: folders, Sender: it.Meta.Sender,
		SenderDomain: it.Meta.SenderDomain, Date: date, Page: it.Meta.Page, Chapter: it.Meta.Chapter, Version: it.Version,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// fingerprinted is what a derived fingerprint hashes. Frozen: changing a
// field, its name or its encoding reads every such item again.
type fingerprinted struct {
	Ref          string   `json:"ref"`
	Account      string   `json:"account"`
	Folders      []string `json:"folders"`
	Sender       string   `json:"sender"`
	SenderDomain string   `json:"senderDomain"`
	Date         int64    `json:"date"`
	Page         int      `json:"page"`
	Chapter      string   `json:"chapter"`
	Version      string   `json:"version,omitempty"`
}

// failureCode is the code of an account's failure, internal when the feed
// gave none.
func failureCode(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return errcode.Internal
}
