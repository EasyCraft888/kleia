package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
)

// Steps of the running sub-agents in the interface (E37-4), on the
// delegation world: the user's cancel of one sub-agent from its delegate
// block (through the chat service, subagent_seam_test.go), the steps the
// block shows (subagent_step), the model it names (the delegate call's
// data, as it starts and once reopened).

// stepReturned is how the scenarios write the step of a sub-agent whose
// inner call returned (an empty tool on the wire).
const stepReturned = "(returned)"

// cancel is the user's click on Cancel in the delegate block of name.
func (w *delegationWorld) cancel(name string) error {
	w.bg.mu.Lock()
	id, ok := w.bg.delegates[name]
	w.bg.mu.Unlock()
	if !ok {
		return fmt.Errorf("no delegate block of %q to cancel", name)
	}
	got, err := cancelSubAgent(w.manager, w.conversations, w.settings, w.bg.module, delegationConversation, id)
	if err != nil {
		return err
	}
	w.bg.cancelled = &got
	return nil
}

// askThenCancel sends the user's message, cancels the sub-agent name once
// cond holds, and waits for the message's end.
func (w *delegationWorld) askThenCancel(ctx context.Context, text, name string, cond func() bool) error {
	if err := w.start(ctx); err != nil {
		return err
	}
	done, err := w.manager.Start(ctx, delegationConversation, text)
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	w.requested = true
	defer w.bg.answerDialog()()
	cancelled := make(chan error, 1)
	var cancelling atomic.Bool // the user clicked Cancel: the request may end before the click returns
	go func() {
		if err := until(ctx, cond); err != nil {
			cancelled <- fmt.Errorf("the sub-agent %q never reached the moment of the cancel: %w", name, err)
			return
		}
		cancelling.Store(true)
		cancelled <- w.cancel(name)
	}()
	var cancelErr error
	select {
	case cancelErr = <-cancelled:
	case w.outcome = <-done:
		if !cancelling.Load() {
			return fmt.Errorf("the request ended before the user cancelled %q: %s", name, outcomeText(w.outcome))
		}
		return <-cancelled
	}
	if cancelErr != nil {
		w.manager.Cancel(delegationConversation)
		w.outcome = <-done
		return cancelErr
	}
	select {
	case w.outcome = <-done:
		return nil
	case <-time.After(waitTimeout):
		w.manager.Cancel(delegationConversation)
		return errors.New("the request did not end")
	}
}

func runningSubAgentSteps(sc *godog.ScenarioContext) {
	step(sc, `^the user leaves every confirmation in the validation dialog unanswered$`, func() {
		delegation.bg.dialog = wails.NewApprovalService(nil)
		delegation.bg.silent = true
	})

	// Actions.
	step(sc, `^the user requests "([^"]*)" and cancels the sub-agent "([^"]+)" (while it works|while its confirmation waits)$`,
		func(ctx context.Context, text, name, when string) error {
			w := delegation
			cond := func() bool {
				w.bg.mu.Lock()
				defer w.bg.mu.Unlock()
				return w.bg.hanging[name]
			}
			if when == "while its confirmation waits" {
				cond = func() bool {
					if w.bg.dialog == nil {
						return false
					}
					w.bg.mu.Lock()
					id := w.bg.delegates[name]
					w.bg.mu.Unlock()
					return id != "" && slices.ContainsFunc(w.bg.dialog.Pending(), func(p wails.PendingApproval) bool {
						return p.CallID == id
					})
				}
			}
			return w.askThenCancel(ctx, text, name, cond)
		})
	step(sc, `^the user requests "([^"]*)", then cancels the sub-agent "([^"]+)" once the answer has ended$`,
		func(ctx context.Context, text, name string) error {
			if err := delegation.ask(ctx, text); err != nil {
				return err
			}
			return delegation.cancel(name)
		})

	// Checks.
	step(sc, `^the cancel is (accepted|refused)$`, func(word string) error {
		got := delegation.bg.cancelled
		if got == nil {
			return errors.New("the user did not cancel")
		}
		if want := word == "accepted"; *got != want {
			return fmt.Errorf("the cancel returned %v, expected %v", *got, want)
		}
		return nil
	})
	step(sc, `^the user's request ends without error$`, func() error {
		if !delegation.requested || delegation.outcome != nil {
			return fmt.Errorf("%s, expected the request to end without error", outcomeText(delegation.outcome))
		}
		return nil
	})
	step(sc, `^the validation dialog is empty$`, func() error {
		d := delegation.bg.dialog
		if d == nil {
			return errors.New("the user does not answer in the validation dialog")
		}
		if pending := d.Pending(); len(pending) != 0 {
			tools := make([]string, 0, len(pending))
			for _, p := range pending {
				tools = append(tools, p.Tool+" on the call "+p.CallID)
			}
			return fmt.Errorf("the validation dialog still holds %q", tools)
		}
		return nil
	})
	step(sc, `^the interface is told the steps of "([^"]+)", in order:$`, func(name string, table *godog.Table) error {
		b := delegation.bg
		b.mu.Lock()
		id := b.delegates[name]
		steps := slices.Clone(b.steps)
		b.mu.Unlock()
		var got []string
		for _, s := range steps {
			if s["name"] != name {
				continue
			}
			if s["callId"] != id {
				return fmt.Errorf("a step of %q carries the call %v, not its delegate call %q", name, s["callId"], id)
			}
			tool, _ := s["tool"].(string)
			if tool == "" {
				tool = stepReturned
			}
			got = append(got, tool)
		}
		want := make([]string, 0, len(table.Rows)-1)
		for _, row := range table.Rows[1:] {
			want = append(want, row.Cells[0].Value)
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("the interface was told the steps %q of %q, expected %q", got, name, want)
		}
		return nil
	})
	step(sc, `^no step of a sub-agent carries more than its delegate call, its name and its tool$`, func() error {
		b := delegation.bg
		b.mu.Lock()
		steps := slices.Clone(b.steps)
		b.mu.Unlock()
		if len(steps) == 0 {
			return errors.New("the interface was told no step of a sub-agent")
		}
		for _, s := range steps {
			for key := range s {
				if key != "callId" && key != "name" && key != "tool" {
					raw, _ := json.Marshal(s)
					return fmt.Errorf("a step carries %q: %s", key, raw)
				}
			}
		}
		return nil
	})
	step(sc, `^the delegate calls show the models, as they start and once the conversation is reopened:$`,
		func(ctx context.Context, table *godog.Table) error {
			started := map[string]delegateData{}
			for _, f := range delegation.delegations() {
				var d delegateData
				if json.Unmarshal(f.Data, &d) == nil {
					started[d.Name] = d
				}
			}
			reopened, err := delegation.reopenedDelegates(ctx)
			if err != nil {
				return err
			}
			var problems []string
			for _, row := range table.Rows[1:] {
				name, model := row.Cells[0].Value, row.Cells[1].Value
				if got := started[name].Model; got != model {
					problems = append(problems, fmt.Sprintf("%s starts on %q", name, got))
				}
				var d delegateData
				_ = json.Unmarshal(reopened[name], &d)
				if d.Model != model {
					problems = append(problems, fmt.Sprintf("%s reopens on %q (%s)", name, d.Model, reopened[name]))
				}
			}
			if len(problems) > 0 {
				return fmt.Errorf("the delegate calls show: %s; expected the models of the table", strings.Join(problems, ", "))
			}
			return nil
		})
}
