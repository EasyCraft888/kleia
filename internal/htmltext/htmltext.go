// Package htmltext turns the HTML a provider gives (a Graph event body, a
// Graph contact's notes) into plain text: tags dropped, the content of
// script, style and head too, blocks as line breaks, entities decoded,
// spaces collapsed. Nothing is fetched.
package htmltext

import (
	"strings"

	"golang.org/x/net/html"
)

// skipped are the elements whose content is never text; breaks those that
// start a line.
var (
	skipped = map[string]bool{"script": true, "style": true, "head": true, "title": true, "template": true}
	breaks  = map[string]bool{
		"p": true, "div": true, "table": true, "ul": true, "ol": true, "blockquote": true, "pre": true,
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
		"br": true, "li": true, "tr": true, "hr": true,
	}
)

// Text turns HTML into plain text (ADR 0080, ADR 0081): tags
// dropped, the content of script, style and head too, blocks as line
// breaks, entities decoded, spaces collapsed. Nothing is fetched.
func Text(src string) string {
	z := html.NewTokenizer(strings.NewReader(src))
	var out strings.Builder
	skip := ""
	for {
		switch z.Next() {
		case html.ErrorToken:
			return tidy(out.String())
		case html.TextToken:
			if skip == "" {
				out.Write(z.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch n := string(name); {
			case skip != "":
			case skipped[n]:
				skip = n
			case breaks[n]:
				out.WriteString("\n")
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if string(name) == skip {
				skip = ""
			}
		case html.CommentToken, html.DoctypeToken:
		}
	}
}

// tidy collapses the spaces of each line and the runs of blank lines.
func tidy(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := true
	for _, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		if l == "" {
			if !blank {
				out = append(out, "")
			}
			blank = true
			continue
		}
		out = append(out, l)
		blank = false
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
