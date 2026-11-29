package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the email attachments in a contaminated conversation (E46-4),
// on the world of the email tools (email_tools_steps_test.go): email.send
// runs through the real core, with the user's dedicated grants in their
// policy, the grants the user answers saved through commandtest.Grants, and
// the core tool permissions.request registered beside the email tools.
func initEmailSendAttachmentsContaminated(sc *godog.ScenarioContext, world func() *emailToolsWorld) {
	// The user's permissions.
	step(sc, `^the user's defaults trust "([^"]+)" even in contaminated conversations$`, func(tool string) {
		w := world()
		w.contaminatedGrants = append(w.contaminatedGrants, ports.Grant{Tool: tool})
	})
	step(sc, `^the user answers every email "yes, always, even in contaminated conversations" for their defaults$`, func() {
		w := world()
		w.decision = ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeDefaults, EvenContaminated: true}
		// As the composition root: a grant of the defaults is applied at once.
		w.grants = &commandtest.Grants{Perms: &commandtest.Permissions{}, OnDefaults: func(g []ports.Grant) {
			w.contaminatedGrants = ports.CloneGrants(g)
		}}
	})
	step(sc, `^no dedicated grant was saved for "([^"]+)"$`, func(tool string) error {
		return world().expectNoGrant(tool)
	})

	// The model's permission request.
	step(sc, `^the model calls "(permissions\.request)" with (\{.*\})$`, func(tool, args string) error {
		if !json.Valid([]byte(args)) {
			return fmt.Errorf("invalid JSON arguments %s", args)
		}
		w := world()
		w.requests = true
		w.plan = append(w.plan, plannedCall{tool: tool, args: args})
		return nil
	})
	step(sc, `^the permission request for "([^"]+)" is answered "([^"]+)"$`, func(tool, status string) error {
		return world().expectRequestAnswer(tool, status)
	})

	// The approval.
	step(sc, `^the approval for "([^"]+)" warns that the conversation holds external content$`, func(tool string) error {
		reqs := world().requestsFor(tool)
		if len(reqs) == 0 {
			return fmt.Errorf("no approval asked for %s", tool)
		}
		for i, r := range reqs {
			if !r.Contaminated {
				return fmt.Errorf("approval %d for %s is not marked contaminated (reason %q)", i+1, tool, r.Reason)
			}
		}
		return nil
	})

	// The downloaded files.
	step(sc, `^the allowed folder "Documents" holds the downloaded file "(Downloads/[^"]+)" reading "([^"]*)"$`, func(name, content string) error {
		return world().holdFile(name, []byte(content))
	})
	step(sc, `^the approval for "([^"]+)" (marks|does not mark) the attachment file "([^"]+)" as downloaded$`, func(tool, marks, name string) error {
		return world().expectDownloaded(tool, name, marks == "marks")
	})
}

// expectNoGrant checks no dedicated grant of the tool was saved, neither in
// the conversation nor in the user's defaults.
func (w *emailToolsWorld) expectNoGrant(tool string) error {
	if err := w.exchanged(); err != nil {
		return err
	}
	isTool := func(g ports.Grant) bool { return g.Tool == tool }
	if slices.ContainsFunc(w.contaminatedGrants, isTool) {
		return fmt.Errorf("the user's defaults trust %s even in contaminated conversations: %+v", tool, w.contaminatedGrants)
	}
	if w.grants == nil {
		return errors.New("the scenario wired no grant store: the user answered no \"always\"")
	}
	if slices.ContainsFunc(w.grants.Saved, isTool) {
		return fmt.Errorf("a dedicated grant of %s was saved in the defaults: %+v", tool, w.grants.Saved)
	}
	conv, err := w.grants.Perms.ContaminatedGrants(context.Background(), w.conv.ID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(conv, isTool) {
		return fmt.Errorf("the conversation trusts %s even when contaminated: %+v", tool, conv)
	}
	return nil
}

// expectRequestAnswer checks the model's permission request about the tool
// was answered with the status.
func (w *emailToolsWorld) expectRequestAnswer(tool, status string) error {
	f, err := w.lastFinished(command.PermissionRequestName)
	if err != nil {
		return err
	}
	if f.Status != command.StatusSuccess {
		return fmt.Errorf("the permission request about %s ended with %q: %s", tool, f.Status, f.Result)
	}
	var a command.RequestAnswer
	if err := json.Unmarshal(f.Data, &a); err != nil {
		return fmt.Errorf("structured result %s: %w", f.Data, err)
	}
	return sameValue("answer to the permission request about "+tool, string(a.Status), status)
}

// expectDownloaded checks the approval's attachment file of the file of
// "Documents" is marked downloaded, or not.
func (w *emailToolsWorld) expectDownloaded(tool, name string, downloaded bool) error {
	req, err := w.onlyRequestFor(tool)
	if err != nil {
		return err
	}
	var args struct {
		AttachmentFiles []preparedAttachment `json:"attachmentFiles"`
	}
	if err := json.Unmarshal(req.Args, &args); err != nil {
		return fmt.Errorf("the approval shows the arguments %s: %w", req.Args, err)
	}
	path := filepath.Join(w.files.docs, filepath.FromSlash(name))
	for _, f := range args.AttachmentFiles {
		if f.Path == path {
			if f.Downloaded != downloaded {
				return fmt.Errorf("the approval holds the attachment file %+v, expected downloaded %v", f, downloaded)
			}
			return nil
		}
	}
	return fmt.Errorf("the approval holds no attachment file %s in %s", path, req.Args)
}
