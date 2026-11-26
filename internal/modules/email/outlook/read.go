package outlook

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/modules/email"
)

// Mailbox reads one Outlook account. It only looks.
type Mailbox struct {
	c *client
}

var (
	_ email.Mailbox       = (*Mailbox)(nil)
	_ email.LimitedSearch = (*Mailbox)(nil)
)

// New returns the mailbox of an Outlook account (acc.OAuth set), its access
// tokens from tokens. It does not connect.
func New(acc email.Account, tokens Tokens, opts ...Option) (*Mailbox, error) {
	c, err := newClient(acc, tokens, opts)
	if err != nil {
		return nil, err
	}
	return &Mailbox{c: c}, nil
}

// Check is the connection test of the reading side: the inbox folder.
func (m *Mailbox) Check(ctx context.Context) error {
	q := url.Values{"$select": {"id"}}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: "mailFolders/inbox", query: q}, nil, nil); err != nil {
		return readError(err, email.ErrAuthFailed)
	}
	return nil
}

// SearchWindow is how many matches a search reaches: Graph ranks the
// matches of a text search by relevance and gives its SearchWindow first,
// sorted newest first here, so a newer match may be left out; and it cannot
// search by read state, so an unread-only search keeps the unread ones
// among its SearchWindow most recent matches.
const SearchWindow = 100

// wellKnown are the well-known names of mail folders Graph takes in a path.
var wellKnown = []string{"inbox", "sentitems", "drafts", "archive", "deleteditems", "junkemail"}

// summarySelect are the properties a listing reads.
const summarySelect = "id,from,subject,receivedDateTime,isRead,hasAttachments"

func limitOf(n int) (int, error) {
	switch {
	case n == 0:
		return email.DefaultLimit, nil
	case n < 0 || n > email.MaxLimit:
		return 0, fmt.Errorf("%w: limit %d not in 1..%d", email.ErrInvalidQuery, n, email.MaxLimit)
	}
	return n, nil
}

// List implements email.Mailbox: the newest messages of the folder.
func (m *Mailbox) List(ctx context.Context, q email.Query) ([]email.Summary, error) {
	limit, err := limitOf(q.Limit)
	if err != nil {
		return nil, err
	}
	folder, err := m.folder(ctx, q.Mailbox)
	if err != nil {
		return nil, err
	}
	return m.messages(ctx, q.Mailbox, folder, url.Values{
		"$top": {strconv.Itoa(limit)}, "$orderby": {"receivedDateTime desc"}, "$select": {summarySelect},
	})
}

// SearchLimited implements email.LimitedSearch: a search reaches only
// SearchWindow matches, and reports that window when Graph filled it.
func (m *Mailbox) SearchLimited(ctx context.Context, q email.SearchQuery) ([]email.Summary, int, error) {
	return m.search(ctx, q)
}

// Search implements email.Mailbox: the messages of the folder that match
// every criterion, through KQL, sorted newest first here; the unread ones
// are kept here too. Read state alone is no KQL: the folder's SearchWindow
// most recent messages are listed, and the unread ones kept.
func (m *Mailbox) Search(ctx context.Context, q email.SearchQuery) ([]email.Summary, error) {
	found, _, err := m.search(ctx, q)
	return found, err
}

// search is Search, and SearchWindow when Graph gave a full window of
// matches: older ones, or for a text search less relevant ones, may match
// too.
func (m *Mailbox) search(ctx context.Context, q email.SearchQuery) ([]email.Summary, int, error) {
	if q.Empty() {
		return nil, 0, fmt.Errorf("%w: no criterion", email.ErrInvalidQuery)
	}
	limit, err := limitOf(q.Limit)
	if err != nil {
		return nil, 0, err
	}
	kql, err := searchQuery(q)
	if err != nil {
		return nil, 0, err
	}
	folder, err := m.folder(ctx, q.Mailbox)
	if err != nil {
		return nil, 0, err
	}
	query := url.Values{"$top": {strconv.Itoa(SearchWindow)}, "$select": {summarySelect}}
	if kql == "" {
		query.Set("$orderby", "receivedDateTime desc")
	} else {
		query.Set("$search", `"`+strings.ReplaceAll(kql, `"`, `\"`)+`"`)
	}
	found, err := m.messages(ctx, q.Mailbox, folder, query)
	if err != nil {
		return nil, 0, err
	}
	recent := 0
	if len(found) >= SearchWindow {
		recent = SearchWindow
	}
	if q.UnseenOnly {
		found = slices.DeleteFunc(found, func(s email.Summary) bool { return s.Seen })
	}
	if len(found) > limit {
		found = found[:limit]
	}
	return found, recent, nil
}

// searchQuery writes the criteria as KQL, from data only: the text and the
// sender in double quotes, their own quotes and backslashes removed, so
// that nothing typed becomes an operator; days as received bounds, Since
// inclusive, Before exclusive. Read state is not KQL: it is filtered by
// the caller.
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
		terms = append(terms, "received>="+q.Since.Format(time.DateOnly))
	}
	if !q.Before.IsZero() {
		terms = append(terms, "received<"+q.Before.Format(time.DateOnly))
	}
	return strings.Join(terms, " "), nil
}

// quoted is s made safe inside double quotes: no quote, no backslash, no
// control character, spaces collapsed.
func quoted(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, " "))
	return strings.Join(strings.Fields(s), " ")
}

// folder is the path of a mailbox name: the inbox when empty, a well-known
// name as such, else the id of the top folder of that display name; an
// unknown name is an invalid query, by the name only.
func (m *Mailbox) folder(ctx context.Context, name string) (string, error) {
	if name == "" {
		return "inbox", nil
	}
	if i := slices.IndexFunc(wellKnown, func(w string) bool { return strings.EqualFold(w, name) }); i >= 0 {
		return wellKnown[i], nil
	}
	var out struct {
		Value []struct {
			ID string `json:"id"`
		} `json:"value"`
	}
	q := url.Values{"$filter": {"displayName eq '" + strings.ReplaceAll(name, "'", "''") + "'"}, "$select": {"id,displayName"}}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: "mailFolders", query: q}, &out, nil); err != nil {
		return "", readError(err, unknownMailbox(name))
	}
	for _, f := range out.Value {
		if messageIDRe.MatchString(f.ID) {
			return url.PathEscape(f.ID), nil
		}
	}
	return "", unknownMailbox(name)
}

// unknownMailbox is the error of a mailbox that does not exist, by its name
// only, as imap writes it.
func unknownMailbox(name string) error {
	if name == "" {
		name = "inbox"
	}
	return fmt.Errorf("%w: mailbox %q", email.ErrInvalidQuery, name)
}

// messages lists a folder's messages, newest first. name is the mailbox as
// asked, for the error of a folder gone.
func (m *Mailbox) messages(ctx context.Context, name, folder string, q url.Values) ([]email.Summary, error) {
	var page struct {
		Value []graphMessage `json:"value"`
	}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: "mailFolders/" + folder + "/messages", query: q}, &page, nil); err != nil {
		return nil, readError(err, unknownMailbox(name))
	}
	out := make([]email.Summary, 0, len(page.Value))
	for _, msg := range page.Value {
		if !messageIDRe.MatchString(msg.ID) {
			continue
		}
		out = append(out, email.Summary{
			ID: email.MessageID(msg.ID), From: msg.From.address(), Subject: msg.Subject,
			Date: msg.ReceivedDateTime.UTC(), Seen: msg.IsRead, HasAttachments: msg.HasAttachments,
		})
	}
	slices.SortStableFunc(out, func(a, b email.Summary) int { return cmp.Compare(b.Date.UnixNano(), a.Date.UnixNano()) })
	return out, nil
}

// messageSelect are the properties a reading reads.
const messageSelect = "id,from,toRecipients,ccRecipients,subject,receivedDateTime,body,hasAttachments"

// Get implements email.Mailbox: the message as HTML, its text derived from
// it, its attachments described from their metadata, never fetched.
func (m *Mailbox) Get(ctx context.Context, id email.MessageID) (email.Message, error) {
	path, err := messagePath(id)
	if err != nil {
		return email.Message{}, err
	}
	var msg graphMessage
	q := url.Values{"$select": {messageSelect}}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: path, query: q, prefer: []string{preferHTML}}, &msg, nil); err != nil {
		return email.Message{}, readError(err, email.ErrMessageNotFound)
	}
	out := email.Message{
		ID: id, From: msg.From.address(), To: addresses(msg.ToRecipients), Cc: addresses(msg.CcRecipients),
		Subject: msg.Subject, Date: msg.ReceivedDateTime.UTC(),
	}
	content, cut := cut(msg.Body.Content)
	if strings.EqualFold(msg.Body.ContentType, "html") {
		out.HTML = content
		out.Text = email.HTMLText(content)
	} else {
		out.Text = content
	}
	out.Truncated = cut
	if msg.HasAttachments {
		if out.Attachments, err = m.attachments(ctx, path); err != nil {
			return email.Message{}, err
		}
	}
	return out, nil
}

// attachments describes a message's attachments: their metadata only, never
// their content.
func (m *Mailbox) attachments(ctx context.Context, path string) ([]email.Attachment, error) {
	var page struct {
		Value []struct {
			Name        string `json:"name"`
			ContentType string `json:"contentType"`
			Size        int64  `json:"size"`
		} `json:"value"`
	}
	q := url.Values{"$select": {"name,contentType,size"}}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: path + "/attachments", query: q}, &page, nil); err != nil {
		return nil, readError(err, email.ErrMessageNotFound)
	}
	out := make([]email.Attachment, 0, len(page.Value))
	for _, a := range page.Value {
		out = append(out, email.Attachment{Name: a.Name, ContentType: a.ContentType, Size: a.Size})
	}
	return out, nil
}

// headersSelect are the properties a reply reads.
const headersSelect = "internetMessageId,internetMessageHeaders,from,subject,receivedDateTime"

// Headers implements email.Mailbox: what a reply needs, no body.
// In-Reply-To and References come from the message's internet headers,
// empty when it has none.
func (m *Mailbox) Headers(ctx context.Context, id email.MessageID) (email.Headers, error) {
	path, err := messagePath(id)
	if err != nil {
		return email.Headers{}, err
	}
	var msg graphMessage
	q := url.Values{"$select": {headersSelect}}
	if err := m.c.do(ctx, request{method: http.MethodGet, path: path, query: q}, &msg, nil); err != nil {
		return email.Headers{}, readError(err, email.ErrMessageNotFound)
	}
	return email.Headers{
		From: msg.From.address(), Subject: msg.Subject, Date: msg.ReceivedDateTime.UTC(),
		MessageID:  strings.TrimSpace(msg.InternetMessageID),
		InReplyTo:  strings.Fields(msg.header("In-Reply-To")),
		References: strings.Fields(msg.header("References")),
	}, nil
}

// messagePath is the escaped path of a message, its id checked.
func messagePath(id email.MessageID) (string, error) {
	if !messageIDRe.MatchString(string(id)) {
		return "", fmt.Errorf("%w: not a Graph message id", email.ErrInvalidMessageID)
	}
	return "messages/" + url.PathEscape(string(id)), nil
}

// cut cuts s at MaxPartBytes, on a UTF-8 boundary.
func cut(s string) (string, bool) {
	s = strings.ToValidUTF8(s, "�")
	if len(s) <= email.MaxPartBytes {
		return s, false
	}
	n := email.MaxPartBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

// graphMessage is a message of Graph, as $select gives it.
type graphMessage struct {
	ID               string    `json:"id"`
	Subject          string    `json:"subject"`
	ReceivedDateTime time.Time `json:"receivedDateTime"`
	IsRead           bool      `json:"isRead"`
	HasAttachments   bool      `json:"hasAttachments"`
	ParentFolderID   string    `json:"parentFolderId"`
	// ChangeKey is the version of the message: it changes when the message
	// does (a draft edited), its immutable id does not.
	ChangeKey    string      `json:"changeKey"`
	From         *recipient  `json:"from"`
	ToRecipients []recipient `json:"toRecipients"`
	CcRecipients []recipient `json:"ccRecipients"`
	Body         struct {
		ContentType string `json:"contentType"`
		Content     string `json:"content"`
	} `json:"body"`
	InternetMessageID      string `json:"internetMessageId"`
	InternetMessageHeaders []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"internetMessageHeaders"`
}

// header is the first internet header of a name, in any case.
func (m graphMessage) header(name string) string {
	for _, h := range m.InternetMessageHeaders {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

// recipient is a Graph recipient.
type recipient struct {
	EmailAddress struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
}

func (r *recipient) address() email.Address {
	if r == nil {
		return email.Address{}
	}
	return email.Address{Name: r.EmailAddress.Name, Email: r.EmailAddress.Address}
}

func addresses(list []recipient) []email.Address {
	if len(list) == 0 {
		return nil
	}
	out := make([]email.Address, 0, len(list))
	for i := range list {
		out = append(out, list[i].address())
	}
	return out
}
