package scope

import (
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// accounted are the kinds whose reference is the account of their chunks.
var accounted = []string{ports.KnowledgeEmail, ports.KnowledgeContact, ports.KnowledgeEvent}

// Filter is the filter of a search in the scope s (ADR 0064): one clause
// per source. A file source becomes the exact references of the indexed
// files it keeps (indexed are the index's sources), its exclusions left
// out; a source with none is dropped. The other kinds filter on the
// metadata of their chunks: the account of their reference, the folders
// and senders of their rules (an @domain on the sender's domain), the
// groups of a contact source, the earliest since of their includes. An
// email source's rules naming a contact or a group are resolved first
// (WithContacts): one left unresolved includes nothing, excludes nothing. A
// scope with no source gives a filter with no clause, which matches
// nothing.
func Filter(s ports.KnowledgeScope, indexed []ports.KnowledgeSource) *ports.KnowledgeFilter {
	f := &ports.KnowledgeFilter{}
	var files []string
	for _, src := range s.Sources {
		if src.Kind == ports.KnowledgeFile {
			fs := FileSource{Root: src.Ref}
			for _, r := range src.Exclude {
				if r.Dimension == ports.RulePath {
					fs.Exclude = append(fs.Exclude, r.Value)
				}
			}
			for _, i := range indexed {
				if i.Kind == ports.KnowledgeFile && fs.Keeps(i.Ref) && !slices.Contains(files, i.Ref) {
					files = append(files, i.Ref)
				}
			}
			continue
		}
		f.Clauses = append(f.Clauses, clauses(src)...)
	}
	if len(files) > 0 {
		f.Clauses = append([]ports.KnowledgeClause{{Kind: ports.KnowledgeFile, Refs: files}}, f.Clauses...)
	}
	return f
}

// clauses are the clauses of a source other than a file: one, or two for
// an email source that includes both addresses and @domains, whose
// senders are alternatives on two fields (sender, sender_domain).
func clauses(src ports.KnowledgeScopeSource) []ports.KnowledgeClause {
	c := ports.KnowledgeClause{Kind: src.Kind}
	if slices.Contains(accounted, src.Kind) {
		c.Meta = append(c.Meta, ports.KnowledgeMatch{Field: ports.KnowledgeFieldAccount, Values: []string{src.Ref}})
	}
	include := map[string][]string{}
	for _, r := range src.Include {
		if r.Dimension == ports.RuleSince {
			if since, err := time.Parse(time.DateOnly, r.Value); err == nil && (c.Since.IsZero() || since.Before(c.Since)) {
				c.Since = since // values of one dimension are alternatives: the earliest wins
			}
			continue
		}
		include[r.Dimension] = append(include[r.Dimension], r.Value)
	}
	exclude := map[string][]string{}
	for _, r := range src.Exclude {
		exclude[r.Dimension] = append(exclude[r.Dimension], r.Value)
	}
	switch src.Kind {
	case ports.KnowledgeEmail:
		// INBOX in any case is the chunks' INBOX (Folder).
		include[ports.RuleFolder], exclude[ports.RuleFolder] = folders(include[ports.RuleFolder]), folders(exclude[ports.RuleFolder])
	case ports.KnowledgeContact:
		// The groups of a contact are the folders of its chunks.
		include[ports.RuleFolder], exclude[ports.RuleFolder] = include[ports.RuleGroup], exclude[ports.RuleGroup]
	}
	if v := include[ports.RuleFolder]; len(v) > 0 {
		c.Meta = append(c.Meta, ports.KnowledgeMatch{Field: ports.KnowledgeFieldFolder, Values: v})
	}
	if v := exclude[ports.RuleFolder]; len(v) > 0 {
		c.Meta = append(c.Meta, ports.KnowledgeMatch{Field: ports.KnowledgeFieldFolder, Values: v, Not: true})
	}
	addresses, domains := senders(exclude[ports.RuleSender])
	if len(addresses) > 0 {
		c.Meta = append(c.Meta, ports.KnowledgeMatch{Field: ports.KnowledgeFieldSender, Values: addresses, Not: true})
	}
	if len(domains) > 0 {
		c.Meta = append(c.Meta, ports.KnowledgeMatch{Field: ports.KnowledgeFieldSenderDomain, Values: domains, Not: true})
	}
	addresses, domains = senders(include[ports.RuleSender])
	var out []ports.KnowledgeClause
	for _, m := range []ports.KnowledgeMatch{
		{Field: ports.KnowledgeFieldSender, Values: addresses},
		{Field: ports.KnowledgeFieldSenderDomain, Values: domains},
	} {
		if len(m.Values) > 0 {
			one := c
			one.Meta = append(slices.Clone(c.Meta), m)
			out = append(out, one)
		}
	}
	if len(out) == 0 {
		if src.Kind == ports.KnowledgeEmail && includesSenders(include) {
			return nil // its senders are only contacts with no address: nothing matches
		}
		out = append(out, c)
	}
	return out
}

// senders splits sender rule values into addresses and domains (without
// their "@"), lowercase: the metadata of the chunks are.
func senders(values []string) (addresses, domains []string) {
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if d, ok := strings.CutPrefix(v, "@"); ok {
			domains = append(domains, d)
		} else {
			addresses = append(addresses, v)
		}
	}
	return addresses, domains
}

// Narrow narrows f, never widens it: with kinds, only the clauses of those
// kinds stay; from and to, when set, tighten its date range. A kind the
// scope does not hold finds nothing.
func Narrow(f *ports.KnowledgeFilter, kinds []string, from, to time.Time) *ports.KnowledgeFilter {
	out := &ports.KnowledgeFilter{From: f.From, To: f.To}
	for _, c := range f.Clauses {
		if len(kinds) == 0 || slices.Contains(kinds, c.Kind) {
			out.Clauses = append(out.Clauses, c)
		}
	}
	if !from.IsZero() && (out.From.IsZero() || from.After(out.From)) {
		out.From = from
	}
	if !to.IsZero() && (out.To.IsZero() || to.Before(out.To)) {
		out.To = to
	}
	return out
}
