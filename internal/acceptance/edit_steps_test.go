package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
)

// Steps of editing a message and sending it again (F1-6).
//
// They run on the recovery world (F1-1): the chat service of the Wails
// boundary over a session Manager, the real SQLite store and the fake LLM of
// the agent steps. The user names the message to edit by its text, as they
// see it; the step finds its position the way the interface does, in the
// conversation as Open shows it, then calls Edit with that position.

// editWorld is the outcome of the last edit.
type editWorld struct {
	// editErr is what Edit returned (a refusal); nil when it started.
	editErr error
}

var editState *editWorld

// positionOf returns the position, in the history, of the message of role
// with the text, as the reopened conversation shows it.
func (recovery *recoveryWorld) positionOf(ctx context.Context, role, text string) (int, error) {
	if recovery.service == nil {
		return 0, errors.New("no message sent")
	}
	opened, err := recovery.service.Open(ctx, recoveryID)
	if err != nil {
		return 0, fmt.Errorf("opening: %w", err)
	}
	for _, message := range opened.Messages {
		if message.Role == role && message.Text == text {
			return message.Index, nil
		}
	}
	return 0, fmt.Errorf("the conversation shows no %s message %q", role, text)
}

// edit sends the message at the position again with the new text, and waits
// for the request to end when it started. A refusal is the outcome the
// checks read, not a failed step.
func (recovery *recoveryWorld) edit(ctx context.Context, role, old, text string) error {
	index, err := recovery.positionOf(ctx, role, old)
	if err != nil {
		return err
	}
	recovery.resetStream()
	if editState.editErr = recovery.service.Edit(ctx, recoveryID, index, text); editState.editErr == nil {
		return recovery.settle()
	}
	return nil
}

// sendAndWait sends the message and returns once the model is blocked in its
// answer: the request is still running.
func (recovery *recoveryWorld) sendAndWait(ctx context.Context, text string) error {
	if err := recovery.setup(ctx); err != nil {
		return err
	}
	if err := recovery.service.Send(ctx, recoveryID, text, "", nil); err != nil {
		return fmt.Errorf("the message was refused: %w", err)
	}
	select {
	case point := <-agentState.blocked:
		if point != "model" {
			return fmt.Errorf("the loop waits for the %s, not the model", point)
		}
		return nil
	case <-time.After(waitTimeout):
		return errors.New("the model never kept answering")
	}
}

func initEdit(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		editState = &editWorld{}
		return ctx, nil
	})

	// Scenery.
	step(sc, `^the user sent "([^"]*)" in the conversation, and the model is still answering$`,
		func(ctx context.Context, text string) error {
			return recoveryState.sendAndWait(ctx, text)
		})

	// Actions.
	step(sc, `^the user edits their message "([^"]*)" to "([^"]*)"$`, func(ctx context.Context, old, text string) error {
		return recoveryState.edit(ctx, "user", old, text)
	})
	step(sc, `^the interface asks to edit the assistant's answer "([^"]*)" to "([^"]*)"$`,
		func(ctx context.Context, old, text string) error {
			return recoveryState.edit(ctx, "assistant", old, text)
		})

	// Checks.
	step(sc, `^the edit is refused with the error code "([^"]+)"$`, func(code string) error {
		got := wails.Classify(editState.editErr)
		if got == nil || string(got.Code) != code {
			return fmt.Errorf("%s, expected a refusal with the code %q", outcomeText(editState.editErr), code)
		}
		return nil
	})
	step(sc, `^the last request to the model carried, in order:$`, func(table *godog.Table) error {
		request, err := agentState.lastRequest()
		if err != nil {
			return err
		}
		want := make([]string, 0, len(table.Rows)-1)
		for _, row := range table.Rows[1:] {
			want = append(want, fmt.Sprintf("%s | %s | %s", row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value))
		}
		if got := describeSaved(request.Messages); !slices.Equal(got, want) {
			return fmt.Errorf("last request:\n  %s\nexpected:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		return nil
	})
	step(sc, `^reopened, the conversation is still marked tainted$`, func(ctx context.Context) error {
		recovery := recoveryState
		if recovery.service == nil {
			return errors.New("no message sent")
		}
		opened, err := recovery.service.Open(ctx, recoveryID)
		if err != nil {
			return fmt.Errorf("reopening: %w", err)
		}
		if !opened.Tainted {
			return errors.New("the reopened conversation is no longer marked tainted")
		}
		return nil
	})
}
