package acceptance_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the confirmed change checked again just before it runs (F7-11,
// ADR 0005, ADR 0088, "Changing an artifact"), in the world of the web page
// artifact: the user saves the file while the fake approver holds the
// confirmation, and the core checks the call again before artifact.update
// runs.

// changedWhileWaitingCode is the code of a call whose ground changed while
// its confirmation waited (errcode.CommandChangedWhileWaiting).
const changedWhileWaitingCode = "command.changed_while_waiting"

// waitingApprover is the user at the confirmation dialog: what they do while
// it waits (artifactWorld.whileAsked) happens before they answer, as the
// world's approver decides.
type waitingApprover struct {
	world *artifactWorld
}

// Approve implements ports.Approver.
func (approver waitingApprover) Approve(ctx context.Context, request ports.ApprovalRequest) (ports.Decision, error) {
	actions := approver.world.whileAsked
	approver.world.whileAsked = nil
	for _, action := range actions {
		if err := action(); err != nil {
			return ports.Decision{}, err
		}
	}
	return approver.world.approver.Approve(ctx, request)
}

func initRecheckedChange(sc *godog.ScenarioContext, current func() *artifactWorld) {
	// The user's rules, and what they do while asked.
	step(sc, `^the user's rules ask before every change of an artifact$`, func() {
		world := current()
		world.rules = append(world.rules, ports.PermissionRule{Pattern: artifact.UpdateName, Level: ports.LevelConfirm})
	})
	step(sc, `^while the confirmation waits, the user saves "([^"]+)" in the artifacts folder as "([^"]*)"$`, func(name, content string) {
		world := current()
		world.whileAsked = append(world.whileAsked, func() error {
			return writeFile(filepath.Join(world.artifacts, name), content)
		})
	})

	// The confirmation.
	step(sc, `^the user is asked once to confirm the change of "([^"]+)", by the user's rule alone$`, func(name string) error {
		request, err := current().changeRequest()
		if err != nil {
			return err
		}
		if len(request.Escalations) > 0 {
			return fmt.Errorf("the confirmation of %s states %q, want none", name, request.Escalations)
		}
		return nil
	})

	// The outcome.
	step(sc, `^the change is not made, because the page changed while the confirmation waited$`, func() error {
		world := current()
		finished, err := world.last()
		if err != nil {
			return err
		}
		if finished.Status != command.StatusFailed || finished.Error == nil || string(finished.Error.Code) != changedWhileWaitingCode {
			return fmt.Errorf("status %s, error %s: %s, want the code %s", finished.Status, artifactErrorText(finished), finished.Result, changedWhileWaitingCode)
		}
		if _, err := world.changeRequest(); err != nil {
			return fmt.Errorf("a second confirmation in the same call: %w", err)
		}
		return nil
	})
	step(sc, `^the record of "([^"]+)" still has the hash of "([^"]*)"$`, func(ctx context.Context, name, content string) error {
		record, err := current().recordOf(ctx, name)
		if err != nil {
			return err
		}
		if record.Hash != artifactHash(content) {
			return fmt.Errorf("the record of %s has the hash %s, want %s", name, record.Hash, artifactHash(content))
		}
		return nil
	})
	step(sc, `^the journal entry of the change carries the code "([^"]+)"$`, func(code string) error {
		var changes []ports.JournalEntry
		for _, entry := range current().journal.Entries() {
			if entry.Tool == artifactUpdateTool {
				changes = append(changes, entry)
			}
		}
		if len(changes) != 1 {
			return fmt.Errorf("the journal holds %d entries of %s: %+v", len(changes), artifactUpdateTool, changes)
		}
		entry := changes[0]
		if entry.Outcome != ports.OutcomeError {
			return fmt.Errorf("the change is journalled with the outcome %s, want %s", entry.Outcome, ports.OutcomeError)
		}
		if dump := fmt.Sprintf("%+v %s", entry, entry.Detail); !strings.Contains(dump, code) {
			return fmt.Errorf("the journal entry of the change does not carry %q: %s", code, dump)
		}
		return nil
	})
}
