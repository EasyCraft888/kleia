package acceptance_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/cucumber/godog"
	"github.com/emersion/go-message/mail"
)

// Steps of the attachments in the email approval (E46-3), on the world of
// the email tools (email_tools_steps_test.go) and the allowed folder of the
// E46-1 steps (email_send_attachments_steps_test.go).
//
// The user removes an attachment the way the approval window does: the
// edited arguments lose the path from attachments, attachmentFiles is sent
// back as Kleia prepared it (a fixed argument, ADR 0023). The checks read
// the approval's details, what the SMTP server received, the result told
// to the model and the journal entry.

// detailAttachmentsLimit is the approval detail holding the account's limit
// on attachments, in encoded bytes (E46-3).
const detailAttachmentsLimit = "attachmentsLimit"

// factAttachments is the journal fact listing the attachments sent.
const factAttachments = "attachments"

// sentAttachment is one attachment sent, as the result and the journal
// list it: its file name and its size in bytes.
type sentAttachment struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func initEmailSendAttachmentsReview(sc *godog.ScenarioContext, world func() *emailToolsWorld) {
	// What the user answers.
	step(sc, `^the user approves the email after removing the attachment "([^"]+)"$`, func(path string) {
		world().reply.revise = func(args map[string]any) error { return removeAttachment(args, path) }
	})

	// The approval.
	step(sc, `^the approval for "([^"]+)" gives the attachments limit (\d+)$`, func(tool, limit string) error {
		req, err := world().onlyRequestFor(tool)
		if err != nil {
			return err
		}
		got, ok := req.Details[detailAttachmentsLimit]
		if !ok {
			return fmt.Errorf("the approval for %s has no detail %q, only %v", tool, detailAttachmentsLimit, req.Details)
		}
		return sameValue("attachments limit shown in the approval", got, limit)
	})

	// What left.
	step(sc, `^the sent message attaches only the files (.+)$`, func(list string) error {
		names, err := world().attachedNames()
		if err != nil {
			return err
		}
		if want := quotedList(list); !slices.Equal(names, want) {
			return fmt.Errorf("the sent message attaches %q, expected only %q", names, want)
		}
		return nil
	})

	// The result and the journal.
	step(sc, `^the model is told the email was sent with the attachments:$`, func(table *godog.Table) error {
		want, err := attachmentsTable(table)
		if err != nil {
			return err
		}
		got, present, err := world().resultAttachments()
		if err != nil {
			return err
		}
		if !present || !slices.Equal(got, want) {
			return fmt.Errorf("the model is told the attachments %+v, expected %+v", got, want)
		}
		return nil
	})
	step(sc, `^the journal entry of "([^"]+)" lists the attachments sent:$`, func(tool string, table *godog.Table) error {
		want, err := attachmentsTable(table)
		if err != nil {
			return err
		}
		e, err := world().journalEntry(tool)
		if err != nil {
			return err
		}
		raw, ok := e.Facts[factAttachments]
		if !ok {
			return fmt.Errorf("the journal entry of %s has no fact %q, only %v", tool, factAttachments, e.Facts)
		}
		compact, err := json.Marshal(want)
		if err != nil {
			return fmt.Errorf("encode %+v: %w", want, err)
		}
		return sameValue("journal fact "+factAttachments, raw, string(compact))
	})
}

// removeAttachment drops a path from the proposed attachments, the way the
// approval window does: attachmentFiles stays as prepared.
func removeAttachment(args map[string]any, path string) error {
	list, ok := args["attachments"].([]any)
	if !ok {
		return fmt.Errorf("the proposed arguments have no attachments: %v", args)
	}
	kept := make([]any, 0, len(list))
	for _, p := range list {
		if p != path {
			kept = append(kept, p)
		}
	}
	if len(kept) == len(list) {
		return fmt.Errorf("the proposed attachments %q have no %q to remove", list, path)
	}
	args["attachments"] = kept
	return nil
}

// attachmentsTable reads a table of attachments (name, size).
func attachmentsTable(table *godog.Table) ([]sentAttachment, error) {
	rows, err := tableRows(table)
	if err != nil {
		return nil, err
	}
	out := make([]sentAttachment, 0, len(rows))
	for _, r := range rows {
		size, err := strconv.ParseInt(r["size"], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("size %q: %w", r["size"], err)
		}
		out = append(out, sentAttachment{Name: r["name"], Size: size})
	}
	return out, nil
}

// attachedNames are the file names of the sent message's attachments, in
// order; none for a message that is not multipart.
func (w *emailToolsWorld) attachedNames() ([]string, error) {
	msg, err := w.sentMessage()
	if err != nil {
		return nil, err
	}
	var names []string
	for {
		part, err := msg.NextPart()
		if errors.Is(err, io.EOF) {
			return names, nil
		}
		if err != nil {
			return nil, fmt.Errorf("the sent message's parts: %w", err)
		}
		h, ok := part.Header.(*mail.AttachmentHeader)
		if !ok {
			continue
		}
		name, err := h.Filename()
		if err != nil {
			return nil, fmt.Errorf("the file name of an attachment %q: %w", h.Get("Content-Disposition"), err)
		}
		names = append(names, name)
	}
}

// resultAttachments reads the attachments field of email.send's result,
// and whether the result has one.
func (w *emailToolsWorld) resultAttachments() ([]sentAttachment, bool, error) {
	content, err := w.result("email.send")
	if err != nil {
		return nil, false, err
	}
	var res struct {
		Sent        bool             `json:"sent"`
		Attachments *json.RawMessage `json:"attachments"`
	}
	// The result is the JSON object, then the note on the user's edits.
	if err := json.NewDecoder(strings.NewReader(content)).Decode(&res); err != nil {
		return nil, false, fmt.Errorf("the model is told %q: %w", content, err)
	}
	if !res.Sent {
		return nil, false, fmt.Errorf("the model is told %q, expected the email sent", content)
	}
	if res.Attachments == nil {
		return nil, false, nil
	}
	var got []sentAttachment
	if err := json.Unmarshal(*res.Attachments, &got); err != nil {
		return nil, true, fmt.Errorf("the attachments the model is told %s: %w", *res.Attachments, err)
	}
	return got, true, nil
}
