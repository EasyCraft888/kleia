package email

import (
	"html"
	"strings"
	"unicode/utf8"
)

// MaxTextChars is the size, in bytes, above which the text of a message read
// by a tool is cut.
const MaxTextChars = 32 << 10

// skipped are the elements whose content is never text.
var skipped = map[string]bool{"script": true, "style": true, "head": true, "title": true, "template": true}

// blocks are the elements that start and end a line; lines the elements
// that start one.
var (
	blocks = map[string]bool{
		"p": true, "div": true, "table": true, "ul": true, "ol": true, "blockquote": true, "pre": true,
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	}
	lines = map[string]bool{"br": true, "li": true, "tr": true, "hr": true}
)

// HTMLText turns HTML into plain text: tags are dropped, the content of
// script, style and head too, block elements become line breaks, entities
// are decoded. Nothing is fetched: links and images are not followed.
func HTMLText(src string) string {
	var out strings.Builder
	skip := ""
	for len(src) > 0 {
		lt := strings.IndexByte(src, '<')
		if lt < 0 {
			if skip == "" {
				out.WriteString(src)
			}
			break
		}
		if skip == "" {
			out.WriteString(src[:lt])
		}
		src = src[lt:]
		if !opensTag(src) {
			// A "<" that opens no tag is text (the HTML tokenizer's rule).
			if skip == "" {
				out.WriteString("<")
			}
			src = src[1:]
			continue
		}
		if strings.HasPrefix(src, "<!--") {
			end := strings.Index(src, "-->")
			if end < 0 {
				break
			}
			src = src[end+3:]
			continue
		}
		gt := strings.IndexByte(src, '>')
		if gt < 0 {
			// A tag never closed: the rest is kept as text rather than lost.
			if skip == "" {
				out.WriteString(src)
			}
			break
		}
		raw := src[1:gt]
		name, closing := tagName(raw)
		selfClosing := strings.HasSuffix(strings.TrimSpace(raw), "/")
		src = src[gt+1:]
		switch {
		case skip != "":
			if closing && name == skip {
				skip = ""
			}
		case skipped[name] && !closing && !selfClosing:
			skip = name
		case blocks[name] || lines[name] && !closing:
			out.WriteString("\n")
		}
	}
	return tidy(html.UnescapeString(out.String()))
}

// opensTag tells whether src, starting with "<", opens a tag: the next byte
// is an ASCII letter, "/", "!" or "?".
func opensTag(src string) bool {
	if len(src) < 2 {
		return false
	}
	c := src[1]
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '/' || c == '!' || c == '?'
}

// tagName is the lowercase name of a tag's content ("/P class=x" → "p",
// closing).
func tagName(tag string) (string, bool) {
	tag = strings.TrimSpace(tag)
	closing := strings.HasPrefix(tag, "/")
	tag = strings.TrimPrefix(tag, "/")
	end := strings.IndexAny(tag, " \t\r\n/")
	if end >= 0 {
		tag = tag[:end]
	}
	return strings.ToLower(tag), closing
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

// cutText cuts s to at most max bytes, on a UTF-8 boundary.
func cutText(s string, maxBytes int) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}
