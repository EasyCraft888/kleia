package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/ports"
)

// Steps of changing a page (F7-4, ADR 0088, "Changing an artifact"), in the
// world of the web page artifact: the model calls artifact.update on a page
// it created, through the real security core, file system and store; the
// overwrite guard escalates through command.Escalator, and the user's answer
// is the fake approver's.

// artifactUpdateTool is the tool that changes an artifact (artifact.UpdateName).
const artifactUpdateTool = "artifact.update"

// The reasons a change is confirmed one by one, as codes the interface
// translates, and the detail that names the file edited outside Kleia.
const (
	editedOutsideReason = "artifact.edited_outside"
	editedFileDetail    = "file"
)

// changeRequest is the single validation of artifact.update the user was
// asked for.
func (world *artifactWorld) changeRequest() (ports.ApprovalRequest, error) {
	var asked []ports.ApprovalRequest
	for _, request := range world.approver.Requests() {
		if request.Tool == artifactUpdateTool {
			asked = append(asked, request)
		}
	}
	if len(asked) != 1 {
		return ports.ApprovalRequest{}, fmt.Errorf("the user was asked %d times to confirm a change: %+v", len(asked), world.approver.Requests())
	}
	return asked[0], nil
}

// recordOf is the record of a page of the artifacts folder.
func (world *artifactWorld) recordOf(ctx context.Context, name string) (ports.Artifact, error) {
	return world.store.ArtifactByPath(ctx, filepath.Join(world.artifacts, name))
}

// change has the model call artifact.update on the page named, by its
// record's id.
func (world *artifactWorld) change(ctx context.Context, name string, change map[string]any) error {
	record, err := world.recordOf(ctx, name)
	if err != nil {
		return fmt.Errorf("the record of %s: %w", name, err)
	}
	change["artifact"] = record.ID
	return world.call(ctx, artifactUpdateTool, change)
}

func initChangingPage(sc *godog.ScenarioContext, current func() *artifactWorld) {
	// The record of the page as it was created, to tell it from a new one.
	var created ports.Artifact
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		created = ports.Artifact{}
		return ctx, nil
	})
	remember := func(ctx context.Context, name string) error {
		if created.ID != "" {
			return nil
		}
		record, err := current().recordOf(ctx, name)
		if err != nil {
			return fmt.Errorf("the record of %s: %w", name, err)
		}
		created = record
		return nil
	}

	// What the user did to the file.
	step(sc, `^the user edited "([^"]+)" in the artifacts folder to "([^"]*)"$`, func(ctx context.Context, name, content string) error {
		if err := remember(ctx, name); err != nil {
			return err
		}
		return writeFile(filepath.Join(current().artifacts, name), content)
	})
	step(sc, `^the user deleted "([^"]+)" from the artifacts folder$`, func(ctx context.Context, name string) error {
		if err := remember(ctx, name); err != nil {
			return err
		}
		return os.Remove(filepath.Join(current().artifacts, name))
	})

	// The user's answer.
	step(sc, `^the user approves overwriting the (?:page|spreadsheet)$`, func() {
		current().approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
		}
	})
	step(sc, `^the user chooses to write a new (?:page|spreadsheet) beside it$`, func() {
		current().approver.Decide = func(_ context.Context, request ports.ApprovalRequest) (ports.Decision, error) {
			var args map[string]any
			if err := json.Unmarshal(request.Args, &args); err != nil {
				return ports.Decision{}, err
			}
			args["beside"] = true
			edited, err := json.Marshal(args)
			if err != nil {
				return ports.Decision{}, err
			}
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce, EditedArgs: edited}, nil
		}
	})

	// The model's call.
	step(sc, `^the model changes the page "([^"]+)", replacing `+artifactQuoted+` with `+artifactQuoted+`$`,
		func(ctx context.Context, name, oldDouble, oldSingle, newDouble, newSingle string) error {
			if err := remember(ctx, name); err != nil {
				return err
			}
			return current().change(ctx, name, map[string]any{
				"replace": map[string]string{"old": artifactText(oldDouble, oldSingle), "new": artifactText(newDouble, newSingle)},
			})
		})
	step(sc, `^the model rewrites the page "([^"]+)" with "([^"]*)"$`, func(ctx context.Context, name, content string) error {
		if err := remember(ctx, name); err != nil {
			return err
		}
		return current().change(ctx, name, map[string]any{"content": content})
	})
	step(sc, `^the model rewrites the page at the path of "([^"]+)" with "([^"]*)"$`, func(ctx context.Context, name, content string) error {
		if err := remember(ctx, name); err != nil {
			return err
		}
		world := current()
		return world.call(ctx, artifactUpdateTool, map[string]any{"artifact": filepath.Join(world.artifacts, name), "content": content})
	})

	// The outcome.
	step(sc, `^the page is changed without asking the user$`, func() error {
		world := current()
		if _, err := world.succeeded(); err != nil {
			return err
		}
		if requests := world.approver.Requests(); len(requests) > 0 {
			return fmt.Errorf("the user was asked to confirm %s", requests[0].Tool)
		}
		return nil
	})
	step(sc, `^the record of "([^"]+)" is still the one it was created with, now with the hash of "([^"]*)"$`,
		func(ctx context.Context, name, content string) error {
			world := current()
			if _, err := world.succeeded(); err != nil {
				return err
			}
			record, err := world.recordOf(ctx, name)
			if err != nil {
				return err
			}
			if record.ID != created.ID || record.Hash != artifactHash(content) || record.Conversation != created.Conversation ||
				!record.CreatedAt.Equal(created.CreatedAt) {
				return fmt.Errorf("record %+v, created as %+v, want the hash %s", record, created, artifactHash(content))
			}
			if record.UpdatedAt.Before(created.UpdatedAt) {
				return fmt.Errorf("the record was updated at %s, before its creation at %s", record.UpdatedAt, created.UpdatedAt)
			}
			return nil
		})
	step(sc, `^the call shows "([^"]+)" as changed, with the id of its record$`, func(name string) error {
		card, err := current().card()
		if err != nil {
			return err
		}
		if !card.Changed || card.ID != created.ID || card.Name != name || card.Kind != string(ports.ArtifactPage) ||
			card.Path != filepath.Join(current().artifacts, name) {
			return fmt.Errorf("card %+v, want %s changed, with the record %s", card, name, created.ID)
		}
		return nil
	})
	step(sc, `^the call fails with the artifact error "([^"]+)", found (\d+) times$`, func(code string, count int) error {
		finished, err := current().last()
		if err != nil {
			return err
		}
		if finished.Error == nil || string(finished.Error.Code) != code {
			return fmt.Errorf("status %s, error %s: %s", finished.Status, artifactErrorText(finished), finished.Result)
		}
		if finished.Error.Params["count"] != strconv.Itoa(count) {
			return fmt.Errorf("params %v, want the count %d", finished.Error.Params, count)
		}
		return nil
	})

	// The confirmation.
	step(sc, `^the user is asked to confirm the change of "([^"]+)", because it was edited outside Kleia$`, func(name string) error {
		request, err := current().changeRequest()
		if err != nil {
			return err
		}
		if !slices.Equal(request.Escalations, []string{editedOutsideReason}) {
			return fmt.Errorf("the confirmation states %q, want %q", request.Escalations, editedOutsideReason)
		}
		if request.Details[editedFileDetail] != name {
			return fmt.Errorf("the confirmation names the file %q, want %q (details %v)", request.Details[editedFileDetail], name, request.Details)
		}
		return nil
	})
	step(sc, `^the user is asked to confirm the change of "([^"]+)", because it has script and the conversation is contaminated$`, func(name string) error {
		request, err := current().changeRequest()
		if err != nil {
			return err
		}
		reasons := slices.Sorted(slices.Values(request.Escalations))
		if !slices.Equal(reasons, scriptedPageReasons) {
			return fmt.Errorf("the confirmation of %s states %q, want %q", name, request.Escalations, scriptedPageReasons)
		}
		if !slices.Equal(request.Scopes, []ports.Scope{ports.ScopeOnce}) {
			return fmt.Errorf("the confirmation offers %v", request.Scopes)
		}
		return nil
	})
}
