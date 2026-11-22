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

// ToolSend is the name of the sending tool.
const ToolSend = "email.send"

// ViewDraft is the dedicated approval view of email.send: the editable draft.
const ViewDraft ports.ViewType = "email"

// DetailFrom is the approval detail holding the sender address.
const DetailFrom = "from"

// Errors of sending.
var (
	// ErrAccountRequired: several accounts are enabled and the call names
	// none; there is no default sending account.
	ErrAccountRequired = errors.New("email: name the account to send from")
	// ErrNoRecipient: the email has no recipient at all.
	ErrNoRecipient = errors.New("email: the email has no recipient")
)

const sendSchema = `{
  "type": "object",
  "required": ["to", "subject", "body"],
  "properties": {
    "account": {"type": "string", "pattern": "^[a-z0-9_]{1,32}$", "description": "The account to send from; required when the user has several accounts."},
    "to": {"type": "array", "items": {"type": "string", "format": "email"}, "description": "The recipients' addresses."},
    "cc": {"type": "array", "items": {"type": "string", "format": "email"}, "description": "Addresses in copy."},
    "bcc": {"type": "array", "items": {"type": "string", "format": "email"}, "description": "Addresses in blind copy: they never appear in the email."},
    "subject": {"type": "string", "pattern": "^[^\\r\\n]*$", "description": "The subject, on one line."},
    "body": {"type": "string", "description": "The plain-text body."}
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
			`The result is {"sent": true, "recipients": n, "messageId": "<...>", "sentCopy": "saved"|"skipped"|"failed", "sentCopyError": "..."}: ` +
			"sentCopy tells whether the user's copy was saved in the account's Sent folder (skipped: the account's server keeps it itself); " +
			"when it failed, sentCopyError says why, and the email was still sent: never send it again for that. " +
			"If the call times out, the outcome is unknown: the email may have been sent; never send it again without asking the user.",
		InputSchema: json.RawMessage(sendSchema),
		View:        ViewDraft,
		OnceOnly:    true,
		// The user edits the draft, not the account it leaves from (ADR 0016).
		Fixed: []string{"account"},
	}
}

// Effects: sending acts on the world; the result is the tool's own.
func (sendTool) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

// Prepare fills in the account before the approval, so the user sees the
// real sender: the only enabled account when the call names none, and its
// address as the DetailFrom detail. It reads the settings only.
func (t sendTool) Prepare(_ context.Context, args json.RawMessage) (command.Prepared, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(args, &fields); err != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolSend, command.ErrInvalidArgs)
	}
	var name string
	if raw, ok := fields["account"]; ok {
		if err := json.Unmarshal(raw, &name); err != nil {
			return command.Prepared{}, fmt.Errorf("%s: %w: account", ToolSend, command.ErrInvalidArgs)
		}
	}
	a, err := t.in.sendingAccount(name)
	if err != nil {
		return command.Prepared{}, toolError(ToolSend, err)
	}
	details := map[string]string{DetailFrom: a.smtp.Address}
	if name == a.id {
		return command.Prepared{Details: details}, nil
	}
	fields["account"], _ = json.Marshal(a.id) // a string always marshals
	out, err := json.Marshal(fields)
	if err != nil {
		return command.Prepared{}, fmt.Errorf("%s: %w", ToolSend, err)
	}
	return command.Prepared{Args: out, Details: details}, nil
}

type sendArgs struct {
	Account string   `json:"account"`
	To      []string `json:"to"`
	Cc      []string `json:"cc"`
	Bcc     []string `json:"bcc"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
}

type sentJSON struct {
	Sent       bool   `json:"sent"`
	Recipients int    `json:"recipients"`
	MessageID  string `json:"messageId"`
	// SentCopy is the outcome of the copy to the Sent folder.
	SentCopy string `json:"sentCopy"`
	// SentCopyError says why the copy failed, in English, for the model.
	SentCopyError string `json:"sentCopyError,omitempty"`
}

// Outcomes of the copy to the Sent folder (sentJSON.SentCopy).
const (
	SentCopySaved   = "saved"
	SentCopySkipped = "skipped"
	SentCopyFailed  = "failed"
)

// WarningSentCopyFailed is journaled when a sent email's copy failed
// (ADR 0018).
const WarningSentCopyFailed = "email.sent_copy_failed"

// Run sends the approved email, once: it never retries.
func (t sendTool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in sendArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolSend, command.ErrInvalidArgs)
	}
	// The account may have been edited by the user: it is resolved again.
	a, err := t.in.sendingAccount(in.Account)
	if err != nil {
		return command.Output{}, toolError(ToolSend, err)
	}
	draft := Draft{
		From: Address{Email: a.smtp.Address},
		To:   addresses(in.To), Cc: addresses(in.Cc), Bcc: addresses(in.Bcc),
		Subject: in.Subject, Text: in.Body,
	}
	n := len(draft.Recipients())
	if n == 0 {
		return command.Output{}, fmt.Errorf("%s: %w: %w", ToolSend, command.ErrInvalidArgs, ErrNoRecipient)
	}
	open := t.in.deps.OpenSender[a.kind]
	if open == nil {
		return command.Output{}, fmt.Errorf("%s: %w", ToolSend, ErrInvalidAccount)
	}
	sender, err := open(a.smtp)
	if err != nil {
		return command.Output{}, toolError(ToolSend, err)
	}
	sendCtx, cancel := sendContext(ctx)
	defer cancel()
	receipt, err := sender.Send(sendCtx, draft)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return command.Output{}, fmt.Errorf("%s: %w", ToolSend, ErrOutcomeUnknown)
		}
		return command.Output{}, toolError(ToolSend, err)
	}
	res := sentJSON{Sent: true, Recipients: n, MessageID: receipt.MessageIDHeader, SentCopy: SentCopySkipped}
	if !a.sent.byServer {
		res.SentCopy, res.SentCopyError = SentCopySaved, t.in.saveSentCopy(ctx, a, receipt.Copy)
		if res.SentCopyError != "" {
			res.SentCopy = SentCopyFailed
		}
	}
	out, err := output(ToolSend, res)
	if res.SentCopy == SentCopyFailed {
		out.Warnings = []string{WarningSentCopyFailed}
	}
	return out, err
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
