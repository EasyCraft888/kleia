package email

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Names of the tools.
const (
	ToolList   = "email.list"
	ToolSearch = "email.search"
	ToolRead   = "email.read"
)

// DefaultRules are the module's default permission levels: the read tools
// only look and never mark a message as read, so they need no validation of
// their own, unless a rule of the user says otherwise. email.send has no
// rule: it is confirmed by default (policy.DefaultLevel).
var DefaultRules = []ports.PermissionRule{
	{Pattern: ToolList, Level: ports.LevelAuto},
	{Pattern: ToolSearch, Level: ports.LevelAuto},
	{Pattern: ToolRead, Level: ports.LevelAuto},
}

// Tools returns the tools of the module, built on one Inbox: the read tools
// and email.send.
func Tools(d Deps) []command.Handler {
	in := NewInbox(d)
	return []command.Handler{listTool{in}, searchTool{in}, readTool{in}, sendTool{in}}
}

// readEffects: mail is external content, and reading changes nothing.
var readEffects = command.Effects{Impact: command.ReadOnly, Output: command.Untrusted, Source: ports.SourceEmail}

const listSchema = `{
  "type": "object",
  "properties": {
    "account": {"type": "string", "description": "Only this account; omit to list every account."},
    "mailbox": {"type": "string", "description": "The folder; omit for the inbox."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 100, "description": "Maximum number of messages in all (default 20)."}
  },
  "additionalProperties": false
}`

const searchSchema = `{
  "type": "object",
  "properties": {
    "account": {"type": "string", "description": "Only this account; omit to search every account."},
    "mailbox": {"type": "string", "description": "The folder; omit for the inbox."},
    "text": {"type": "string", "minLength": 1, "description": "Words searched in the headers and the body."},
    "from": {"type": "string", "minLength": 1, "description": "Searched in the sender's name and address."},
    "since": {"type": "string", "format": "date", "description": "First day included, YYYY-MM-DD."},
    "before": {"type": "string", "format": "date", "description": "Day excluded, YYYY-MM-DD."},
    "unread": {"type": "boolean", "description": "Only unread messages."},
    "limit": {"type": "integer", "minimum": 1, "maximum": 100, "description": "Maximum number of messages in all (default 20)."}
  },
  "additionalProperties": false
}`

const readSchema = `{
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {"type": "string", "minLength": 3, "description": "The id of the message, as email.list or email.search gave it."}
  },
  "additionalProperties": false
}`

const listingNote = ` The result is {"messages": [{id, account, from, subject, date, seen, hasAttachments}], "errors": [{account, error}]}, ` +
	`newest first; "errors" lists the accounts that did not answer. Read a message with email.read and its id.`

// searchLimitsNote describes the limits of email.search (LimitedSearch).
const searchLimitsNote = ` When an account can only search a window of its most recent matches (any search of an Outlook account: ` +
	`the 100 matches it ranks first, or for an unread-only search its 100 most recent; any search of an Apple Mail account: the 500 most recent messages of the mailbox) ` +
	`and that window was full, the result also has "limits": [{account, searchedRecent}]: that account searched only its ` +
	`searchedRecent most recent matches, older ones may match too.`

// Listing tools.

type listTool struct{ in *Inbox }

func (listTool) Spec() command.Spec {
	return command.Spec{
		Name:        ToolList,
		Description: "List the newest messages of the user's email accounts." + listingNote,
		InputSchema: json.RawMessage(listSchema),
		Activity:    &command.Activity{},
	}
}

func (listTool) Effects() command.Effects { return readEffects }

func (t listTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Account string `json:"account"`
		Mailbox string `json:"mailbox"`
		Limit   int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolList, command.ErrInvalidArgs)
	}
	page, err := t.in.List(ctx, InboxQuery{Account: in.Account, Mailbox: in.Mailbox, Limit: in.Limit})
	return listing(ToolList, in.Account, page, err)
}

type searchTool struct{ in *Inbox }

func (searchTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolSearch,
		Description: "Search the messages of the user's email accounts. Give at least one of text, from, since, before, unread; " +
			"messages match every criterion given." + listingNote + searchLimitsNote,
		InputSchema: json.RawMessage(searchSchema),
		Activity:    &command.Activity{Object: "text"},
	}
}

func (searchTool) Effects() command.Effects { return readEffects }

func (t searchTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		Account string `json:"account"`
		Mailbox string `json:"mailbox"`
		Text    string `json:"text"`
		From    string `json:"from"`
		Since   string `json:"since"`
		Before  string `json:"before"`
		Unread  bool   `json:"unread"`
		Limit   int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolSearch, command.ErrInvalidArgs)
	}
	q := SearchQuery{Query: Query{Mailbox: in.Mailbox, Limit: in.Limit}, Text: in.Text, From: in.From, UnseenOnly: in.Unread}
	var errSince, errBefore error
	q.Since, errSince = date(in.Since)
	q.Before, errBefore = date(in.Before)
	if err := errors.Join(errSince, errBefore); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w: %w", ToolSearch, command.ErrInvalidArgs, err)
	}
	page, err := t.in.Search(ctx, in.Account, q)
	return listing(ToolSearch, in.Account, page, err)
}

func date(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("date %q is not YYYY-MM-DD", s)
	}
	return t, nil
}

type listedJSON struct {
	ID             string `json:"id"`
	Account        string `json:"account"`
	From           string `json:"from"`
	Subject        string `json:"subject"`
	Date           string `json:"date"`
	Seen           bool   `json:"seen"`
	HasAttachments bool   `json:"hasAttachments"`
}

type searchLimitJSON struct {
	Account        string `json:"account"`
	SearchedRecent int    `json:"searchedRecent"`
}

type accountErrorJSON struct {
	Account string `json:"account"`
	Error   string `json:"error"`
}

// listing is the result of a listing tool. A named account that fails, or
// every account failing, fails the call.
func listing(tool, named string, page Page, err error) (command.Output, error) {
	if err != nil {
		return command.Output{}, toolError(tool, named, err)
	}
	if len(page.Errors) > 0 && (named != "" || page.AllFailed()) {
		e := page.Errors[0]
		return command.Output{}, fmt.Errorf("%s: account %s: %s", tool, e.Account, Reason(e.Err))
	}
	out := struct {
		Messages []listedJSON       `json:"messages"`
		Errors   []accountErrorJSON `json:"errors,omitempty"`
		Limits   []searchLimitJSON  `json:"limits,omitempty"`
	}{Messages: make([]listedJSON, 0, len(page.Messages))}
	for _, m := range page.Messages {
		out.Messages = append(out.Messages, listedJSON{
			ID: m.Ref(), Account: m.Account, From: formatAddress(m.From),
			Subject: m.Subject, Date: formatDate(m.Date), Seen: m.Seen, HasAttachments: m.HasAttachments,
		})
	}
	for _, e := range page.Errors {
		out.Errors = append(out.Errors, accountErrorJSON{Account: e.Account, Error: Reason(e.Err)})
	}
	for _, l := range page.Limits {
		out.Limits = append(out.Limits, searchLimitJSON(l))
	}
	return output(tool, out)
}

// Reading.

type readTool struct{ in *Inbox }

func (readTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolRead,
		Description: "Read one message of the user's email, by the id email.list or email.search gave. " +
			`The result is {id, from, to, cc, subject, date, text, truncated, attachments: [{name, contentType, size}]}; ` +
			"the text is cut when long (truncated). Attachments are described, never opened.",
		InputSchema: json.RawMessage(readSchema),
		Activity:    &command.Activity{},
	}
}

func (readTool) Effects() command.Effects { return readEffects }

type attachmentJSON struct {
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

type messageJSON struct {
	ID          string           `json:"id"`
	From        string           `json:"from"`
	To          []string         `json:"to"`
	Cc          []string         `json:"cc"`
	Subject     string           `json:"subject"`
	Date        string           `json:"date"`
	Text        string           `json:"text"`
	Truncated   bool             `json:"truncated"`
	Attachments []attachmentJSON `json:"attachments"`
}

func (t readTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolRead, command.ErrInvalidArgs)
	}
	msg, err := t.in.Get(ctx, in.ID)
	if err != nil {
		account, _, _, _ := ParseRef(in.ID) // an invalid reference names no account
		return command.Output{}, toolError(ToolRead, account, err)
	}
	return output(ToolRead, readResult(in.ID, msg))
}

func readResult(ref string, msg Message) messageJSON {
	text := msg.Text
	if text == "" && msg.HTML != "" {
		text = HTMLText(msg.HTML)
	}
	text, cut := cutText(text, MaxTextChars)
	out := messageJSON{
		ID: ref, From: formatAddress(msg.From), To: formatAddresses(msg.To), Cc: formatAddresses(msg.Cc),
		Subject: msg.Subject, Date: formatDate(msg.Date), Text: text, Truncated: msg.Truncated || cut,
		Attachments: make([]attachmentJSON, 0, len(msg.Attachments)),
	}
	for _, a := range msg.Attachments {
		out.Attachments = append(out.Attachments, attachmentJSON(a))
	}
	return out
}

// Shared.

// invalid are the errors due to the model's arguments.
var invalid = []error{
	ErrUnknownAccount, ErrInvalidRef, ErrInvalidMessageID, ErrInvalidQuery, ErrAccountRequired, ErrInvalidDraft,
	ErrAttachmentTooLarge, ErrAttachmentsTooLarge, ErrAttachmentChanged, ErrAttachmentsTooLargeForAccount, ErrAttachmentNameTaken,
}

// toolError wraps an error of the use case for the core: the model's
// mistakes are invalid arguments, the rest a failure told by its sentinel.
// Either keeps the error's code (ErrorCode, naming the account), which the
// core gives the interface (command.Result.Error); the model reads the
// text only.
func toolError(tool, account string, err error) error {
	coded := ErrorCode(account, err)
	for _, e := range invalid {
		if errors.Is(err, e) {
			text := fmt.Sprintf("%s: %s: %s", tool, command.ErrInvalidArgs, err)
			if coded == nil {
				return &codedError{text: text, chain: []error{command.ErrInvalidArgs, err}}
			}
			return &codedError{text: text, chain: []error{command.ErrInvalidArgs, coded}}
		}
	}
	text := fmt.Sprintf("%s: %s", tool, Reason(err))
	if coded == nil {
		// No code: the chain, which may carry what a server said, is dropped.
		return errors.New(text)
	}
	return &codedError{text: text, chain: []error{coded}}
}

// codedError is a tool's error whose text is what the model reads and
// whose chain holds what the core reads: ErrInvalidArgs, the code.
type codedError struct {
	text  string
	chain []error
}

func (e *codedError) Error() string   { return e.text }
func (e *codedError) Unwrap() []error { return e.chain }

// reasons are the errors whose text the model may see: their sentinel text
// only, never the wrapped chain, which may carry what a server said.
var reasons = []error{
	ErrNoAccount, ErrUnknownAccount, ErrInvalidAccount, ErrAuthFailed, ErrUnreachable, ErrTLS,
	ErrMessageNotFound, ErrInvalidMessageID, ErrInvalidQuery, ErrInvalidRef,
	ErrAccountRequired, ErrSendRefused, ErrInvalidDraft, ErrOutcomeUnknown, ErrCannotReply, ErrSendNotGranted,
	ErrAutomationDenied, ErrAppUnavailable, ErrAppAccountMissing,
	context.DeadlineExceeded, context.Canceled,
}

// errAccountFailed is told for any other failure of an account.
var errAccountFailed = errors.New("email: the account failed")

// Reason is the text of an account's failure: the sentinel it wraps.
func Reason(err error) string {
	for _, e := range reasons {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return errAccountFailed.Error()
}

// output is compact JSON, "<" and ">" left as they are for the model.
func output(tool string, v any) (command.Output, error) {
	text, err := compactJSON(v)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", tool, err)
	}
	return command.Output{Text: text}, nil
}

// compactJSON is v in compact JSON, without escaping HTML: the encoding of
// a tool's result, and of the journal facts that repeat part of it.
func compactJSON(v any) (string, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", fmt.Errorf("encode: %w", err)
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

func formatAddress(a Address) string {
	if a.Name == "" {
		return a.Email
	}
	return a.Name + " <" + a.Email + ">"
}

func formatAddresses(as []Address) []string {
	out := make([]string, 0, len(as))
	for _, a := range as {
		out = append(out, formatAddress(a))
	}
	return out
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
