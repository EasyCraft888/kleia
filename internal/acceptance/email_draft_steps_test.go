package acceptance_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the editable draft (E10-5): the user edits email.send's arguments
// in the approval window, on the world of the sending tool
// (email_send_steps_test.go). The approver double answers with the edited
// arguments; the SMTP server shows what actually left, and the scripted
// model's requests show what it was told.

// editedNotice opens the note the core appends to the result of a call whose
// arguments the user edited (ADR 0023), followed by the executed arguments.
const editedNotice = "\n\nNote: the user edited the arguments before approving; the tool ran with: "

func initEmailDraft(sc *godog.ScenarioContext, world func() *emailToolsWorld) {
	// What the user answers.
	step(sc, `^the user approves the email after editing it to (\{.*\})$`, func(args string) error {
		if !json.Valid([]byte(args)) {
			return fmt.Errorf("invalid JSON arguments %s", args)
		}
		world().decision = ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce, EditedArgs: json.RawMessage(args)}
		return nil
	})
	step(sc, `^the user approves the email, sending back the proposed arguments unchanged$`, func() {
		world().unchanged = true
	})

	// The approval window.
	step(sc, `^the approval for "([^"]+)" opens the email draft view$`, func(tool string) error {
		req, err := world().onlyRequestFor(tool)
		if err != nil {
			return err
		}
		return sameValue("view of the approval", string(req.View), string(email.ViewDraft))
	})
	step(sc, `^the approval for "([^"]+)" shows the sender address "([^"]+)"$`, func(tool, address string) error {
		req, err := world().onlyRequestFor(tool)
		if err != nil {
			return err
		}
		return sameValue("sender shown in the approval", req.Details[email.DetailFrom], address)
	})

	// Outcomes.
	step(sc, `^the call to "([^"]+)" is refused as invalid, naming the (?:argument|problem) "([^"]+)"$`, func(tool, name string) error {
		w := world()
		if err := w.expectStatus(tool, command.StatusInvalidArgs); err != nil {
			return err
		}
		content, err := w.result(tool)
		if err != nil {
			return err
		}
		// The name as a word: "to" in the path /to/1, not inside "tool".
		if !regexp.MustCompile(`(^|[^a-z])` + regexp.QuoteMeta(name) + `([^a-z]|$)`).MatchString(content) {
			return fmt.Errorf("the refusal does not name %q: %q", name, content)
		}
		return nil
	})
	step(sc, `^the model is next told the user edited the arguments, the email having been sent with (\{.*\})$`, func(args string) error {
		return world().expectEditedNotice(args)
	})
	step(sc, `^the model is next told the email was sent, with no note of an edit$`, func() error {
		content, err := world().toldAfter(email.ToolSend)
		if err != nil {
			return err
		}
		if strings.Contains(content, "Note:") {
			return fmt.Errorf("the model is told of an edit: %q", content)
		}
		var res sentJSONResult
		if err := json.Unmarshal([]byte(content), &res); err != nil || !res.Sent {
			return fmt.Errorf("the model is told %q, expected only the sending result", content)
		}
		return nil
	})
}

// sentJSONResult is what email.send returns.
type sentJSONResult struct {
	Sent       bool   `json:"sent"`
	Recipients int    `json:"recipients"`
	MessageID  string `json:"messageId"`
}

func (w *emailToolsWorld) onlyRequestFor(tool string) (ports.ApprovalRequest, error) {
	if err := w.exchanged(); err != nil {
		return ports.ApprovalRequest{}, err
	}
	reqs := w.requestsFor(tool)
	if len(reqs) != 1 {
		return ports.ApprovalRequest{}, fmt.Errorf("%d approvals asked for %s, expected 1", len(reqs), tool)
	}
	return reqs[0], nil
}

// toldAfter is the result of the tool's last call as the model received it
// in its next request.
func (w *emailToolsWorld) toldAfter(tool string) (string, error) {
	if err := w.exchanged(); err != nil {
		return "", err
	}
	reqs := w.model.Requests()
	if len(reqs) == 0 {
		return "", errors.New("the model received no request")
	}
	names := map[string]string{}
	content, found := "", false
	for _, msg := range reqs[len(reqs)-1].Messages {
		for _, p := range msg.Parts {
			switch p := p.(type) {
			case ports.ToolCallPart:
				names[p.ID] = p.Name
			case ports.ToolResultPart:
				if names[p.CallID] == tool {
					content, found = p.Content, true
				}
			}
		}
	}
	if !found {
		return "", fmt.Errorf("the model's last request carries no result of %s", tool)
	}
	return content, nil
}

// expectEditedNotice checks the model is told the sending result, then that
// the user edited the arguments, with the arguments the tool ran with.
func (w *emailToolsWorld) expectEditedNotice(want string) error {
	content, err := w.toldAfter(email.ToolSend)
	if err != nil {
		return err
	}
	result, ran, ok := strings.Cut(content, editedNotice)
	if !ok {
		return fmt.Errorf("the model is not told the user edited the arguments: %q", content)
	}
	var res sentJSONResult
	if err := json.Unmarshal([]byte(result), &res); err != nil || !res.Sent {
		return fmt.Errorf("the model is told %q before the notice, expected the sending result", result)
	}
	if !sameJSON(json.RawMessage(ran), json.RawMessage(want)) {
		return fmt.Errorf("the model is told the email was sent with %s, expected %s", ran, want)
	}
	return nil
}

// reencoded is the same arguments, encoded again with another layout: an
// answer equal in value to the proposal, not byte for byte.
func reencoded(args json.RawMessage) (json.RawMessage, error) {
	var v map[string]any
	if err := json.Unmarshal(args, &v); err != nil {
		return nil, fmt.Errorf("proposed arguments %s: %w", args, err)
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("re-encode %s: %w", args, err)
	}
	return out, nil
}
