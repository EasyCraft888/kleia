package pandoc

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// node is an element of the pandoc AST: {"t": type, "c": content}.
type node struct {
	T string          `json:"t"`
	C json.RawMessage `json:"c"`
}

// document is the pandoc AST of a document; only its blocks are read.
type document struct {
	Blocks []json.RawMessage `json:"blocks"`
}

// Chapters splits the pandoc JSON AST of a book into chapters at each
// level-1 header: a chapter's title is the header's plain text; the text
// before the first header is a chapter with no title. A level-1 header
// nested in a Div (a <section> of the book) starts a chapter too. A
// chapter with no text is left out.
func Chapters(ast []byte) ([]ports.ExtractedChapter, error) {
	var doc document
	if err := json.Unmarshal(ast, &doc); err != nil {
		return nil, fmt.Errorf("pandoc: output not a pandoc AST: %w", err)
	}
	s := splitter{}
	for _, b := range doc.Blocks {
		s.block(b)
	}
	s.flush()
	return s.chapters, nil
}

// splitter gathers the chapters of a walk of the blocks.
type splitter struct {
	chapters []ports.ExtractedChapter
	title    string
	text     strings.Builder
}

func (s *splitter) flush() {
	if text := strings.TrimSpace(s.text.String()); text != "" {
		s.chapters = append(s.chapters, ports.ExtractedChapter{Title: s.title, Text: text})
	}
	s.text.Reset()
}

// block walks a top-level block: a Div is opened, a level-1 header starts
// a chapter, any other block is text of the current chapter.
func (s *splitter) block(raw json.RawMessage) {
	var n node
	if json.Unmarshal(raw, &n) != nil {
		return
	}
	switch n.T {
	case "Div":
		var c []json.RawMessage // [attr, blocks]
		var inner []json.RawMessage
		if json.Unmarshal(n.C, &c) == nil && len(c) == 2 && json.Unmarshal(c[1], &inner) == nil {
			for _, b := range inner {
				s.block(b)
			}
		}
		return
	case "Header":
		var c []json.RawMessage // [level, attr, inlines]
		var level int
		if json.Unmarshal(n.C, &c) == nil && len(c) == 3 && json.Unmarshal(c[0], &level) == nil && level == 1 {
			s.flush()
			var t strings.Builder
			text(&t, c[2], false) // a title without its footnotes
			s.title = strings.Join(strings.Fields(t.String()), " ")
			return
		}
	}
	text(&s.text, raw, true)
}

// blocks are the block types whose text ends with a blank line.
var blocks = map[string]bool{
	"Para": true, "Plain": true, "Header": true, "CodeBlock": true,
	"LineBlock": true, "HorizontalRule": true,
}

// text writes the plain text of any part of the AST: the words of Str,
// the spaces and breaks, the code, the footnotes when notes; attributes,
// targets, raw formats and images are left out.
func text(b *strings.Builder, raw json.RawMessage, notes bool) {
	switch first(raw) {
	case '[':
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) == nil {
			for _, item := range items {
				text(b, item, notes)
			}
		}
		return
	case '{':
	default:
		return // a plain string or number: an attribute, a URL, a level
	}
	var n node
	if json.Unmarshal(raw, &n) != nil {
		return
	}
	switch n.T {
	case "Str":
		var s string
		_ = json.Unmarshal(n.C, &s)
		b.WriteString(s)
	case "Space", "SoftBreak":
		b.WriteByte(' ')
	case "LineBreak":
		b.WriteByte('\n')
	case "Code", "Math", "CodeBlock":
		var c []json.RawMessage // [attr|type, text]
		var s string
		if json.Unmarshal(n.C, &c) == nil && len(c) == 2 && json.Unmarshal(c[1], &s) == nil {
			b.WriteString(s)
		}
	case "RawInline", "RawBlock", "Image":
	case "Note":
		if notes {
			b.WriteByte(' ')
			text(b, n.C, notes)
		}
	case "LineBlock":
		var lines []json.RawMessage
		if json.Unmarshal(n.C, &lines) == nil {
			for _, line := range lines {
				text(b, line, notes)
				b.WriteByte('\n')
			}
		}
	default:
		text(b, n.C, notes)
	}
	if blocks[n.T] {
		b.WriteString("\n\n")
	}
}

// first is the first byte of a JSON value that is not a space.
func first(raw json.RawMessage) byte {
	for _, c := range raw {
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return c
		}
	}
	return 0
}
