package email

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// ToolSend is the name of the sending tool.
const ToolSend = "email.send"

// ViewDraft is the dedicated approval view of email.send: the editable draft.
const ViewDraft ports.ViewType = "email"

// DetailFrom is the approval detail holding the sender address.
const DetailFrom = "from"

// DetailAttachmentsLimit is the approval detail holding, for an email with
// attachments, the limit of its account on their encoded size, in decimal
// bytes (attachmentsLimit): the approval view warns near it (ADR 0085).
const DetailAttachmentsLimit = "attachmentsLimit"

// Errors of sending.
var (
	// ErrAccountRequired: several accounts are enabled and the call names
	// none; there is no default sending account.
	ErrAccountRequired = errors.New("email: name the account to send from")
	// ErrNoRecipient: the email has no recipient at all.
	ErrNoRecipient = errors.New("email: the email has no recipient")
)

// SendTimeout bounds the run of email.send, after the approval (the wait
// for the user is not counted): long enough to submit MaxAttachmentsSize
// over a slow uplink (ADR 0085).
const SendTimeout = 5 * time.Minute

const sendSchema = `{
  "type": "object",
  "required": ["to", "subject", "body"],
  "properties": {
    "account": {"type": "string", "pattern": "^[a-z0-9_]{1,32}$", "description": "The account to send from; required when the user has several accounts."},
    "to": {"type": "array", "items": {"type": "string", "format": "email"}, "description": "The recipients' addresses."},
    "cc": {"type": "array", "items": {"type": "string", "format": "email"}, "description": "Addresses in copy."},
    "bcc": {"type": "array", "items": {"type": "string", "format": "email"}, "description": "Addresses in blind copy: they never appear in the email."},
    "subject": {"type": "string", "pattern": "^[^\\r\\n]*$", "description": "The subject, on one line."},
    "body": {"type": "string", "description": "The plain-text body."},
    "inReplyTo": {"type": "string", "minLength": 1, "description": "To reply to a message: its id, as email.list, email.search or email.read gave it. The reply leaves from that message's account and lands in its thread; omit account."},
    "thread": {
      "type": "object",
      "properties": {
        "inReplyTo": {"type": "string"},
        "references": {"type": "array", "items": {"type": "string"}, "maxItems": 20}
      },
      "additionalProperties": false,
      "description": "The threading of a reply, filled in by the assistant from inReplyTo; never set it."
    },
    "attachments": {"type": "array", "items": {"type": "string", "minLength": 1}, "maxItems": 10, "description": "Files to attach, by their path: read from the folders the user allowed (a relative path is relative to the first one), never written into the body. The user approves them with the email. At most 20 MiB once encoded, all files together."},
    "attachmentFiles": {
      "type": "array",
      "maxItems": 10,
      "items": {
        "type": "object",
        "required": ["path", "size", "sha256"],
        "properties": {
          "path": {"type": "string"},
          "size": {"type": "integer", "minimum": 0},
          "sha256": {"type": "string", "pattern": "^[0-9a-f]{64}$"},
          "downloaded": {"type": "boolean"}
        },
        "additionalProperties": false
      },
      "description": "The files of attachments as the user approves them, filled in by the assistant; never set it."
    }
  },
  "additionalProperties": false
}`

// sendTool sends one plain-text email from one of the user's accounts.
type sendTool struct{ in *Inbox }

var _ command.Preparer = sendTool{}

func (sendTool) Spec() command.Spec {
	return command.Spec{
		Name: ToolSend,
		Description: "Send a plain-text email from one of the user's email accounts; the sender is the account's address. " +
			"The user approves every email before it leaves. " +
			"To attach files, give their paths in attachments: they are read from the user's allowed folders when the email is sent. " +
			`The result is {"sent": true, "recipients": n, "messageId": "<...>", "sentCopy": "saved"|"skipped"|"failed", "sentCopyError": "...", ` +
			`"attachments": [{"name": "...", "size": bytes}]}: ` +
			"messageId is absent when the account's mail app does not tell it; attachments lists the files sent, absent without any " +
			"(the user may remove attachments before approving). " +
			"sentCopy tells whether the user's copy was saved in the account's Sent folder (skipped: the account's server or mail app keeps it itself); " +
			"when it failed, sentCopyError says why, and the email was still sent: never send it again for that. " +
			"To reply to a message, give its id in inReplyTo and your subject: \"Re: \" is added when missing. " +
			"If the call times out, the outcome is unknown: the email may have been sent; never send it again without asking the user.",
		InputSchema: json.RawMessage(sendSchema),
		Activity:    &command.Activity{Object: "subject"},
		View:        ViewDraft,
		OnceOnly:    true,
		Timeout:     SendTimeout,
		// The user edits the draft, not the account it leaves from (ADR
		// 0023), nor the message it answers and its threading (ADR 0026),
		// nor the files approved (ADR 0085).
		Fixed: []string{"account", "inReplyTo", "thread", "attachmentFiles"},
	}
}

// Effects: sending acts on the world; the result is the tool's own.
func (sendTool) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

// Prepare fills in the account before the approval, so the user sees the
// real sender: the only enabled account when the call names none, and its
// address as the DetailFrom detail. It reads the settings; for a reply, it
// also reads the original's headers, once, read only (ADR 0026); for
// attachments, it checks, stats and hashes their files into
// attachmentFiles (ADR 0085).
func (t sendTool) Prepare(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(args, &fields); err != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolSend, command.ErrInvalidArgs)
	}
	if _, ok := fields["thread"]; ok {
		return command.Prepared{}, fmt.Errorf("%s: %w: %w", ToolSend, command.ErrInvalidArgs, ErrThreadReserved)
	}
	if _, ok := fields["attachmentFiles"]; ok {
		return command.Prepared{}, fmt.Errorf("%s: %w: %w", ToolSend, command.ErrInvalidArgs, ErrAttachmentFilesReserved)
	}
	var paths []string
	if raw, ok := fields["attachments"]; ok {
		if err := json.Unmarshal(raw, &paths); err != nil {
			return command.Prepared{}, fmt.Errorf("%s: %w: attachments", ToolSend, command.ErrInvalidArgs)
		}
	}
	var name string
	if raw, ok := fields["account"]; ok {
		if err := json.Unmarshal(raw, &name); err != nil {
			return command.Prepared{}, fmt.Errorf("%s: %w: account", ToolSend, command.ErrInvalidArgs)
		}
	}
	details := map[string]string{}
	raw, reply := fields["inReplyTo"]
	resolved := name
	if reply {
		accountID, err := t.prepareReply(ctx, raw, name, fields, details)
		if err != nil {
			return command.Prepared{}, err
		}
		resolved = accountID
	}
	a, err := t.in.sendingAccount(resolved)
	if err != nil {
		return command.Prepared{}, toolError(ToolSend, resolved, err)
	}
	details[DetailFrom] = a.smtp.Address
	if len(paths) > 0 {
		files, err := t.in.prepareAttachments(ctx, a, paths)
		if err != nil {
			return command.Prepared{}, err
		}
		fields["attachmentFiles"], err = json.Marshal(files)
		if err != nil {
			return command.Prepared{}, fmt.Errorf("%s: %w", ToolSend, err)
		}
		details[DetailAttachmentsLimit] = strconv.FormatInt(attachmentsLimit(a.kind), 10)
	}
	if !reply && name == a.id && len(paths) == 0 {
		return command.Prepared{Details: details}, nil
	}
	fields["account"], _ = json.Marshal(a.id) // a string always marshals
	out, err := json.Marshal(fields)
	if err != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolSend, err)
	}
	return command.Prepared{Args: out, Details: details}, nil
}

// threadArgs is the threading of a reply, in the prepared arguments.
type threadArgs struct {
	InReplyTo  string   `json:"inReplyTo"`
	References []string `json:"references"`
}

// prepareReply looks up the original a reply answers and completes the
// arguments: its threading in thread, the subject prefixed, the original
// shown in the details. It returns the original's account: the reply's.
func (t sendTool) prepareReply(ctx context.Context, raw json.RawMessage, named string, fields map[string]json.RawMessage, details map[string]string) (string, error) {
	var ref, subject string
	if err := json.Unmarshal(raw, &ref); err != nil {
		return "", fmt.Errorf("%s: %w: inReplyTo", ToolSend, command.ErrInvalidArgs)
	}
	if err := json.Unmarshal(fields["subject"], &subject); err != nil {
		return "", fmt.Errorf("%s: %w: subject", ToolSend, command.ErrInvalidArgs)
	}
	refAccount, _, _, err := ParseRef(ref)
	if err != nil {
		return "", toolError(ToolSend, "", err)
	}
	if named != "" && named != refAccount {
		return "", fmt.Errorf("%s: %w: %w", ToolSend, command.ErrInvalidArgs, ErrReplyAccount)
	}
	h, accountID, err := t.lookup(ctx, ref)
	if err != nil {
		return "", replyError(err)
	}
	inReplyTo, refs, err := replyThread(h)
	if err != nil {
		return "", replyError(err)
	}
	fields["thread"], _ = json.Marshal(threadArgs{InReplyTo: inReplyTo, References: refs})
	fields["subject"], _ = json.Marshal(replySubject(subject)) // a string always marshals
	maps.Copy(details, replyDetails(h))
	return accountID, nil
}

// lookup reads the original's headers within ReplyLookupTimeout, even if
// the mailbox ignores its context.
func (t sendTool) lookup(ctx context.Context, ref string) (Headers, string, error) {
	ctx, cancel := context.WithTimeout(ctx, ReplyLookupTimeout)
	defer cancel()
	type found struct {
		h   Headers
		id  string
		err error
	}
	done := make(chan found, 1)
	go func() {
		h, id, err := t.in.Headers(ctx, ref)
		done <- found{h, id, err}
	}()
	select {
	case f := <-done:
		return f.h, f.id, f.err
	case <-ctx.Done():
		return Headers{}, "", fmt.Errorf("email: %w", ctx.Err())
	}
}

// replyError classifies a failed lookup: an original that cannot be found
// or replied to is the model's to fix, told by its sentinel only; a server
// that fails is a failure.
func replyError(err error) error {
	for _, e := range []error{ErrMessageNotFound, ErrCannotReply} {
		if errors.Is(err, e) {
			return fmt.Errorf("%s: %w: %w", ToolSend, command.ErrInvalidArgs, e)
		}
	}
	return toolError(ToolSend, "", err)
}

type sendArgs struct {
	Account   string      `json:"account"`
	To        []string    `json:"to"`
	Cc        []string    `json:"cc"`
	Bcc       []string    `json:"bcc"`
	Subject   string      `json:"subject"`
	Body      string      `json:"body"`
	InReplyTo string      `json:"inReplyTo"`
	Thread    *threadArgs `json:"thread"`
	// Attachments are the paths of the files, AttachmentFiles the files as
	// Prepare found them and the user approved them (ADR 0085).
	Attachments     []string         `json:"attachments"`
	AttachmentFiles []attachmentFile `json:"attachmentFiles"`
}

// threading is the approved threading of a reply, checked again: thread and
// inReplyTo go together, every id of a valid form. Nothing is read: what
// was approved is sent, even if the original is gone (ADR 0026).
func (in sendArgs) threading() (string, []string, error) {
	if (in.InReplyTo == "") != (in.Thread == nil) {
		return "", nil, fmt.Errorf("%w: thread and inReplyTo go together", ErrInvalidThread)
	}
	if in.Thread == nil {
		return "", nil, nil
	}
	ids := append([]string{in.Thread.InReplyTo}, in.Thread.References...)
	if len(in.Thread.References) > MaxReferences || len(validIDs(ids)) != len(ids) {
		return "", nil, fmt.Errorf("%w: an invalid message id", ErrInvalidThread)
	}
	return in.Thread.InReplyTo, in.Thread.References, nil
}

type sentJSON struct {
	Sent       bool `json:"sent"`
	Recipients int  `json:"recipients"`
	// MessageID is absent when the account's app does not tell it (ADR
	// 0029).
	MessageID string `json:"messageId,omitempty"`
	// SentCopy is the outcome of the copy to the Sent folder.
	SentCopy string `json:"sentCopy"`
	// SentCopyError says why the copy failed, in English, for the model.
	SentCopyError string `json:"sentCopyError,omitempty"`
	// Attachments are the files sent, by name and size (ADR 0085): never
	// their path nor their content.
	Attachments []sentAttachment `json:"attachments,omitempty"`
}

// sentAttachment is one file sent: its name and its size in bytes.
type sentAttachment struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// FactAttachments is the journal fact listing the attachments sent, as the
// result does, in compact JSON, HTML not escaped (ADR 0054).
const FactAttachments = "attachments"

// sentAttachments are the files of a draft as the result lists them.
func sentAttachments(files []OutgoingAttachment) []sentAttachment {
	if len(files) == 0 {
		return nil
	}
	out := make([]sentAttachment, 0, len(files))
	for _, f := range files {
		out = append(out, sentAttachment{Name: f.Name, Size: int64(len(f.Content))})
	}
	return out
}

// Outcomes of the copy to the Sent folder (sentJSON.SentCopy).
const (
	SentCopySaved   = "saved"
	SentCopySkipped = "skipped"
	SentCopyFailed  = "failed"
)

// WarningSentCopyFailed is journaled when a sent email's copy failed
// (ADR 0025).
const WarningSentCopyFailed = "email.sent_copy_failed"

// Run sends the approved email, once: it never retries.
func (t sendTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in sendArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolSend, command.ErrInvalidArgs)
	}
	inReplyTo, refs, err := in.threading()
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w: %w", ToolSend, command.ErrInvalidArgs, err)
	}
	// The account is resolved again from the settings.
	a, err := t.in.sendingAccount(in.Account)
	if err != nil {
		return command.Output{}, toolError(ToolSend, in.Account, err)
	}
	draft := Draft{
		From: Address{Email: a.smtp.Address},
		To:   addresses(in.To), Cc: addresses(in.Cc), Bcc: addresses(in.Bcc),
		Subject: in.Subject, Text: in.Body,
		InReplyTo: inReplyTo, References: refs,
	}
	n := len(draft.Recipients())
	if n == 0 {
		return command.Output{}, fmt.Errorf("%s: %w: %w", ToolSend, command.ErrInvalidArgs, ErrNoRecipient)
	}
	if !t.in.deps.available(a.kind) {
		return command.Output{}, toolError(ToolSend, in.Account, ErrAppUnavailable)
	}
	if len(in.Attachments) > 0 {
		// Read once, after the approval: the bytes approved, or nothing.
		if draft.Attachments, err = t.in.loadAttachments(ctx, in.Attachments, in.AttachmentFiles); err != nil {
			return command.Output{}, err
		}
	}
	open := t.in.deps.OpenSender[a.kind]
	if open == nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolSend, ErrInvalidAccount)
	}
	sender, err := open(a.smtp)
	if err != nil {
		return command.Output{}, toolError(ToolSend, in.Account, err)
	}
	sendCtx, cancel := sendContext(ctx)
	defer cancel()
	receipt, err := sender.Send(sendCtx, draft)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return command.Output{}, fmt.Errorf("%s: %w", ToolSend, ErrOutcomeUnknown)
		}
		return command.Output{}, toolError(ToolSend, in.Account, err)
	}
	res := sentJSON{
		Sent: true, Recipients: n, MessageID: receipt.MessageIDHeader, SentCopy: SentCopySkipped,
		Attachments: sentAttachments(draft.Attachments),
	}
	if !a.sent.byServer {
		res.SentCopy, res.SentCopyError = SentCopySaved, t.in.saveSentCopy(ctx, a, receipt.Copy)
		if res.SentCopyError != "" {
			res.SentCopy = SentCopyFailed
		}
	}
	out, err := output(ToolSend, res)
	if err != nil {
		return out, err
	}
	if res.SentCopy == SentCopyFailed {
		out.Warnings = []string{WarningSentCopyFailed}
	}
	if len(res.Attachments) > 0 {
		// Encoded as the result is, so the fact is its array byte for byte.
		fact, err := compactJSON(res.Attachments)
		if err != nil {
			return command.Output{}, fmt.Errorf("%s: %w", ToolSend, err)
		}
		out.Journal = map[string]string{FactAttachments: fact}
	}
	return out, nil
}

// sendMargin is how long before the tool's deadline the send gives up. The
// core answers a generic timeout as soon as its deadline passes; giving up
// earlier lets Run return ErrOutcomeUnknown first, so the model learns that
// the email may have been sent.
const sendMargin = 5 * time.Second

// sendContext bounds the send by the tool's deadline minus sendMargin, or
// minus half the time left when that is shorter than twice the margin.
func sendContext(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	margin := sendMargin
	if left := time.Until(deadline); left < 2*margin {
		margin = left / 2
	}
	return context.WithDeadline(ctx, deadline.Add(-margin))
}

// sendingAccount is the account named, or the only enabled one when none
// is named.
func (in *Inbox) sendingAccount(name string) (account, error) {
	all, err := in.accounts()
	if err != nil {
		return account{}, err
	}
	if name != "" {
		picked, err := pick(all, name)
		if err != nil {
			return account{}, err
		}
		return picked[0], nil
	}
	if len(all) > 1 {
		ids := make([]string, 0, len(all))
		for _, a := range all {
			ids = append(ids, a.id)
		}
		return account{}, fmt.Errorf("%w; the accounts are: %s", ErrAccountRequired, strings.Join(ids, ", "))
	}
	return all[0], nil
}

func addresses(emails []string) []Address {
	out := make([]Address, 0, len(emails))
	for _, e := range emails {
		out = append(out, Address{Email: e})
	}
	return out
}
