package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the scripted page from a contaminated conversation (F7-3, ADR
// 0088, "Contamination at write time"), in the world of the web page
// artifact: artifact.create escalates the call through command.Escalator,
// and the core asks the user once, whatever the rules and the grants.

// scriptedPageReasons are Kleia's statements of an escalated scripted page,
// as the codes the interface translates.
var scriptedPageReasons = []string{"artifact.conversation_contaminated", "artifact.page_has_script"}

// scriptedPageDetail is the key of the script found in the request's
// details.
const scriptedPageDetail = "script"

// pageRequest is the single validation the user was asked for, of the
// artifact tool the model called.
func (world *artifactWorld) pageRequest() (ports.ApprovalRequest, error) {
	requests := world.approver.Requests()
	if len(requests) != 1 || requests[0].Tool != world.tool {
		return ports.ApprovalRequest{}, fmt.Errorf("the user was asked %d times: %+v", len(requests), requests)
	}
	return requests[0], nil
}

func initScriptedPage(sc *godog.ScenarioContext, current func() *artifactWorld) {
	// The user's answers and grants.
	step(sc, `^the user's settings trust artifact pages even in contaminated conversations$`, func() {
		current().defaultGrants = []ports.Grant{{Tool: artifact.CreateName}}
	})
	step(sc, `^the user refuses the page$`, func() {
		current().approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictRejected}, nil
		}
	})
	step(sc, `^the user answered "yes, always, even in contaminated conversations" for this conversation to the page "([^"]+)" with "([^"]*)"$`,
		func(ctx context.Context, name, content string) error {
			world := current()
			world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
				return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true}, nil
			}
			if err := world.createPage(ctx, name, content); err != nil {
				return err
			}
			_, err := world.succeeded()
			return err
		})

	// The confirmation.
	step(sc, `^the user is asked to confirm the page "([^"]+)", because it has script and the conversation is contaminated$`, func(name string) error {
		request, err := current().pageRequest()
		if err != nil {
			return err
		}
		var args struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(request.Args, &args); err != nil {
			return err
		}
		if args.Name != name {
			return fmt.Errorf("the confirmation is for %q, want %q", args.Name, name)
		}
		reasons := slices.Sorted(slices.Values(request.Escalations))
		if !slices.Equal(reasons, scriptedPageReasons) {
			return fmt.Errorf("the confirmation states %q, want %q", request.Escalations, scriptedPageReasons)
		}
		return nil
	})
	step(sc, `^the confirmation names the script found "([^"]+)"$`, func(found string) error {
		request, err := current().pageRequest()
		if err != nil {
			return err
		}
		if !strings.Contains(request.Details[scriptedPageDetail], found) {
			return fmt.Errorf("the confirmation names the script %q, want %q (details %v)", request.Details[scriptedPageDetail], found, request.Details)
		}
		return nil
	})
	step(sc, `^the confirmation offers "yes, this time" only$`, func() error {
		request, err := current().pageRequest()
		if err != nil {
			return err
		}
		if !slices.Equal(request.Scopes, []ports.Scope{ports.ScopeOnce}) {
			return fmt.Errorf("the confirmation offers %v", request.Scopes)
		}
		return nil
	})
	step(sc, `^the user was asked to confirm a page (\d+) times$`, func(count int) error {
		requests := current().approver.Requests()
		if len(requests) != count {
			return fmt.Errorf("the user was asked %d times, want %d", len(requests), count)
		}
		for _, request := range requests {
			if !slices.Equal(request.Scopes, []ports.Scope{ports.ScopeOnce}) || len(request.Escalations) == 0 {
				return fmt.Errorf("a confirmation offers %v, states %q", request.Scopes, request.Escalations)
			}
		}
		return nil
	})
	step(sc, `^no grant was saved for artifact pages, in the conversation nor in the user's defaults$`, func(ctx context.Context) error {
		world := current()
		own, err := world.permissions.ContaminatedGrants(ctx, world.conversation)
		if err != nil {
			return err
		}
		if len(own) > 0 || len(world.grants.Saved) > 0 {
			return fmt.Errorf("grants saved: conversation %+v, defaults %+v", own, world.grants.Saved)
		}
		return nil
	})

	// The outcome.
	step(sc, `^the page is refused by the user and the model is told so$`, func() error {
		finished, err := current().last()
		if err != nil {
			return err
		}
		if finished.Status != command.StatusRejected {
			return fmt.Errorf("status %s, result %q", finished.Status, finished.Result)
		}
		return nil
	})
}
