package mailapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/mail"
	"strings"
	"time"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // the charsets of the bodies read

	"github.com/easycraft/kleia/internal/modules/email"
)

// maxSource bounds the source of a message the get script returns, in
// characters: enough for its text and HTML, attachments are described
// apart.
const maxSource = 4 << 20

// summary is a message as the list and search scripts report it.
type summary struct {
	ID          string `json:"id"`
	Mailbox     string `json:"mailbox"`
	From        string `json:"from"`
	Subject     string `json:"subject"`
	Date        string `json:"date"`
	Read        bool   `json:"read"`
	Attachments bool   `json:"attachments"`
}

func (s summary) toEmail(f ids) (email.Summary, bool) {
	id, ok := f.encode(s.Mailbox, s.ID)
	if !ok {
		return email.Summary{}, false
	}
	return email.Summary{
		ID: id, From: address(s.From), Subject: s.Subject,
		Date: date(s.Date), Seen: s.Read, HasAttachments: s.Attachments,
	}, true
}

// summaries are the messages a script reported, but those whose id cannot
// be one.
func summaries(in []summary, f ids) []email.Summary {
	out := make([]email.Summary, 0, len(in))
	for _, s := range in {
		if e, ok := s.toEmail(f); ok {
			out = append(out, e)
		}
	}
	return out
}

// date reads a date as the scripts write it, RFC 3339; zero when absent.
func date(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func limitOf(n int) (int, error) {
	switch {
	case n == 0:
		return email.DefaultLimit, nil
	case n < 0 || n > email.MaxLimit:
		return 0, fmt.Errorf("%w: limit %d not in 1..%d", email.ErrInvalidQuery, n, email.MaxLimit)
	}
	return n, nil
}

// List implements email.Mailbox: the newest messages of the mailbox, the
// inbox when none is named.
func (m *Mailbox) List(ctx context.Context, q email.Query) ([]email.Summary, error) {
	limit, err := limitOf(q.Limit)
	if err != nil {
		return nil, err
	}
	in := struct {
		Account string `json:"account"`
		Mailbox string `json:"mailbox"`
		Limit   int    `json:"limit"`
	}{m.account, q.Mailbox, limit}
	var out struct {
		Messages []summary `json:"messages"`
	}
	if err := m.run(ctx, m.s.list, in, &out); err != nil {
		return nil, readError(err, q.Mailbox)
	}
	return summaries(out.Messages, m.s.ids), nil
}

// Search implements email.Mailbox: the messages matching every criterion
// among the SearchWindow most recent of the mailbox, newest first.
func (m *Mailbox) Search(ctx context.Context, q email.SearchQuery) ([]email.Summary, error) {
	found, _, err := m.SearchLimited(ctx, q)
	return found, err
}

// SearchLimited implements email.LimitedSearch: Search, and SearchWindow
// when the mailbox holds more messages than the window scanned.
func (m *Mailbox) SearchLimited(ctx context.Context, q email.SearchQuery) ([]email.Summary, int, error) {
	if q.Empty() {
		return nil, 0, fmt.Errorf("%w: no criterion", email.ErrInvalidQuery)
	}
	limit, err := limitOf(q.Limit)
	if err != nil {
		return nil, 0, err
	}
	in := struct {
		Account string `json:"account"`
		Mailbox string `json:"mailbox"`
		Window  int    `json:"window"`
		Limit   int    `json:"limit"`
		Text    string `json:"text"`
		From    string `json:"from"`
		Since   string `json:"since"`
		Before  string `json:"before"`
		Unread  bool   `json:"unread"`
	}{
		Account: m.account, Mailbox: q.Mailbox, Window: SearchWindow, Limit: limit,
		Text: q.Text, From: q.From, Since: day(q.Since), Before: day(q.Before), Unread: q.UnseenOnly,
	}
	var out struct {
		Messages []summary `json:"messages"`
		Total    int       `json:"total"`
	}
	if err := m.run(ctx, m.s.search, in, &out); err != nil {
		return nil, 0, readError(err, q.Mailbox)
	}
	found := summaries(out.Messages, m.s.ids)
	if len(found) > limit {
		found = found[:limit]
	}
	recent := 0
	if out.Total > SearchWindow {
		recent = SearchWindow
	}
	return found, recent, nil
}

// day is a bound of a search, as the scripts read it: RFC 3339, empty for
// none.
func day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

// recipient is a recipient as the get script reports it.
type recipient struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

func recipients(in []recipient) []email.Address {
	out := make([]email.Address, 0, len(in))
	for _, r := range in {
		out = append(out, email.Address{Name: r.Name, Email: r.Address})
	}
	return out
}

// Get implements email.Mailbox: the message's text as the app gives it,
// its HTML as the app gives it or else from its source, its attachments
// described, never saved.
func (m *Mailbox) Get(ctx context.Context, id email.MessageID) (email.Message, error) {
	ref, err := m.s.ids.decode(id)
	if err != nil {
		return email.Message{}, err
	}
	in := struct {
		Account   string `json:"account"`
		Mailbox   string `json:"mailbox"`
		ID        string `json:"id"`
		MaxSource int    `json:"maxSource"`
	}{m.account, ref.Mailbox, ref.ID, maxSource}
	var out struct {
		From            string      `json:"from"`
		To              []recipient `json:"to"`
		Cc              []recipient `json:"cc"`
		Subject         string      `json:"subject"`
		Date            string      `json:"date"`
		Text            string      `json:"text"`
		HTML            string      `json:"html"`
		Source          string      `json:"source"`
		SourceTruncated bool        `json:"sourceTruncated"`
		Attachments     []struct {
			Name string `json:"name"`
			Type string `json:"type"`
			Size int64  `json:"size"`
		} `json:"attachments"`
	}
	if err := m.run(ctx, m.s.get, in, &out); err != nil {
		return email.Message{}, readError(err, ref.Mailbox)
	}
	msg := email.Message{
		ID: id, From: address(out.From), To: recipients(out.To), Cc: recipients(out.Cc),
		Subject: out.Subject, Date: date(out.Date),
	}
	var textCut, htmlCut bool
	msg.Text, textCut = cut(out.Text)
	html := out.HTML
	if html == "" {
		html = htmlOf(out.Source)
	}
	msg.HTML, htmlCut = cut(html)
	msg.Truncated = textCut || htmlCut || (out.SourceTruncated && msg.HTML != "")
	for _, a := range out.Attachments {
		msg.Attachments = append(msg.Attachments, email.Attachment{Name: a.Name, ContentType: a.Type, Size: a.Size})
	}
	return msg, nil
}

// htmlOf is the first HTML part of a raw message that is not an
// attachment, decoded to UTF-8; empty when it has none or does not parse.
func htmlOf(source string) string {
	if source == "" {
		return ""
	}
	ent, err := message.Read(strings.NewReader(source))
	if ent == nil || (err != nil && !message.IsUnknownCharset(err) && !message.IsUnknownEncoding(err)) {
		return ""
	}
	var found string
	_ = ent.Walk(func(_ []int, part *message.Entity, err error) error {
		if err != nil || found != "" {
			return nil //nolint:nilerr // a part that does not parse is skipped
		}
		ct, _, _ := part.Header.ContentType()
		disp, _, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		if ct != "text/html" || disp == "attachment" {
			return nil
		}
		body, err := io.ReadAll(io.LimitReader(part.Body, 2*email.MaxPartBytes))
		if err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
			found = string(bytes.ToValidUTF8(body, []byte("�")))
		}
		return nil
	})
	return found
}

// cut is s cut at MaxPartBytes, a rune cut in half dropped, and whether it
// was.
func cut(s string) (string, bool) {
	if len(s) <= email.MaxPartBytes {
		return s, false
	}
	return strings.ToValidUTF8(s[:email.MaxPartBytes], ""), true
}

// Headers implements email.Mailbox: what a reply needs, no body; the ids
// from the message's headers as the app gives them.
func (m *Mailbox) Headers(ctx context.Context, id email.MessageID) (email.Headers, error) {
	ref, err := m.s.ids.decode(id)
	if err != nil {
		return email.Headers{}, err
	}
	in := struct {
		Account string `json:"account"`
		Mailbox string `json:"mailbox"`
		ID      string `json:"id"`
	}{m.account, ref.Mailbox, ref.ID}
	var out struct {
		From      string `json:"from"`
		Subject   string `json:"subject"`
		Date      string `json:"date"`
		MessageID string `json:"messageId"`
		Headers   string `json:"headers"`
	}
	if err := m.run(ctx, m.s.headers, in, &out); err != nil {
		return email.Headers{}, readError(err, ref.Mailbox)
	}
	h := email.Headers{From: address(out.From), Subject: out.Subject, Date: date(out.Date)}
	var header mail.Header
	if parsed, err := mail.ReadMessage(strings.NewReader(strings.TrimRight(out.Headers, "\r\n") + "\r\n\r\n")); err == nil {
		header = parsed.Header
	}
	h.MessageID = strings.TrimSpace(header.Get("Message-Id"))
	if h.MessageID == "" && strings.TrimSpace(out.MessageID) != "" {
		h.MessageID = "<" + strings.Trim(strings.TrimSpace(out.MessageID), "<>") + ">"
	}
	h.InReplyTo = strings.Fields(header.Get("In-Reply-To"))
	h.References = strings.Fields(header.Get("References"))
	return h, nil
}
