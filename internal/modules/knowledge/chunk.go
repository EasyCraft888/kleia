package knowledge

import (
	"strings"
	"unicode/utf8"
)

// MaxChunk is the largest chunk, in characters: about 300 tokens, well
// inside the batch of the local engine, small enough for a precise match.
const MaxChunk = 1200

// Chunk splits a text or Markdown file into chunks of at most MaxChunk
// characters. Paragraphs (blocks separated by a blank line) are kept
// together as long as they fit; a Markdown heading always starts a chunk,
// so a section is not glued to the end of the previous one; a paragraph
// too long is cut at a space.
func Chunk(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var chunks []string
	var cur strings.Builder
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			chunks = append(chunks, s)
		}
		cur.Reset()
	}
	for _, para := range strings.Split(text, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if strings.HasPrefix(para, "#") {
			flush()
		}
		for utf8.RuneCountInString(para) > MaxChunk {
			flush()
			head, rest := cut(para, MaxChunk)
			chunks = append(chunks, head)
			para = rest
		}
		if cur.Len() > 0 && utf8.RuneCountInString(cur.String())+2+utf8.RuneCountInString(para) > MaxChunk {
			flush()
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(para)
	}
	flush()
	return chunks
}

// cut returns the first n characters of s, back to the last space when
// there is one in the second half, and the rest.
func cut(s string, n int) (head, rest string) {
	runes := []rune(s)
	at := n
	for i := n; i > n/2; i-- {
		if runes[i] == ' ' || runes[i] == '\n' {
			at = i
			break
		}
	}
	return strings.TrimSpace(string(runes[:at])), strings.TrimSpace(string(runes[at:]))
}
