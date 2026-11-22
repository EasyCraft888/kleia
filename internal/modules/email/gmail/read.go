package gmail

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // charsets beyond UTF-8 and US-ASCII

	"github.com/easycraft/kleia/internal/modules/email"
)

// Mailbox reads one Gmail account. It only looks.
type Mailbox struct {
	c *client
}

var _ email.Mailbox = (*Mailbox)(nil)

// New returns the mailbox of a Gmail account (acc.OAuth set), its access
// tokens from tokens. It does not connect.
func New(acc email.Account, tokens Tokens, opts ...Option) (*Mailbox, error) {
	c, err := newClient(acc, tokens, opts)
	if err != nil {
		return nil, err
	}
	return &Mailbox{c: c}, nil
}

// Check is the connection test of the reading side: the account's profile.
func (m *Mailbox) Check(ctx context.Context) error {
	_, err := m.c.profile(ctx)
	return err
}

// concurrency bounds the messages read at once for one listing.
const concurrency = 4

// messageIDRe is the form of a Gmail message id.
var messageIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// summaryHeaders are the headers a listing reads.
var summaryHeaders = []string{"From", "Subject", "Date"}

// replyHeaders are the headers a reply reads (ADR 0026).
var replyHeaders = []string{"From", "Subject", "Date", "Message-ID", "In-Reply-To", "References"}

func limitOf(n int) (int, error) {
	switch {
	case n == 0:
		return email.DefaultLimit, nil
	case n < 0 || n > email.MaxLimit:
		return 0, fmt.Errorf("%w: limit %d not in 1..%d", email.ErrInvalidQuery, n, email.MaxLimit)
	}
	return n, nil
}

// List implements email.Mailbox: the newest messages of the label.
func (m *Mailbox) List(ctx context.Context, q email.Query) ([]email.Summary, error) {
	limit, err := limitOf(q.Limit)
	if err != nil {
		return nil, err
	}
	label, err := m.label(ctx, q.Mailbox)
	if err != nil {
		return nil, err
	}
	return m.listed(ctx, url.Values{"labelIds": {label}, "maxResults": {strconv.Itoa(limit)}})
}

// Search implements email.Mailbox: the messages of the label that match
// every criterion, through Gmail's search operators.
func (m *Mailbox) Search(ctx context.Context, q email.SearchQuery) ([]email.Summary, error) {
	if q.Empty() {
		return nil, fmt.Errorf("%w: no criterion", email.ErrInvalidQuery)
	}
	limit, err := limitOf(q.Limit)
	if err != nil {
		return nil, err
	}
	terms, err := searchQuery(q)
	if err != nil {
		return nil, err
	}
	label, err := m.label(ctx, q.Mailbox)
	if err != nil {
		return nil, err
	}
	return m.listed(ctx, url.Values{"labelIds": {label}, "maxResults": {strconv.Itoa(limit)}, "q": {terms}})
}

// searchQuery writes the criteria as Gmail's q, from data only: the text
// and the sender in double quotes, their own quotes and backslashes
// removed, so that nothing typed becomes an operator. Days are bounds in
// seconds since 1970, at midnight UTC: after is exclusive, hence the
// second before Since.
func searchQuery(q email.SearchQuery) (string, error) {
	var terms []string
	for _, t := range []struct{ op, value string }{{"", q.Text}, {"from:", q.From}} {
		if t.value == "" {
			continue
		}
		v := quoted(t.value)
		if v == "" {
			return "", fmt.Errorf("%w: nothing left to search in %q", email.ErrInvalidQuery, strings.TrimSuffix(t.op, ":"))
		}
		terms = append(terms, t.op+`"`+v+`"`)
	}
	if !q.Since.IsZero() {
		terms = append(terms, "after:"+strconv.FormatInt(midnight(q.Since).Unix()-1, 10))
	}
	if !q.Before.IsZero() {
		terms = append(terms, "before:"+strconv.FormatInt(midnight(q.Before).Unix(), 10))
	}
	if q.UnseenOnly {
		terms = append(terms, "is:unread")
	}
	return strings.Join(terms, " "), nil
}

// quoted is s made safe inside double quotes: no quote, no backslash, no
// control character, spaces collapsed.
func quoted(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '"', r == '\\':
			return ' '
		case r < 0x20, r == 0x7f:
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, " "))
	return strings.Join(strings.Fields(s), " ")
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// label is the label id of a mailbox name: INBOX when empty, else a label
// whose id or name is the name exactly; an unknown name is an invalid
// query, by the name only.
func (m *Mailbox) label(ctx context.Context, name string) (string, error) {
	if name == "" || name == "INBOX" {
		return "INBOX", nil
	}
	var out struct {
		Labels []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: "labels"}, &out, nil); err != nil {
		return "", readError(err)
	}
	for _, l := range out.Labels {
		if l.ID == name || l.Name == name {
			return l.ID, nil
		}
	}
	return "", fmt.Errorf("%w: mailbox %q", email.ErrInvalidQuery, name)
}

// listed runs messages.list and reads the summary of every message found,
// newest first.
func (m *Mailbox) listed(ctx context.Context, q url.Values) ([]email.Summary, error) {
	var page struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: "messages", query: q}, &page, nil); err != nil {
		return nil, readError(err)
	}
	found := make([]*email.Summary, len(page.Messages))
	errs := make([]error, len(page.Messages))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, ref := range page.Messages {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			found[i], errs[i] = m.summary(ctx, ref.ID)
		})
	}
	wg.Wait()
	out := make([]email.Summary, 0, len(found))
	for i, s := range found {
		if errs[i] != nil {
			return nil, errs[i]
		}
		if s != nil {
			out = append(out, *s)
		}
	}
	slices.SortStableFunc(out, func(a, b email.Summary) int { return cmp.Compare(b.Date.UnixNano(), a.Date.UnixNano()) })
	return out, nil
}

// summary reads one message's metadata; a message gone since the listing
// is left out.
func (m *Mailbox) summary(ctx context.Context, id string) (*email.Summary, error) {
	if !messageIDRe.MatchString(id) {
		return nil, nil
	}
	msg, err := m.message(ctx, email.MessageID(id), "metadata", summaryHeaders)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &email.Summary{
		ID: email.MessageID(msg.ID), From: firstAddress(msg.Payload.header("From")), Subject: msg.Payload.header("Subject"),
		Date: msg.date(), Seen: !slices.Contains(msg.LabelIDs, "UNREAD"),
		// An approximation: Gmail's metadata does not list the parts.
		HasAttachments: strings.EqualFold(msg.Payload.MimeType, "multipart/mixed"),
	}, nil
}

func isNotFound(err error) bool { return errors.Is(err, email.ErrMessageNotFound) }

// Get implements email.Mailbox: the message in full format, its text and
// HTML decoded, its attachments described, never fetched.
func (m *Mailbox) Get(ctx context.Context, id email.MessageID) (email.Message, error) {
	msg, err := m.message(ctx, id, "full", nil)
	if err != nil {
		return email.Message{}, err
	}
	out := email.Message{
		ID: id, From: firstAddress(msg.Payload.header("From")),
		To: addressList(msg.Payload.header("To")), Cc: addressList(msg.Payload.header("Cc")),
		Subject: msg.Payload.header("Subject"), Date: msg.date(),
	}
	var text, html *part
	msg.Payload.walk(func(p *part) {
		switch {
		case p.attachment():
			out.Attachments = append(out.Attachments, email.Attachment{Name: p.Filename, ContentType: p.MimeType, Size: p.Body.Size})
		case strings.EqualFold(p.MimeType, "text/plain") && text == nil:
			text = p
		case strings.EqualFold(p.MimeType, "text/html") && html == nil:
			html = p
		}
	})
	if text != nil {
		out.Text, out.Truncated = text.decode()
	}
	if html != nil {
		var cut bool
		out.HTML, cut = html.decode()
		out.Truncated = out.Truncated || cut
	}
	return out, nil
}

// Headers implements email.Mailbox: what a reply needs, no body.
func (m *Mailbox) Headers(ctx context.Context, id email.MessageID) (email.Headers, error) {
	msg, err := m.message(ctx, id, "metadata", replyHeaders)
	if err != nil {
		return email.Headers{}, err
	}
	return email.Headers{
		From: firstAddress(msg.Payload.header("From")), Subject: msg.Payload.header("Subject"), Date: msg.date(),
		MessageID:  strings.TrimSpace(msg.Payload.header("Message-ID")),
		InReplyTo:  strings.Fields(msg.Payload.header("In-Reply-To")),
		References: strings.Fields(msg.Payload.header("References")),
	}, nil
}

// message is GET messages/{id} in a format.
func (m *Mailbox) message(ctx context.Context, id email.MessageID, format string, headers []string) (gmailMessage, error) {
	if !messageIDRe.MatchString(string(id)) {
		return gmailMessage{}, fmt.Errorf("%w: not a Gmail message id", email.ErrInvalidMessageID)
	}
	q := url.Values{"format": {format}}
	if len(headers) > 0 {
		q["metadataHeaders"] = headers
	}
	var msg gmailMessage
	if err := m.c.do(ctx, request{method: http.MethodGet, path: "messages/" + string(id), query: q}, &msg, nil); err != nil {
		return gmailMessage{}, readError(err)
	}
	return msg, nil
}

// gmailMessage is a message of the API.
type gmailMessage struct {
	ID           string   `json:"id"`
	ThreadID     string   `json:"threadId"`
	LabelIDs     []string `json:"labelIds"`
	InternalDate string   `json:"internalDate"`
	Payload      part     `json:"payload"`
}

// date is the date Gmail received the message, in UTC.
func (m gmailMessage) date() time.Time {
	ms, err := strconv.ParseInt(m.InternalDate, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// part is a MIME part of a message.
type part struct {
	MimeType string `json:"mimeType"`
	Filename string `json:"filename"`
	Headers  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
	Body struct {
		Size         int64  `json:"size"`
		Data         string `json:"data"`
		AttachmentID string `json:"attachmentId"`
	} `json:"body"`
	Parts []part `json:"parts"`
}

// header is the first value of a header, by name in any case.
func (p *part) header(name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

// walk visits the part and its parts, depth first.
func (p *part) walk(visit func(*part)) {
	visit(p)
	for i := range p.Parts {
		p.Parts[i].walk(visit)
	}
}

// attachment tells whether the part is a file: named, or held apart.
func (p *part) attachment() bool {
	return p.Filename != "" || p.Body.AttachmentID != ""
}

// decode is the part's body, base64url decoded, in UTF-8 from its charset,
// cut at MaxPartBytes. It is best effort: an unknown charset keeps what
// could be read.
func (p *part) decode() (string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(p.Body.Data, "="))
	if err != nil {
		raw = nil
	}
	var h message.Header
	if mediaType, params, err := mime.ParseMediaType(p.header("Content-Type")); err == nil {
		h.SetContentType(mediaType, params)
	} else {
		h.SetContentType(p.MimeType, nil)
	}
	entity, _ := message.New(h, bytes.NewReader(raw)) // an unknown charset still yields a readable entity
	decoded, _ := io.ReadAll(io.LimitReader(entity.Body, email.MaxPartBytes+1))
	text := strings.ToValidUTF8(string(decoded), "�")
	if len(text) <= email.MaxPartBytes {
		return text, false
	}
	n := email.MaxPartBytes
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n], true
}

// firstAddress is the first address of a header, or the header as a name
// when it does not parse.
func firstAddress(v string) email.Address {
	if list := addressList(v); len(list) > 0 {
		return list[0]
	}
	return email.Address{Name: strings.TrimSpace(v)}
}

func addressList(v string) []email.Address {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	list, err := (&mail.AddressParser{WordDecoder: &mime.WordDecoder{CharsetReader: message.CharsetReader}}).ParseList(v)
	if err != nil {
		return nil
	}
	out := make([]email.Address, 0, len(list))
	for _, a := range list {
		out = append(out, email.Address{Name: a.Name, Email: a.Address})
	}
	return out
}
