package imap

import (
	"bytes"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // charsets beyond UTF-8 and US-ASCII

	"github.com/easycraft/kleia/internal/modules/email"
)

// fetchLimit bounds the encoded bytes fetched for one part: enough for
// MaxPartBytes of decoded text whatever the transfer encoding
// (quoted-printable with soft line breaks is a little over three times the
// decoded size at worst, base64 about four thirds).
const fetchLimit = 4 * email.MaxPartBytes

// bodyPart is the text or the HTML part of a message, as its body
// structure describes it.
type bodyPart struct {
	path []int
	html bool
	info *imap.BodyStructureSinglePart
}

// bodyParts finds the first text/plain and the first text/html part that
// are not attachments.
func bodyParts(bs imap.BodyStructure) []bodyPart {
	var text, html *bodyPart
	if bs == nil {
		return nil
	}
	bs.Walk(func(path []int, part imap.BodyStructure) bool {
		single, ok := part.(*imap.BodyStructureSinglePart)
		if !ok || isAttachment(single) {
			return true
		}
		p := &bodyPart{path: path, info: single}
		switch single.MediaType() {
		case "text/plain":
			if text == nil {
				text = p
			}
		case "text/html":
			if html == nil {
				p.html = true
				html = p
			}
		}
		return true
	})
	var out []bodyPart
	for _, p := range []*bodyPart{text, html} {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// section is BODY.PEEK[<path>]<0.fetchLimit>: the server does not mark the
// message read.
func (p bodyPart) section() *imap.FetchItemBodySection {
	return &imap.FetchItemBodySection{
		Part:    p.path,
		Peek:    true,
		Partial: &imap.SectionPartial{Offset: 0, Size: fetchLimit},
	}
}

// decode turns the raw part into UTF-8 text cut at MaxPartBytes. It is best
// effort: an unknown charset or a damaged encoding keeps what could be read.
func (p bodyPart) decode(raw []byte) (string, bool) {
	cut := int64(p.info.Size) > fetchLimit
	var h message.Header
	h.SetContentType(p.info.MediaType(), p.info.Params)
	h.Set("Content-Transfer-Encoding", p.info.Encoding)
	// An unknown charset or encoding still yields a readable entity.
	entity, _ := message.New(h, bytes.NewReader(raw))
	decoded, _ := io.ReadAll(io.LimitReader(entity.Body, email.MaxPartBytes+1))
	if len(decoded) > email.MaxPartBytes {
		decoded = trimRunes(decoded[:email.MaxPartBytes])
		cut = true
	}
	return strings.ToValidUTF8(string(decoded), "�"), cut
}

// trimRunes drops an incomplete UTF-8 sequence left at the end of b.
func trimRunes(b []byte) []byte {
	for i := 0; i < utf8.UTFMax && len(b) > 0; i++ {
		r, size := utf8.DecodeLastRune(b)
		if r != utf8.RuneError || size > 1 {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}
