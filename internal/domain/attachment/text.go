package attachment

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultMaxTextBytes is the default text budget of one attachment,
// decoded: 200 KB.
const DefaultMaxTextBytes int64 = 200 << 10

// The charsets Detect reports for a text, in the media type.
const (
	mediaWindows1252 = "text/plain; charset=windows-1252"
	mediaUTF16LE     = "text/plain; charset=utf-16le"
	mediaUTF16BE     = "text/plain; charset=utf-16be"
)

// CharsPerToken is the rough estimate of the text a token holds, in
// bytes: every estimate of the tokens of a text uses it (E17-15). It is
// the ports' own, shared with the toolkit gateway (ADR 0098).
const CharsPerToken = ports.CharsPerToken

const charsPerToken = CharsPerToken

// contextShare is the share of a model's context window one text
// attachment may take: the rest is headroom for the conversation, the
// system prompt and the answer.
const contextShare = 2

// maxControlShare bounds the control characters of a text: one in
// maxControlShare characters or more, and the content is binary.
const maxControlShare = 20

// DecodeText decodes the content of a text attachment of mediaType (its
// charset: UTF-8, UTF-16 with its byte order mark, or Windows-1252), byte
// order mark removed. ok is false for a content that does not decode, or
// is binary once decoded: a NUL character, or too many control characters
// (binary).
func DecodeText(data []byte, mediaType string) (text string, ok bool) {
	switch charset(mediaType) {
	case "utf-16le", "utf-16be":
		text, ok = decodeUTF16(data, charset(mediaType) == "utf-16be")
	case "windows-1252":
		b, err := charmap.Windows1252.NewDecoder().Bytes(data)
		text, ok = string(b), err == nil
	default:
		data = trimUTF8BOM(data)
		text, ok = string(data), utf8.Valid(data)
	}
	if !ok || binary(text) {
		return "", false
	}
	return text, true
}

func charset(mediaType string) string {
	_, params, _ := strings.Cut(mediaType, ";")
	for _, p := range strings.Split(params, ";") {
		if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.EqualFold(k, "charset") {
			return strings.ToLower(strings.TrimSpace(v))
		}
	}
	return "utf-8"
}

func trimUTF8BOM(data []byte) []byte {
	if len(data) >= 3 && string(data[:3]) == "\xef\xbb\xbf" {
		return data[3:]
	}
	return data
}

func decodeUTF16(data []byte, bigEndian bool) (string, bool) {
	if len(data) >= 2 {
		data = data[2:] // the byte order mark
	}
	if len(data)%2 != 0 {
		return "", false
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		hi, lo := data[2*i+1], data[2*i]
		if bigEndian {
			hi, lo = lo, hi
		}
		units[i] = uint16(hi)<<8 | uint16(lo)
	}
	return string(utf16.Decode(units)), true
}

// binary tells a decoded content that is not text: a NUL character, or one
// control character (other than the usual blanks), C1 control or
// undecodable character in maxControlShare. The CSI escape sequences of a
// coloured terminal log ("\x1b[31m") are text: they are not counted.
func binary(text string) bool {
	controls, total := 0, 0
	for i := 0; i < len(text); {
		if n := csi(text[i:]); n > 0 {
			i += n
			total++
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:])
		i += size
		total++
		switch {
		case r == 0:
			return true
		case r == '\t', r == '\n', r == '\r', r == '\f':
		case r < 0x20, r >= 0x7f && r <= 0x9f, r == utf8.RuneError:
			controls++
		}
	}
	return controls > 0 && controls*maxControlShare >= total
}

// maxCSI bounds the length of a CSI escape sequence.
const maxCSI = 32

// csi returns the length of the CSI escape sequence s starts with (ESC [,
// parameter and intermediate bytes, then a final byte), 0 if none.
func csi(s string) int {
	if len(s) < 3 || s[0] != 0x1b || s[1] != '[' {
		return 0
	}
	for i := 2; i < len(s) && i < maxCSI; i++ {
		switch c := s[i]; {
		case c >= 0x20 && c <= 0x3f:
		case c >= 0x40 && c <= 0x7e:
			return i + 1
		default:
			return 0
		}
	}
	return 0
}

// isText tells the media type Detect gives a content that is neither
// UTF-16 nor a known format: UTF-8 if it is valid, Windows-1252 otherwise;
// binary content is mediaUnknown.
func isText(data []byte) string {
	if _, ok := DecodeText(data, mediaText); ok {
		return mediaText
	}
	if utf8.Valid(trimUTF8BOM(data)) {
		return mediaUnknown // valid UTF-8, binary
	}
	if _, ok := DecodeText(data, mediaWindows1252); ok {
		return mediaWindows1252
	}
	return mediaUnknown
}

// CountLines counts the lines of a text: a last line without a line break
// counts.
func CountLines(text string) int {
	if text == "" {
		return 0
	}
	n := strings.Count(text, "\n")
	if !strings.HasSuffix(text, "\n") {
		n++
	}
	return n
}

// TextBudget is the text budget of one attachment for a model: the
// setting (MaxTextBytes), capped to the share of the model's context
// window it may take when the window is known (contextWindow, in tokens;
// zero: unknown).
func TextBudget(limits ports.AttachmentLimits, contextWindow int) int64 {
	budget := withDefaults(limits).MaxTextBytes
	if contextWindow > 0 {
		budget = min(budget, int64(contextWindow)*charsPerToken/contextShare)
	}
	return budget
}

// Head cuts a text to the budget at a line boundary, and returns the lines
// it keeps; a first line longer than the budget is cut on a character
// boundary, and counts as one line.
func Head(text string, budget int64) (head string, lines int) {
	if int64(len(text)) <= budget {
		return text, CountLines(text)
	}
	cut := text[:max(budget, 0)]
	if i := strings.LastIndexByte(cut, '\n'); i >= 0 {
		head = text[:i+1]
		return head, strings.Count(head, "\n")
	}
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut, 1
}

// Overflow is a text over the budget: its decoded size, the budget, its
// lines and the lines of its head.
type Overflow struct {
	Size      int64
	Limit     int64
	Lines     int
	KeptLines int
}

// CheckText tells whether a decoded text is over the budget, and how.
func CheckText(text string, budget int64) (Overflow, bool) {
	if int64(len(text)) <= budget {
		return Overflow{}, false
	}
	_, kept := Head(text, budget)
	return Overflow{Size: int64(len(text)), Limit: budget, Lines: CountLines(text), KeptLines: kept}, true
}

// Settle applies the budget to a text attachment about to be sent, from its
// decoded text: its line count is set; within the budget it is sent whole
// (whatever was chosen); over it, the user's choice decides: a summary is
// kept as it is, a head gets the lines it keeps. Over the budget with no
// choice, it is attachment.over_budget: the user chooses before sending.
func Settle(p ports.AttachmentPart, text string, budget int64) (ports.AttachmentPart, error) {
	p.Lines, p.TextBytes = CountLines(text), int64(len(text))
	over, isOver := CheckText(text, budget)
	switch {
	case p.Derived != nil && p.Derived.Mode == ports.DerivedSummary:
		return p, nil
	case !isOver:
		p.Derived = nil
		return p, nil
	case p.Derived != nil && p.Derived.Mode == ports.DerivedTruncated:
		p.Derived = &ports.AttachmentDerived{Mode: ports.DerivedTruncated, Lines: over.KeptLines}
		return p, nil
	}
	return p, refuse(errcode.AttachmentOverBudget, "name", p.Name, "size", itoa(over.Size), "limit", itoa(over.Limit),
		"lines", strconv.Itoa(over.Lines), "keptLines", strconv.Itoa(over.KeptLines))
}

// The text the model reads for a text attachment (ADR 0030): the content
// between <file> delimiters naming the file. It is user content, never
// wrapped as external content; a "</file" in the content is neutralised so
// a file cannot close its own delimiter.

// FileText is a whole text attachment as the model reads it.
func FileText(name, content string) string {
	return block(name, "", content)
}

// TruncatedText is the head of a text attachment, followed by the marker
// that tells the model the rest is not shown.
func TruncatedText(name, head string, kept, total int) string {
	return truncated(name, ` truncated="true"`, head, kept, total)
}

func truncated(name, attrs, head string, kept, total int) string {
	if head != "" && !strings.HasSuffix(head, "\n") {
		head += "\n"
	}
	marker := fmt.Sprintf("[… truncated: showing %s of %s lines]", groupDigits(kept), groupDigits(total))
	return block(name, attrs, head+marker)
}

// SummaryText is the summary of a text attachment, with the line that
// tells the model it is a summary.
func SummaryText(name, summary string, chunks int) string {
	noun := "chunks"
	if chunks == 1 {
		noun = "chunk"
	}
	head := fmt.Sprintf("[Summary of %s, made from %d %s; the full text is not shown]\n", sanitise(name), chunks, noun)
	return block(name, ` summarized="true"`, head+summary)
}

func block(name, attrs, content string) string {
	content = neutralise(content)
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return `<file name="` + escapeName(name) + `"` + attrs + ">\n" + content + "</file>"
}

// sanitise removes the line breaks and controls of a file name.
func sanitise(name string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
}

// escapeName makes a file name safe in the name attribute: sanitised, markup
// characters escaped.
func escapeName(name string) string {
	return strings.NewReplacer(`&`, "&amp;", `"`, "&quot;", `<`, "&lt;", `>`, "&gt;").Replace(sanitise(name))
}

// closing finds the start of a closing delimiter, in any case and with
// blanks around the slash: "</file", "< / FILE".
var closing = regexp.MustCompile(`(?i)<(\s*)/(\s*file)`)

// neutralise breaks every closing delimiter of a content so it cannot
// close its own: "<\/file".
func neutralise(content string) string {
	return closing.ReplaceAllString(content, `<$1\/$2`)
}

// groupDigits writes n with a comma every three digits: "48,213".
func groupDigits(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return s
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
