package email

import (
	"regexp"
	"strings"
	"time"
)

// IndexText is the text of a message the semantic search indexes (ADR
// 0068): a header block (From, To, Cc, Subject, Date) and the text of the
// body. An HTML body is turned into text. What the sender did not write is
// left out: quoted replies ("> " lines, "On … wrote:" attributions, the
// quote containers of Gmail, Outlook, Apple Mail and Thunderbird, the
// history Outlook puts under a "From: … Sent: …" block or an "Original
// Message" line) and the signature after a "-- " line. A forwarded message
// is the content itself: in a forward (its subject, or a forward marker
// outside the quotes), nothing is taken for a quote.
func IndexText(m Message) string {
	full, mine := m.Text, m.Text
	if m.Text == "" {
		full, mine = HTMLText(m.HTML), HTMLText(dropQuotes(m.HTML))
	}
	text := ownText(mine, false)
	if forwardSubject.MatchString(m.Subject) || hasForwardMarker(text) {
		text = ownText(full, true)
	}
	var b strings.Builder
	oneLine := strings.NewReplacer("\r", " ", "\n", " ")
	header := func(name, value string) {
		if value = strings.TrimSpace(oneLine.Replace(value)); value != "" {
			b.WriteString(name + ": " + value + "\n")
		}
	}
	header("From", formatAddress(m.From))
	header("To", strings.Join(formatAddresses(m.To), ", "))
	header("Cc", strings.Join(formatAddresses(m.Cc), ", "))
	header("Subject", m.Subject)
	if !m.Date.IsZero() {
		header("Date", m.Date.UTC().Format(time.RFC3339))
	}
	if text != "" {
		b.WriteString("\n" + text)
	}
	return strings.TrimSpace(b.String())
}

// forwardSubject is the subject of a forward, in the common languages.
var forwardSubject = regexp.MustCompile(`(?i)^\s*(fwd?|tr|wg|rv|enc)\s*:`)

// forwardMarker is the line a mail client puts above a forwarded message.
var forwardMarker = regexp.MustCompile(`(?i)^[-\s]*(begin )?(forwarded message|message transféré|weitergeleitete nachricht)[-\s:]*$`)

// attribution is the line above a quoted reply: "On <date>, <who> wrote:"
// and its French and German forms, a space or a no-break space before the
// colon. It names a date or an address: a digit, an "@" or a "<".
var attribution = regexp.MustCompile(`(?i)^(on|le|am) .+(wrote|a écrit|schrieb)[\s\x{00A0}\x{202F}]*:$`)

func isAttribution(line string) bool {
	return attribution.MatchString(line) && strings.ContainsAny(line, "0123456789@<")
}

// originalMessage is the line Outlook puts above the message it answers:
// everything after it is the quote.
var originalMessage = regexp.MustCompile(`(?i)^-{2,}\s*(original message|message d'origine|ursprüngliche nachricht)\s*-{2,}$`)

// The header block Outlook puts above the history of a reply, in English,
// French and German: a rule of underscores, then From:, Sent:, To:…
var (
	outlookRule = regexp.MustCompile(`^_{10,}$`)
	outlookFrom = regexp.MustCompile(`(?i)^\*?(from|de|von)[\s\x{00A0}\x{202F}]*:`)
	outlookSent = regexp.MustCompile(`(?i)^\*?(sent|envoyé|gesendet)[\s\x{00A0}\x{202F}]*:`)
)

// outlookHistory tells whether lines[i] starts Outlook's reply history: a
// rule followed by a From: line, or a From: line followed within two lines
// by a Sent: line.
func outlookHistory(lines []string, i int) bool {
	next := func(re *regexp.Regexp) bool {
		for j := i + 1; j < len(lines) && j <= i+2; j++ {
			if re.MatchString(strings.TrimSpace(lines[j])) {
				return true
			}
		}
		return false
	}
	line := strings.TrimSpace(lines[i])
	return outlookRule.MatchString(line) && next(outlookFrom) || outlookFrom.MatchString(line) && next(outlookSent)
}

func hasForwardMarker(text string) bool {
	for _, l := range strings.Split(text, "\n") {
		if forwardMarker.MatchString(strings.TrimSpace(l)) {
			return true
		}
	}
	return false
}

// ownText keeps the lines of a body the sender wrote; in a forward, every
// line but the signature. The signature ends at a forward marker: what
// follows is the forwarded message, kept whole.
func ownText(body string, forward bool) string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	signature, forwarded := false, false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		trimmed := strings.TrimSpace(l)
		switch {
		case forwardMarker.MatchString(trimmed):
			signature, forwarded = false, true
		case forwarded:
		case trimmed == "--" && strings.TrimRight(l, " \t") == "--":
			signature = true // "-- " (and "--" once HTML is text)
			continue
		case signature:
			continue
		case forward:
		case originalMessage.MatchString(trimmed), outlookHistory(lines, i):
			return tidy(strings.Join(out, "\n"))
		case strings.HasPrefix(trimmed, ">"), isAttribution(trimmed):
			continue
		case i+1 < len(lines) && isAttribution(trimmed+" "+strings.TrimSpace(lines[i+1])):
			i++ // an attribution cut over two lines
			continue
		}
		out = append(out, l)
	}
	return tidy(strings.Join(out, "\n"))
}

// dropQuotes removes from an HTML body the quote containers mail clients
// wrap the message answered in: Gmail's gmail_quote, Thunderbird's
// moz-cite-prefix, a blockquote of type cite (Apple Mail, Thunderbird);
// and Outlook's reply header, after which everything is the quote. A
// Gmail container that starts with a forward marker is how Gmail forwards
// a message, not a quote: it is kept. Any other blockquote is the
// sender's.
func dropQuotes(src string) string {
	var out strings.Builder
	for {
		lt := strings.IndexByte(src, '<')
		if lt < 0 || !opensTag(src[lt:]) {
			if lt < 0 {
				out.WriteString(src)
				return out.String()
			}
			out.WriteString(src[:lt+1])
			src = src[lt+1:]
			continue
		}
		gt := strings.IndexByte(src[lt:], '>')
		if gt < 0 {
			out.WriteString(src)
			return out.String()
		}
		raw := src[lt+1 : lt+gt]
		name, closing := tagName(raw)
		attrs := strings.ToLower(raw)
		switch {
		case closing:
		case outlookQuote(name, attrs):
			out.WriteString(src[:lt])
			return out.String()
		case quoteContainer(name, attrs):
			rest := src[lt+gt+1:]
			end := closingEnd(rest, name)
			if name != "div" || !startsForward(rest[:end]) {
				out.WriteString(src[:lt])
				src = rest[end:]
				continue
			}
		}
		out.WriteString(src[:lt+gt+1])
		src = src[lt+gt+1:]
	}
}

// citeType is the type attribute of a quoting blockquote.
var citeType = regexp.MustCompile(`\btype\s*=\s*["']?cite\b`)

func quoteContainer(name, attrs string) bool {
	switch name {
	case "blockquote":
		return citeType.MatchString(attrs) || strings.Contains(attrs, "gmail_quote")
	case "div":
		return strings.Contains(attrs, "gmail_quote") || strings.Contains(attrs, "moz-cite-prefix")
	}
	return false
}

// startsForward tells whether the text of an HTML fragment starts with a
// forward marker.
func startsForward(fragment string) bool {
	first, _, _ := strings.Cut(HTMLText(fragment), "\n")
	return forwardMarker.MatchString(strings.TrimSpace(first))
}

// outlookQuote is where Outlook's quote starts: its reply header, or the
// rule above it.
func outlookQuote(name, attrs string) bool {
	return strings.Contains(attrs, "appendonsend") || strings.Contains(attrs, "divrplyfwdmsg") ||
		name == "hr" && strings.Contains(attrs, "stopspelling")
}

// closingEnd is the offset just after the tag that closes an element name
// whose opening tag ends where src starts, counting the nested ones; the
// end of src when it is never closed.
func closingEnd(src, name string) int {
	depth, at := 1, 0
	for {
		lt := strings.IndexByte(src[at:], '<')
		if lt < 0 {
			return len(src)
		}
		lt += at
		gt := strings.IndexByte(src[lt:], '>')
		if gt < 0 {
			return len(src)
		}
		raw := src[lt+1 : lt+gt]
		at = lt + gt + 1
		if n, closing := tagName(raw); n == name && !strings.HasSuffix(raw, "/") {
			if closing {
				depth--
			} else {
				depth++
			}
			if depth == 0 {
				return at
			}
		}
	}
}
