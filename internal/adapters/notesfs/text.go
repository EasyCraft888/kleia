package notesfs

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// maxSlug bounds the length of a file name made from a title.
const maxSlug = 60

// slug is the file name stem of a title: lowercase ASCII letters and digits,
// accents dropped, the rest turned into single dashes; "note" when nothing
// is left.
func slug(title string) string {
	var builder strings.Builder
	dash := false
	for _, character := range norm.NFD.String(strings.ToLower(title)) {
		switch {
		case character < unicode.MaxASCII && (unicode.IsLetter(character) || unicode.IsDigit(character)):
			if dash && builder.Len() > 0 {
				builder.WriteByte('-')
			}
			builder.WriteRune(character)
			dash = false
		case unicode.Is(unicode.Mn, character):
			// a combining accent: dropped with its letter kept
		default:
			dash = true
		}
	}
	out := builder.String()
	if len(out) > maxSlug {
		out = strings.TrimRight(out[:maxSlug], "-")
	}
	if out == "" {
		return "note"
	}
	return out
}

// freeName is the first name stem.md, stem-2.md, stem-3.md… the folder does
// not hold yet (names in lowercase).
func freeName(stem string, taken map[string]bool) string {
	name := stem + ".md"
	for number := 2; taken[name]; number++ {
		name = stem + "-" + strconv.Itoa(number) + ".md"
	}
	return name
}

// lower lowercases rune by rune, so that rune offsets stay those of text.
func lower(text string) string {
	return strings.Map(unicode.ToLower, text)
}

// index is the rune offset of needle in runes, or -1.
func index(runes, needle []rune) int {
	for i := 0; i+len(needle) <= len(runes); i++ {
		if string(runes[i:i+len(needle)]) == string(needle) {
			return i
		}
	}
	return -1
}

// around is the number of runes a snippet keeps on each side of a match.
const around = 60

// snippet is an extract of the body, on one line, around the first match of
// needle (lowercase), and whether there is a match; without one, the start of
// the body. The extract is cut between words, an ellipsis marks a cut.
func snippet(body string, needle []rune) (string, bool) {
	runes := []rune(body)
	match := index([]rune(lower(body)), needle)
	low, high := 0, min(len(runes), 2*around)
	keepLow, keepHigh := high, 0 // the match, never cut
	if match >= 0 {
		low, high = max(0, match-around), min(len(runes), match+len(needle)+around)
		keepLow, keepHigh = match, match+len(needle)
	}
	if low > 0 {
		if space := firstSpace(runes[low:keepLow]); space >= 0 {
			low += space + 1
		}
	}
	if high < len(runes) {
		from := max(low, keepHigh)
		if space := lastSpace(runes[from:high]); space >= 0 {
			high = from + space
		}
	}
	extract := strings.Join(strings.Fields(string(runes[low:high])), " ")
	if low > 0 {
		extract = "…" + extract
	}
	if high < len(runes) {
		extract += "…"
	}
	return extract, match >= 0
}

func firstSpace(runes []rune) int {
	for i, character := range runes {
		if unicode.IsSpace(character) {
			return i
		}
	}
	return -1
}

func lastSpace(runes []rune) int {
	for i := len(runes) - 1; i >= 0; i-- {
		if unicode.IsSpace(runes[i]) {
			return i
		}
	}
	return -1
}
