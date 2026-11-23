package acceptance_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/emersion/go-message/mail"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/email"
)

// Steps of replies (E10-10): email.send with inReplyTo, the id the listing
// gave for the original, on the world of the sending tool
// (email_send_steps_test.go) and of the Sent copy (email_sent_steps_test.go).
//
// The originals are real messages on the fake IMAP server, with their own
// Message-ID and References headers; the SMTP fixture shows the threading
// that actually left. The scripted model replies as a real one would: it
// takes the original's id from the latest listing it received. Deleting an
// original goes through the server itself (STORE \Deleted then EXPUNGE), as
// the user's other mail client would.

// replyState is what the scenario plans around a reply: what happens to the
// original, and how the user changes the approved arguments.
type replyState struct {
	beforeReply []func() error             // run just before the model's reply call
	atApproval  []func() error             // run when the user answers the approval
	revise      func(map[string]any) error // the user's change of the proposed arguments
}

func initEmailReply(sc *godog.ScenarioContext, world func() *emailToolsWorld) {
	// The originals.
	step(sc, `^the email account "([^"]+)" for "([^"]+)" holds the message "([^"]+)" from "([^"]+)", dated (\S+), with the headers:$`,
		func(id, username, subject, from, date string, table *godog.Table) error {
			return world().holdOriginal(id, username, subject, from, date, table)
		})
	step(sc, `^the message "([^"]+)" of the account "([^"]+)" is deleted from the server before the model replies$`, func(subject, id string) {
		w := world()
		w.reply.beforeReply = append(w.reply.beforeReply, func() error { return w.deleteMessage(id, subject) })
	})
	step(sc, `^the message "([^"]+)" of the account "([^"]+)" is deleted from the server while the user approves the reply$`, func(subject, id string) {
		w := world()
		w.reply.atApproval = append(w.reply.atApproval, func() error { return w.deleteMessage(id, subject) })
	})

	// What the user answers.
	step(sc, `^the user approves the reply after changing "([^"]+)" to "([^"]+)"$`, func(path, value string) {
		world().reply.revise = func(args map[string]any) error { return setPath(args, path, value) }
	})
	step(sc, `^the user approves the reply after removing "([^"]+)"$`, func(name string) {
		world().reply.revise = func(args map[string]any) error {
			if _, ok := args[name]; !ok {
				return fmt.Errorf("the proposed arguments have no %q to remove: %v", name, args)
			}
			delete(args, name)
			return nil
		}
	})

	// The approval window.
	step(sc, `^the approval for "([^"]+)" shows the subject "([^"]+)"$`, func(tool, subject string) error {
		req, err := world().onlyRequestFor(tool)
		if err != nil {
			return err
		}
		var args struct {
			Subject string `json:"subject"`
		}
		if err := json.Unmarshal(req.Args, &args); err != nil {
			return fmt.Errorf("the approval shows the arguments %s: %w", req.Args, err)
		}
		return sameValue("subject shown in the approval", args.Subject, subject)
	})
	step(sc, `^the approval for "([^"]+)" shows a reply to "([^"]+)", about "([^"]+)", sent (\S+)$`, func(tool, from, subject, date string) error {
		req, err := world().onlyRequestFor(tool)
		if err != nil {
			return err
		}
		return errors.Join(
			sameValue("original sender shown in the approval", req.Details[email.DetailReplyFrom], from),
			sameValue("original subject shown in the approval", req.Details[email.DetailReplySubject], subject),
			sameValue("original date shown in the approval", req.Details[email.DetailReplyDate], date),
		)
	})

	// Outcomes.
	step(sc, `^the call to "([^"]+)" is refused as invalid because the original message is not found$`, func(tool string) error {
		w := world()
		if err := w.expectStatus(tool, command.StatusInvalidArgs); err != nil {
			return err
		}
		content, err := w.result(tool)
		if err != nil {
			return err
		}
		if !strings.Contains(content, email.ErrMessageNotFound.Error()) {
			return fmt.Errorf("the model is told %q, expected it to say %q", content, email.ErrMessageNotFound.Error())
		}
		return nil
	})

	// What the model is offered.
	step(sc, `^the model was told, in the arguments of "([^"]+)", never to set "([^"]+)"$`, func(tool, name string) error {
		return world().expectReserved(tool, name)
	})

	// The Sent copy.
	step(sc, `^the copy saved in "([^"]+)" has the headers:$`, func(name string, table *godog.Table) error {
		w := world()
		saved, err := w.savedCopy()
		if err != nil {
			return err
		}
		if err := sameValue("mailbox the copy was stored in", saved.mailbox, name); err != nil {
			return err
		}
		r, err := mail.CreateReader(bytes.NewReader(saved.data))
		if err != nil {
			return fmt.Errorf("the saved copy is not a message: %w", err)
		}
		return expectMessageHeaders("saved copy", &r.Header, table)
	})
}

// The originals.

// holdOriginal stores one message on the account's server — configuring the
// account first when the scenario has not — with its own threading headers.
func (w *emailToolsWorld) holdOriginal(id, username, subject, from, date string, table *godog.Table) error {
	acc, err := w.account(id)
	if err != nil {
		if acc, err = w.addAccount(id, username); err != nil {
			return err
		}
	}
	if acc.username != username {
		return fmt.Errorf("the account %q is for %q, not %q", id, acc.username, username)
	}
	at, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return fmt.Errorf("date %q: %w", date, err)
	}
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\nTo: Alice <%s>\nSubject: %s\nDate: %s\n", from, username, subject, at.Format(time.RFC1123Z))
	for _, r := range rows {
		ids, err := expandIDs(r["value"])
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s: %s\n", r["header"], strings.Join(ids, "\n "))
	}
	b.WriteString("MIME-Version: 1.0\nContent-Type: text/plain; charset=utf-8\n\nHello Alice.\n")
	acc.unseen++
	return appendTo(acc.user, []byte(b.String()), false, at)
}

// idRangeRe is "<r{1..20}@thread.test>": the ids <r1@thread.test> to
// <r20@thread.test>.
var idRangeRe = regexp.MustCompile(`^<([^<>{}]*)\{(\d+)\.\.(\d+)\}([^<>{}]*)>$`)

// expandIDs reads a list of message ids separated by spaces, each range
// standing for the ids it spans, in order.
func expandIDs(value string) ([]string, error) {
	var out []string
	for _, f := range strings.Fields(value) {
		m := idRangeRe.FindStringSubmatch(f)
		if m == nil {
			out = append(out, f)
			continue
		}
		from, errFrom := strconv.Atoi(m[2])
		to, errTo := strconv.Atoi(m[3])
		if errFrom != nil || errTo != nil || from > to {
			return nil, fmt.Errorf("id range %q", f)
		}
		for i := from; i <= to; i++ {
			out = append(out, fmt.Sprintf("<%s%d%s>", m[1], i, m[4]))
		}
	}
	return out, nil
}

// deleteMessage deletes the account's message with this subject on the
// server, as another mail client would: flagged \Deleted, then expunged.
func (w *emailToolsWorld) deleteMessage(id, subject string) error {
	acc, err := w.account(id)
	if err != nil {
		return err
	}
	if acc.user == nil {
		return fmt.Errorf("the account %q has no IMAP server", id)
	}
	sess := imapmemserver.NewUserSession(acc.user)
	defer func() { _ = sess.Close() }()
	if _, err := sess.Select(emailInbox, nil); err != nil {
		return fmt.Errorf("select %s of %s: %w", emailInbox, id, err)
	}
	found, err := sess.Search(imapserver.NumKindUID, &imap.SearchCriteria{
		Header: []imap.SearchCriteriaHeaderField{{Key: "Subject", Value: subject}},
	}, &imap.SearchOptions{})
	if err != nil {
		return fmt.Errorf("search %q: %w", subject, err)
	}
	uids := found.AllUIDs()
	if len(uids) == 0 {
		return fmt.Errorf("no message %q in the account %q to delete", subject, id)
	}
	set := imap.UIDSetNum(uids...)
	flags := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}
	if err := sess.Store(nil, set, flags, nil); err != nil {
		return fmt.Errorf("flag %q deleted: %w", subject, err)
	}
	if err := sess.Expunge(nil, &set); err != nil {
		return fmt.Errorf("expunge %q: %w", subject, err)
	}
	return nil
}

// The approval.

// answerReply runs what the scenario planned at the approval, then applies
// the user's change of the proposed arguments, if any, as edited ones.
func (w *emailToolsWorld) answerReply(args json.RawMessage) (json.RawMessage, error) {
	for _, f := range w.reply.atApproval {
		if err := f(); err != nil {
			return nil, err
		}
	}
	if w.reply.revise == nil {
		return nil, nil
	}
	var v map[string]any
	if err := json.Unmarshal(args, &v); err != nil {
		return nil, fmt.Errorf("proposed arguments %s: %w", args, err)
	}
	if err := w.reply.revise(v); err != nil {
		return nil, err
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("re-encode %v: %w", v, err)
	}
	return out, nil
}

// setPath sets a string at a dotted path of the arguments ("thread.inReplyTo"),
// which must already exist: the user changes what was proposed.
func setPath(args map[string]any, path, value string) error {
	keys := strings.Split(path, ".")
	at := args
	for _, k := range keys[:len(keys)-1] {
		next, ok := at[k].(map[string]any)
		if !ok {
			return fmt.Errorf("the proposed arguments have no object %q in %q: %v", k, path, args)
		}
		at = next
	}
	last := keys[len(keys)-1]
	if _, ok := at[last]; !ok {
		return fmt.Errorf("the proposed arguments have no %q: %v", path, args)
	}
	at[last] = value
	return nil
}

// Checks.

// expectMessageHeaders checks a message's headers. Addresses are compared as
// "Name <address>"; In-Reply-To and References as their ids, in order,
// whatever their folding; a value may hold id ranges (expandIDs).
func expectMessageHeaders(what string, h *mail.Header, table *godog.Table) error {
	rows, err := tableRows(table)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range rows {
		name, want := r["header"], r["value"]
		var got string
		switch name {
		case "From", "To", "Cc":
			list, err := h.AddressList(name)
			if err != nil {
				errs = append(errs, fmt.Errorf("the %s header %q of the %s: %w", name, h.Get(name), what, err))
				continue
			}
			addrs := make([]string, 0, len(list))
			for _, a := range list {
				addrs = append(addrs, formatAddress(email.Address{Name: a.Name, Email: a.Address}))
			}
			got = strings.Join(addrs, ", ")
		case "Subject":
			if got, err = h.Subject(); err != nil {
				errs = append(errs, fmt.Errorf("the Subject header %q of the %s: %w", h.Get(name), what, err))
				continue
			}
		case "In-Reply-To", "References":
			ids, err := h.MsgIDList(name)
			if err != nil {
				errs = append(errs, fmt.Errorf("the %s header %q of the %s: %w", name, h.Get(name), what, err))
				continue
			}
			bracketed := make([]string, 0, len(ids))
			for _, id := range ids {
				bracketed = append(bracketed, "<"+id+">")
			}
			got = strings.Join(bracketed, " ")
			expanded, err := expandIDs(want)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			want = strings.Join(expanded, " ")
		default:
			got = h.Get(name)
		}
		errs = append(errs, sameValue(name+" header of the "+what, got, want))
	}
	return errors.Join(errs...)
}

// expectReserved checks the tool offered to the model declares the argument
// and tells it never to set it: the assistant fills it in.
func (w *emailToolsWorld) expectReserved(tool, name string) error {
	if err := w.exchanged(); err != nil {
		return err
	}
	reqs := w.model.Requests()
	if len(reqs) == 0 {
		return errors.New("the model received no request")
	}
	for _, t := range reqs[0].Tools {
		if t.Name != tool {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Description string `json:"description"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
			return fmt.Errorf("the schema of %s: %w", tool, err)
		}
		prop, ok := schema.Properties[name]
		if !ok {
			return fmt.Errorf("the model is offered %s without the argument %q", tool, name)
		}
		if !strings.Contains(prop.Description, "never set it") {
			return fmt.Errorf("the model is told of %q: %q, not to never set it", name, prop.Description)
		}
		return nil
	}
	return fmt.Errorf("the model is not offered %s", tool)
}
