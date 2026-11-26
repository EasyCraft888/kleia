package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// feed indexes the sources of one feed (ADR 0068): it lists what they
// keep, forgets what the index holds of the kind that is neither listed
// nor held, then reads, embeds and stores each item whose fingerprint
// changed, one at a time: a pass stopped half-way resumes with the items
// left. A failing account is a failure of the progress, never of the pass;
// its items are held.
func (ix *Indexer) feed(ctx context.Context, emb ports.Embedder, f ports.KnowledgeFeed, indexed []ports.KnowledgeSource, p *Progress) error {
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
	listing, err := f.List(ctx, sources, held)
	if err != nil {
		return ix.fail(ctx, *p, fmt.Errorf("knowledge: list the %s sources: %w", kind, err))
	}
	for _, fl := range listing.Failures {
		p.Failures = append(p.Failures, Failure{Kind: kind, Account: fl.Account, Code: failureCode(fl.Err)})
	}
	wanted := make(map[string]string, len(listing.Items))
	for _, it := range listing.Items {
		wanted[it.Ref] = fingerprint(it)
	}
	fingerprints := map[string]string{}
	for _, s := range held {
		if _, ok := wanted[s.Ref]; !ok && !slices.Contains(listing.Held, s.Ref) {
			if err := ix.deps.Index.Forget(ctx, s.KnowledgeRef); err != nil {
				return ix.fail(ctx, *p, fmt.Errorf("knowledge: forget %s: %w", s.Ref, err))
			}
			continue
		}
		fingerprints[s.Ref] = s.Fingerprint
	}
	accounts := map[string]int{} // the index of each account in p.Accounts
	for _, it := range listing.Items {
		i, ok := accounts[it.Meta.Account]
		if !ok {
			i = len(p.Accounts)
			accounts[it.Meta.Account] = i
			p.Accounts = append(p.Accounts, AccountProgress{Kind: kind, Account: it.Meta.Account})
		}
		p.Accounts[i].Total++
	}
	ix.set(*p)
	return ix.items(ctx, emb, f, listing.Items, wanted, fingerprints, accounts, p)
}

// items reads, embeds and stores the items whose fingerprint changed, in
// one read of the feed: each item is stored as soon as it is embedded.
func (ix *Indexer) items(ctx context.Context, emb ports.Embedder, f ports.KnowledgeFeed, items []ports.KnowledgeItem,
	wanted, fingerprints map[string]string, accounts map[string]int, p *Progress,
) error {
	byRef := make(map[string]ports.KnowledgeItem, len(items))
	var refs []string
	for _, it := range items {
		if fingerprints[it.Ref] == wanted[it.Ref] {
			p.Accounts[accounts[it.Meta.Account]].Done++
			continue
		}
		byRef[it.Ref] = it
		refs = append(refs, it.Ref)
	}
	ix.set(*p)
	if len(refs) == 0 {
		return nil
	}
	failures, err := f.Read(ctx, refs, func(ref, text string) error {
		it, ok := byRef[ref]
		if !ok {
			return fmt.Errorf("knowledge: the feed read %s, which it did not list", ref)
		}
		p.Current = ref
		ix.set(*p)
		src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: f.Kind(), Ref: ref}, Fingerprint: wanted[ref]}
		if err := ix.embedAndStore(ctx, emb, src, text, it.Meta); err != nil {
			return err
		}
		p.Accounts[accounts[it.Meta.Account]].Done++
		p.Current = ""
		ix.set(*p)
		return nil
	})
	for _, fl := range failures {
		p.Failures = append(p.Failures, Failure{Kind: f.Kind(), Account: fl.Account, Code: failureCode(fl.Err)})
	}
	if err != nil {
		// Stopped (Trigger, shutdown) or failed (the embedder, the store):
		// what was stored stays.
		return ix.fail(ctx, *p, err)
	}
	ix.set(*p)
	return nil
}

// fingerprint is the SHA-256 of an item's reference and metadata: the
// content behind a reference does not change, so an item is read again
// only when its metadata did (a mail given another label).
func fingerprint(it ports.KnowledgeItem) string {
	raw, _ := json.Marshal(it) //nolint:errchkjson // strings, a slice of strings and a time always marshal
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// failureCode is the code of an account's failure, internal when the feed
// gave none.
func failureCode(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return errcode.Internal
}
