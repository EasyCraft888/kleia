package contacts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Feed is the contacts of the semantic search (ADR 0081 § Indexing and
// scope rules): the knowledge indexer lists through it the contacts the
// contact sources keep, one item per contact, and reads each new or
// changed one. It only reads, as the read tools do.
//
// Sync is list and diff, as for the mail (ADR 0068): each pass lists every
// contact of each account a source names (at most MaxRead), with a
// fingerprint of what is indexed of it; the indexer embeds a new one,
// embeds again one whose fingerprint changed, and forgets one no longer
// listed.
type Feed struct {
	x *Directory

	mu sync.Mutex
	// listed are the contacts of the last listing, by reference: Read
	// indexes them as they were listed.
	listed map[string]Listed
}

var _ ports.KnowledgeFeed = (*Feed)(nil)

// NewFeed returns the feed of the accounts of d.
func NewFeed(d Deps) *Feed { return &Feed{x: NewDirectory(d)} }

// Kind is the contact kind.
func (*Feed) Kind() string { return ports.KnowledgeContact }

// List lists, for each account a contact source names, the contacts one
// of its sources keeps (scope.KeepsContact, on the contact's group
// references). An account the settings no longer declare is skipped, its
// contacts forgotten; one they declare that cannot be used now (turned
// off, its configuration unreadable) has its indexed contacts held; one
// that fails is a failure, its indexed contacts held. One that holds more
// than MaxRead contacts is a failure too (contacts.truncated): its
// contacts read are listed, in the order of Select (name, then id), and
// its indexed contacts not read this pass are held.
func (f *Feed) List(ctx context.Context, sources []ports.KnowledgeScopeSource, indexed []ports.KnowledgeSource) (ports.KnowledgeListing, error) {
	byAccount := map[string][]ports.KnowledgeScopeSource{}
	var names []string
	for _, src := range sources {
		if _, ok := byAccount[src.Ref]; !ok {
			names = append(names, src.Ref)
		}
		byAccount[src.Ref] = append(byAccount[src.Ref], src)
	}
	slices.Sort(names)
	var declared ports.ModuleConfig
	if f.x.d.Settings != nil {
		declared = f.x.d.Settings().Modules[ID]
	}
	usable, _ := f.x.Accounts() // none: every declared account is held
	listed := map[string]Listed{}
	var out ports.KnowledgeListing
	// hold holds the indexed contacts of the account name, but those read.
	hold := func(name string, read map[string]bool) {
		for _, s := range indexed {
			if account, _, _, err := ParseRef(s.Ref); err == nil && account == name && !read[s.Ref] {
				out.Held = append(out.Held, s.Ref)
			}
		}
	}
	for _, name := range names {
		if _, ok := declared.Accounts[name]; !ok {
			continue // gone: its contacts are forgotten
		}
		i := slices.IndexFunc(usable, func(a Account) bool { return a.ID == name })
		if i < 0 {
			hold(name, nil)
			continue
		}
		ans := f.x.read(ctx, usable[i], Query{}, false)
		if ans.err != nil {
			if ctx.Err() != nil {
				return ports.KnowledgeListing{}, ctx.Err() //nolint:wrapcheck // the pass's own cancellation
			}
			out.Failures = append(out.Failures, ports.KnowledgeFeedFailure{Account: name, Err: feedCode(name, ans.err)})
			hold(name, nil)
			continue
		}
		if ans.truncated {
			// The account holds more than MaxRead contacts: those it did
			// not read this pass are held, not forgotten, so that they do
			// not leave and come back with what the source reads first.
			out.Failures = append(out.Failures, ports.KnowledgeFeedFailure{
				Account: name, Err: errcode.New(errcode.ContactsTruncated, "account", name, "max", strconv.Itoa(MaxRead)),
			})
			read := make(map[string]bool, len(ans.contacts))
			for _, l := range ans.contacts {
				read[l.Ref()] = true
			}
			hold(name, read)
		}
		for _, l := range ans.contacts {
			groups := l.GroupRefs()
			if !slices.ContainsFunc(byAccount[name], func(s ports.KnowledgeScopeSource) bool { return scope.KeepsContact(s, groups) }) {
				continue
			}
			ref := l.Ref()
			if _, dup := listed[ref]; dup {
				continue
			}
			listed[ref] = l
			out.Items = append(out.Items, ports.KnowledgeItem{
				Ref: ref, Meta: ports.KnowledgeMeta{Account: name, Folders: groups}, Fingerprint: fingerprint(l),
			})
		}
	}
	f.mu.Lock()
	f.listed = listed
	f.mu.Unlock()
	return out, nil
}

// Read hands each contact of refs as it was listed, one section: its
// chunks carry the metadata of the listing. A contact the listing did not
// hold is skipped.
func (f *Feed) Read(ctx context.Context, refs []string, each func(ref string, sections []ports.KnowledgeSection) error) ([]ports.KnowledgeFeedFailure, error) {
	f.mu.Lock()
	listed := f.listed
	f.mu.Unlock()
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err //nolint:wrapcheck // the pass's own cancellation
		}
		l, ok := listed[ref]
		if !ok {
			continue // never listed
		}
		if err := each(ref, []ports.KnowledgeSection{{Text: IndexText(l.Contact)}}); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// IndexText is what is indexed of a contact: its names, organization and
// job title, emails, phones, postal addresses and notes, one field per
// line. Its birthday, web pages and groups are not.
func IndexText(c Contact) string {
	var b strings.Builder
	line := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			fmt.Fprintf(&b, "%s: %s\n", label, value)
		}
	}
	line("Name", Name(c))
	full := strings.TrimSpace(c.GivenName + " " + c.FamilyName)
	if full != Name(c) {
		line("Full name", full)
	}
	line("Nickname", c.Nickname)
	line("Organization", c.Organization)
	line("Job title", c.JobTitle)
	for _, e := range c.Emails {
		line("Email ("+string(e.Label)+")", e.Address)
	}
	for _, p := range c.Phones {
		line("Phone ("+string(p.Label)+")", p.Number)
	}
	for _, a := range c.Addresses {
		var parts []string
		for _, p := range []string{a.Street, a.PostalCode, a.City, a.Region, a.Country} {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
		line("Address ("+string(a.Label)+")", strings.Join(parts, ", "))
	}
	line("Notes", c.Notes)
	return strings.TrimSuffix(b.String(), "\n")
}

// fingerprint is the SHA-256 of what is indexed of a contact and of its
// groups: a contact edited, or moved to another group, is read again;
// one whose source only changed its version (an etag) is not.
func fingerprint(l Listed) string {
	groups := slices.Sorted(slices.Values(l.GroupRefs()))
	sum := sha256.Sum256([]byte(IndexText(l.Contact) + "\x00" + strings.Join(groups, "\x00")))
	return hex.EncodeToString(sum[:])
}

// feedCode is the failure of an account as its code, naming it.
func feedCode(account string, err error) error {
	return AccountError{Account: account, Err: err}.Code()
}
