package scope

import (
	"slices"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// metaOf is the metadata field each rule dimension filters on; a path is
// resolved to references instead, a since to the clause's date.
var metaOf = map[string]string{
	ports.RuleFolder: ports.KnowledgeFieldFolder,
	ports.RuleSender: ports.KnowledgeFieldSender,
}

// accounted are the kinds whose reference is the account of their chunks.
var accounted = []string{ports.KnowledgeEmail, ports.KnowledgeContact, ports.KnowledgeEvent}

// Filter is the filter of a search in the scope s (ADR 0064): one clause
// per source. A file source becomes the exact references of the indexed
// files it keeps (indexed are the index's sources), its exclusions left
// out; a source with none is dropped. The other kinds filter on the
// metadata of their chunks: the account of their reference, the folders
// and senders of their rules, the earliest since of their includes. A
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
		f.Clauses = append(f.Clauses, clause(src))
	}
	if len(files) > 0 {
		f.Clauses = append([]ports.KnowledgeClause{{Kind: ports.KnowledgeFile, Refs: files}}, f.Clauses...)
	}
	return f
}

// clause is the clause of a source other than a file.
func clause(src ports.KnowledgeScopeSource) ports.KnowledgeClause {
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
	for _, dim := range []string{ports.RuleFolder, ports.RuleSender} {
		if v := include[dim]; len(v) > 0 {
			c.Meta = append(c.Meta, ports.KnowledgeMatch{Field: metaOf[dim], Values: v})
		}
		if v := exclude[dim]; len(v) > 0 {
			c.Meta = append(c.Meta, ports.KnowledgeMatch{Field: metaOf[dim], Values: v, Not: true})
		}
	}
	return c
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
