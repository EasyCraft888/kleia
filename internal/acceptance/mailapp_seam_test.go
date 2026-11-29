package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/mailapp"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// E10-9 seam: the only place the steps reach what E10-9 creates — the
// mailapp package (the automation bridge, the Apple Mail adapter and its
// connect step) and the email module's Available hook. Before they exist,
// withMailApp returns errMailAppNotWired and the Apple Mail scenarios fail
// on it; the implementation replaces the bodies below, and only them, with
// the wiring of cmd/assistant on the fake:
//
//	bridge: a mailapp.Bridge over rig.mail, in place of mailapp.OSAScript{}.
//	  Its Run(ctx, s, in, out) marshals in to JSON, records it with
//	  rig.mail.Record(string(s), in), decodes it as the script s reads its
//	  argument, calls the operation of appleMailFake that the script is
//	  (appleAccounts → Accounts, appleList → Inbox, appleGet and
//	  appleHeaders → Message and Source, appleSearch → Search, appleSend →
//	  Send, or Reply when it names an original), and encodes its answer
//	  into out as the script prints it. The fake's errors are the app's:
//	  errAppleDenied → mailapp.ErrAutomationDenied (OSA -1743),
//	  errAppleUnavailable → mailapp.ErrAppUnavailable, errAppleAccountGone
//	  → mailapp.ErrAppAccountMissing, errAppleNotFound → not found (the
//	  adapter turns it into email.ErrMessageNotFound, or ErrSendRefused for
//	  a reply). Any other script name fails the run.
//	d.Open[email.KindAppleMail], d.OpenSender[email.KindAppleMail]:
//	  mailapp.New(acc, bridge, email.KindAppleMail) (or its sender);
//	d.Connect[email.KindAppleMail]: the mailapp connect step on the bridge;
//	d.Available[email.KindAppleMail]: rig.installed, in place of
//	  mailapp.Detect()[email.KindAppleMail] — it never runs a script.
//	accountsCatalog.KindAvailable: the Available hook of the world's deps,
//	  as cmd/assistant's ModuleCatalog gives it.
//
// E46-2: the sender of either app is given the application's outgoing
// folder and the email sender's clock, as cmd/assistant gives it its
// outgoing folder (appdirs.Dirs.Outgoing):
//
//	mailapp.NewSender(acc, bridge, kind, mailapp.WithStaging(rig.staging), <the clock option: rig.now>)
//
// in d.OpenSender[kind] (the connection test may keep the bare sender).
// The bridge gives the send script its "attachments" (absolute paths of
// the staged copies) to the fake app, which reads them as the script does
// (appleMailFake.Attach). Until then the sender refuses attachments, and
// the @E46-2 mail-app scenarios fail on their checks.
//
// Nothing else in the steps names the mailapp package.

// errMailAppNotWired is the failure of every Apple Mail scenario until
// E10-9 wires the seam.
var errMailAppNotWired = errors.New("E10-9: the apple_mail account kind is not wired in internal/acceptance/mailapp_seam_test.go")

// appleMailKind is the account kind of Apple Mail (email.KindAppleMail once
// it exists).
const appleMailKind = "apple_mail"

// mailAppRig is the mail app as the scenario fakes it (Apple Mail, or
// classic Outlook from E10-12), and what Kleia is given to reach it.
type mailAppRig struct {
	mail *appleMailFake
	// kind is the account kind of the app the scenario installed.
	kind string
	// installed is the detection of cmd/assistant: whether the app is on
	// this computer. It reads the fake's state, never runs a script.
	installed func() bool
	// staging is the application's outgoing folder, where the sender
	// stages the copies of the attachments (E46-2); now is the email
	// sender's clock, by which a send folder is old enough to be swept.
	staging string
	now     func() time.Time
}

// withMailApp adds the kind of the scenario's mail app to the email
// module's dependencies, wired as cmd/assistant wires it, on the fake; the
// other mail-app kind is not available on this computer.
func withMailApp(d email.Deps, rig mailAppRig) (email.Deps, error) {
	if rig.mail == nil || rig.installed == nil || rig.kind == "" {
		return d, errors.New("the mail app rig is incomplete")
	}
	kind := rig.kind
	bridge := fakeBridge{mail: rig.mail, kind: kind}
	d.Open = maps.Clone(d.Open)
	d.OpenSender = maps.Clone(d.OpenSender)
	d.Connect = maps.Clone(d.Connect)
	d.Check = maps.Clone(d.Check)
	d.Available = maps.Clone(d.Available)
	if d.Open == nil {
		d.Open = map[string]func(email.Account) (email.Mailbox, error){}
	}
	if d.OpenSender == nil {
		d.OpenSender = map[string]func(email.Account) (email.Sender, error){}
	}
	if d.Connect == nil {
		d.Connect = map[string]email.ConnectFunc{}
	}
	if d.Check == nil {
		d.Check = map[string]email.CheckFunc{}
	}
	if d.Available == nil {
		d.Available = map[string]func() bool{}
	}
	d.Open[kind] = func(acc email.Account) (email.Mailbox, error) {
		return mailapp.New(acc, bridge, kind)
	}
	d.OpenSender[kind] = func(acc email.Account) (email.Sender, error) {
		return mailapp.NewSender(acc, bridge, kind, mailapp.WithStaging(rig.staging), mailapp.WithClock(rig.now))
	}
	d.Connect[kind] = mailapp.Connect(bridge, kind)
	d.Check[kind] = func(ctx context.Context, side string, acc email.Account, _ ports.Secrets) error {
		if side == module.SideRead {
			mb, err := mailapp.New(acc, bridge, kind)
			if err != nil {
				return err
			}
			return mb.Check(ctx)
		}
		s, err := mailapp.NewSender(acc, bridge, kind)
		if err != nil {
			return err
		}
		return s.Check(ctx)
	}
	for _, k := range mailApps {
		d.Available[k] = func() bool { return k == kind && rig.installed() }
	}
	return d, nil
}

// KindAvailable is the catalogue's availability of a module's account
// kinds: whether the settings offer a kind for a new account, from the
// Available hook of the world's deps, as cmd/assistant's ModuleCatalog
// gives it.
func (c accountsCatalog) KindAvailable(moduleID string) func(kind string) bool {
	if moduleID != email.ID {
		return nil
	}
	d, err := c.w.deps()
	if err != nil {
		return func(string) bool { return true }
	}
	return email.KindAvailable(d)
}

// fakeBridge is the automation bridge on the fake mail app: each script
// is the fake's operation it stands for, its argument read and its answer
// printed as the embedded script does. It runs the scripts of its kind
// only: classic Outlook's (outlookScripts) stand for the same operations
// as Apple Mail's, on the same JSON contract.
type fakeBridge struct {
	mail *appleMailFake
	kind string
}

// inboxName is the name the fake gives every account's inbox.
const inboxName = "INBOX"

// bridgeIn is the argument of the scripts, every field of any of them.
type bridgeIn struct {
	Account string   `json:"account"`
	Mailbox string   `json:"mailbox"`
	ID      string   `json:"id"`
	Limit   int      `json:"limit"`
	Window  int      `json:"window"`
	Text    string   `json:"text"`
	From    string   `json:"from"`
	Since   string   `json:"since"`
	Before  string   `json:"before"`
	Unread  bool     `json:"unread"`
	To      []string `json:"to"`
	Cc      []string `json:"cc"`
	Bcc     []string `json:"bcc"`
	Subject string   `json:"subject"`
	ReplyTo string   `json:"replyTo"`
	// Attachments are the absolute paths of the files to attach (E46-2).
	Attachments []string `json:"attachments"`
}

func (b fakeBridge) Run(_ context.Context, s mailapp.Script, in any, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if err := b.mail.Record(string(s), raw); err != nil {
		return err
	}
	var args bridgeIn
	var body struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return err
	}
	if args.Mailbox != "" && !strings.EqualFold(args.Mailbox, inboxName) {
		return mailapp.ErrMailboxMissing
	}
	op, err := b.op(s)
	if err != nil {
		return err
	}
	data, err := b.answer(op, args, body.Text)
	if err != nil {
		return appleError(err)
	}
	printed, err := json.Marshal(map[string]any{"ok": true, "data": data})
	if err != nil {
		return err
	}
	return mailapp.Decode(printed, out)
}

// op is the Apple Mail script the script s of the bridge's kind stands
// for; a script of the other app fails the run.
func (b fakeBridge) op(s mailapp.Script) (mailapp.Script, error) {
	op, outlook := outlookScripts[s]
	switch {
	case b.kind == outlookClassicKind && outlook:
		return op, nil
	case b.kind == appleMailKind && !outlook:
		return s, nil
	}
	return "", fmt.Errorf("%w: the %s app was asked to run the script %q", errMailAppNotWired, b.kind, s)
}

// answer is what the script s prints as data, from the fake's operation.
func (b fakeBridge) answer(s mailapp.Script, in bridgeIn, text string) (any, error) {
	switch s { //nolint:exhaustive // s is an Apple Mail operation: op maps classic Outlook's scripts onto them
	case mailapp.AppleAccounts:
		all, err := b.mail.Accounts()
		out := make([]map[string]any, 0, len(all))
		for _, a := range all {
			out = append(out, map[string]any{"id": a.ID, "name": a.Name, "addresses": a.Addresses})
		}
		return map[string]any{"accounts": out}, err
	case mailapp.AppleList:
		msgs, err := b.mail.Inbox(in.Account)
		if len(msgs) > in.Limit {
			msgs = msgs[:in.Limit]
		}
		return map[string]any{"messages": bridgeSummaries(msgs)}, err
	case mailapp.AppleSearch:
		return b.search(in)
	case mailapp.AppleGet, mailapp.AppleHeaders:
		return b.message(s, in)
	case mailapp.AppleSend:
		if len(in.Attachments) > 0 {
			if err := b.mail.Attach(in.Attachments); err != nil {
				return nil, err
			}
		}
		out := appleOutgoing{to: in.To, cc: in.Cc, bcc: in.Bcc, subject: in.Subject, text: text}
		if in.ReplyTo == "" {
			return map[string]any{}, b.mail.Send(in.Account, out)
		}
		// The script replies with Mail's own reply, openingWindow false.
		out.replyTo, out.openingWindow = in.ReplyTo, false
		return map[string]any{}, b.mail.Reply(in.Account, out)
	}
	return nil, fmt.Errorf("%w: the fake bridge runs no script %q", errMailAppNotWired, s)
}

func (b fakeBridge) search(in bridgeIn) (any, error) {
	q := appleSearch{text: in.Text, from: in.From, unread: in.Unread}
	for _, bound := range []struct {
		s string
		t *time.Time
	}{{in.Since, &q.since}, {in.Before, &q.before}} {
		if bound.s == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, bound.s)
		if err != nil {
			return nil, mailapp.ErrInvalidArgument
		}
		*bound.t = t
	}
	found, err := b.mail.Search(in.Account, q)
	if err != nil {
		return nil, err
	}
	all, err := b.mail.Inbox(in.Account)
	if len(found) > in.Limit {
		found = found[:in.Limit]
	}
	return map[string]any{"messages": bridgeSummaries(found), "total": len(all)}, err
}

func (b fakeBridge) message(s mailapp.Script, in bridgeIn) (any, error) {
	id, err := strconv.Atoi(in.ID)
	if err != nil {
		return nil, mailapp.ErrInvalidArgument
	}
	msg, err := b.mail.Message(in.Account, id)
	if err != nil {
		return nil, err
	}
	source := string(msg.Source())
	if s == mailapp.AppleHeaders {
		head, _, _ := strings.Cut(source, "\n\n")
		return map[string]any{
			"from": msg.from, "subject": msg.subject, "date": msg.date.Format(time.RFC3339),
			"messageId": strings.Trim(msg.messageID, "<>"), "headers": head,
		}, nil
	}
	return map[string]any{
		"id": in.ID, "from": msg.from, "to": []map[string]string{{"name": "Alice", "address": "alice@example.test"}},
		"cc": []map[string]string{}, "subject": msg.subject, "date": msg.date.Format(time.RFC3339),
		"read": msg.read, "text": msg.text, "source": source, "sourceTruncated": false,
		"attachments": []map[string]any{},
	}, nil
}

func bridgeSummaries(msgs []appleMessage) []map[string]any {
	out := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, map[string]any{
			"id": strconv.Itoa(m.id), "mailbox": inboxName, "from": m.from, "subject": m.subject,
			"date": m.date.Format(time.RFC3339), "read": m.read, "attachments": false,
		})
	}
	return out
}

// appleError is the bridge's error of an error of the fake app.
func appleError(err error) error {
	switch {
	case errors.Is(err, errAppleDenied):
		return mailapp.ErrAutomationDenied
	case errors.Is(err, errAppleUnavailable):
		return mailapp.ErrAppUnavailable
	case errors.Is(err, errAppleAccountGone):
		return mailapp.ErrAppAccountMissing
	case errors.Is(err, errAppleNotFound):
		return mailapp.ErrNotFound
	case errors.Is(err, errAppleInvalid):
		return mailapp.ErrInvalidArgument
	}
	return err
}
