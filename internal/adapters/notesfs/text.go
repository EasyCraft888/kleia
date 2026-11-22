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
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(title)) {
		switch {
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		case unicode.Is(unicode.Mn, r):
			// a combining accent: dropped with its letter kept
		default:
			dash = true
		}
	}
	out := b.String()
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
	for k := 2; taken[name]; k++ {
		name = stem + "-" + strconv.Itoa(k) + ".md"
	}
	return name
}

// lower lowercases rune by rune, so that rune offsets stay those of s.
func lower(s string) string {
	return strings.Map(unicode.ToLower, s)
}

// index is the rune offset of needle in s, or -1.
func index(s, needle []rune) int {
	for i := 0; i+len(needle) <= len(s); i++ {
		if string(s[i:i+len(needle)]) == string(needle) {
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
	at := index([]rune(lower(body)), needle)
	lo, hi := 0, min(len(runes), 2*around)
	keepLo, keepHi := hi, 0 // the match, never cut
	if at >= 0 {
		lo, hi = max(0, at-around), min(len(runes), at+len(needle)+around)
		keepLo, keepHi = at, at+len(needle)
	}
	if lo > 0 {
		if i := firstSpace(runes[lo:keepLo]); i >= 0 {
			lo += i + 1
		}
	}
	if hi < len(runes) {
		from := max(lo, keepHi)
		if i := lastSpace(runes[from:hi]); i >= 0 {
			hi = from + i
		}
	}
	s := strings.Join(strings.Fields(string(runes[lo:hi])), " ")
	if lo > 0 {
		s = "…" + s
	}
	if hi < len(runes) {
		s += "…"
	}
	return s, at >= 0
}

func firstSpace(runes []rune) int {
	for i, r := range runes {
		if unicode.IsSpace(r) {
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
