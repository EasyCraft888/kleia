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
func Chapters(tree []byte) ([]ports.ExtractedChapter, error) {
	var parsed document
	if err := json.Unmarshal(tree, &parsed); err != nil {
		return nil, fmt.Errorf("pandoc: output not a pandoc AST: %w", err)
	}
	splitter := splitter{}
	for _, block := range parsed.Blocks {
		splitter.block(block)
	}
	splitter.flush()
	return splitter.chapters, nil
}

// splitter gathers the chapters of a walk of the blocks.
type splitter struct {
	chapters []ports.ExtractedChapter
	title    string
	text     strings.Builder
}

func (splitter *splitter) flush() {
	if text := strings.TrimSpace(splitter.text.String()); text != "" {
		splitter.chapters = append(splitter.chapters, ports.ExtractedChapter{Title: splitter.title, Text: text})
	}
	splitter.text.Reset()
}

// block walks a top-level block: a Div is opened, a level-1 header starts
// a chapter, any other block is text of the current chapter.
func (splitter *splitter) block(raw json.RawMessage) {
	var node node
	if json.Unmarshal(raw, &node) != nil {
		return
	}
	switch node.T {
	case "Div":
		var content []json.RawMessage // [attr, blocks]
		var inner []json.RawMessage
		if json.Unmarshal(node.C, &content) == nil && len(content) == 2 && json.Unmarshal(content[1], &inner) == nil {
			for _, block := range inner {
				splitter.block(block)
			}
		}
		return
	case "Header":
		var content []json.RawMessage // [level, attr, inlines]
		var level int
		if json.Unmarshal(node.C, &content) == nil && len(content) == 3 && json.Unmarshal(content[0], &level) == nil && level == 1 {
			splitter.flush()
			var title strings.Builder
			text(&title, content[2], false) // a title without its footnotes
			splitter.title = strings.Join(strings.Fields(title.String()), " ")
			return
		}
	}
	text(&splitter.text, raw, true)
}

// blocks are the block types whose text ends with a blank line.
var blocks = map[string]bool{
	"Para": true, "Plain": true, "Header": true, "CodeBlock": true,
	"LineBlock": true, "HorizontalRule": true,
}

// text writes the plain text of any part of the AST: the words of Str,
// the spaces and breaks, the code, the footnotes when notes; attributes,
// targets, raw formats and images are left out.
func text(builder *strings.Builder, raw json.RawMessage, notes bool) {
	switch first(raw) {
	case '[':
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) == nil {
			for _, item := range items {
				text(builder, item, notes)
			}
		}
		return
	case '{':
	default:
		return // a plain string or number: an attribute, a URL, a level
	}
	var node node
	if json.Unmarshal(raw, &node) != nil {
		return
	}
	switch node.T {
	case "Str":
		var text string
		_ = json.Unmarshal(node.C, &text)
		builder.WriteString(text)
	case "Space", "SoftBreak":
		builder.WriteByte(' ')
	case "LineBreak":
		builder.WriteByte('\n')
	case "Code", "Math", "CodeBlock":
		var content []json.RawMessage // [attr|type, text]
		var text string
		if json.Unmarshal(node.C, &content) == nil && len(content) == 2 && json.Unmarshal(content[1], &text) == nil {
			builder.WriteString(text)
		}
	case "RawInline", "RawBlock", "Image":
	case "Note":
		if notes {
			builder.WriteByte(' ')
			text(builder, node.C, notes)
		}
	case "LineBlock":
		var lines []json.RawMessage
		if json.Unmarshal(node.C, &lines) == nil {
			for _, line := range lines {
				text(builder, line, notes)
				builder.WriteByte('\n')
			}
		}
	default:
		text(builder, node.C, notes)
	}
	if blocks[node.T] {
		builder.WriteString("\n\n")
	}
}

// first is the first byte of a JSON value that is not a space.
func first(raw json.RawMessage) byte {
	for _, character := range raw {
		if character != ' ' && character != '\t' && character != '\n' && character != '\r' {
			return character
		}
	}
	return 0
}
