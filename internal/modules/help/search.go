package help

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Hit is a section matching a search, with an extract of its text.
type Hit struct {
	Page      string `json:"page"`
	PageTitle string `json:"pageTitle"`
	Section   string `json:"section,omitempty"` // empty: the top of the page
	Title     string `json:"title"`
	Snippet   string `json:"snippet"`
	score     int
	terms     int
}

// Score weights: a word in a heading tells more than a word in the text.
const (
	titleWeight = 5
	snippetRun  = 80 // runes kept on each side of the first match
)

// Search looks for the words of query in every section of the pages of a
// language, whatever their case and accents. Sections matching more distinct
// words come first, then those with the higher score; at most limit hits.
func (g *Guide) Search(query, lang string, limit int) []Hit {
	terms := strings.Fields(fold(query))
	if len(terms) == 0 {
		return nil
	}
	var hits []Hit
	for _, p := range g.Pages(lang) {
		pageTitle := fold(p.Title)
		for _, part := range parts(p) {
			title, text := fold(part.Title), fold(part.own)
			h := Hit{Page: p.Slug, PageTitle: p.Title, Section: part.ID, Title: part.Title}
			first := -1
			for _, t := range terms {
				inTitle := strings.Count(title, t) + strings.Count(pageTitle, t)
				inText := strings.Count(text, t)
				if inTitle+inText == 0 {
					continue
				}
				h.terms++
				h.score += titleWeight*inTitle + inText
				if at := strings.Index(text, t); at >= 0 && (first < 0 || at < first) {
					first = at
				}
			}
			if h.terms == 0 {
				continue
			}
			h.Snippet = snippet(part.own, first)
			hits = append(hits, h)
		}
	}
	slices.SortStableFunc(hits, func(a, b Hit) int {
		if a.terms != b.terms {
			return b.terms - a.terms
		}
		return b.score - a.score
	})
	return hits[:min(len(hits), limit)]
}

// parts are the sections of a page plus its top: the text before its first
// section, titled by the page.
func parts(p *Page) []Section {
	top := p.Content
	if len(p.Sections) > 0 {
		if at := strings.Index(p.Content, p.Sections[0].Text); at >= 0 {
			top = p.Content[:at]
		}
	}
	return append([]Section{{Title: p.Title, own: strings.TrimSpace(top)}}, p.Sections...)
}

// fold lowers a text and strips its accents, rune by rune: a folded text has
// as many runes as the original, so an index in one is an index in the other.
func fold(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(foldRune(r))
	}
	return b.String()
}

func foldRune(r rune) rune {
	for _, d := range norm.NFD.String(string(r)) {
		if !unicode.Is(unicode.Mn, d) {
			return unicode.ToLower(d)
		}
	}
	return unicode.ToLower(r)
}

// snippet is the text around a byte offset of its folded form, on one line.
func snippet(text string, at int) string {
	runes := []rune(text)
	pos := 0
	if at > 0 {
		pos = len([]rune(fold(text)[:at]))
	}
	start, end := max(0, pos-snippetRun), min(len(runes), pos+snippetRun)
	out := strings.Join(strings.Fields(string(runes[start:end])), " ")
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}
