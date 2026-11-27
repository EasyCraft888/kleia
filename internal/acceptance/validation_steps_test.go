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
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
)

type validationWorld struct {
	approvals *wails.ApprovalService
	handler   *commandtest.Handler
	cmd       *command.Command
	cancel    context.CancelFunc
	done      chan command.Result
}

func (w *validationWorld) call(contaminated bool) {
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.done = make(chan command.Result, 1)
	go func() {
		res, _ := w.cmd.Execute(ctx, command.Invocation{
			Conversation: "c1", Contaminated: contaminated,
			Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}},
		}, nil)
		w.done <- res
	}()
}

func (w *validationWorld) pending() (wails.PendingApproval, error) {
	for deadline := time.Now().Add(settleLimit); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if p := w.approvals.Pending(); len(p) > 0 {
			return p[0], nil
		}
	}
	return wails.PendingApproval{}, errors.New("no pending validation")
}

func (w *validationWorld) result() (command.Result, error) {
	select {
	case r := <-w.done:
		w.done <- r
		return r, nil
	case <-time.After(settleLimit):
		return command.Result{}, errors.New("the call did not end")
	}
}

func (w *validationWorld) answer(r wails.ApprovalResponse) error {
	p, err := w.pending()
	if err != nil {
		return err
	}
	if err := w.approvals.Respond(p.ID, r); err != nil {
		return err
	}
	_, err = w.result()
	return err
}

func initValidation(sc *godog.ScenarioContext) {
	var w *validationWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &validationWorld{approvals: wails.NewApprovalService(nil)}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.cancel != nil {
			w.cancel()
		}
		return ctx, nil
	})
	step(sc, `^the tool "([^"]+)" is set to "([^"]+)"$`, func(name, level string) error {
		core, err := command.NewCore(command.Deps{
			Policy:   mustPolicy(commandtest.Rules(name, level)),
			Approver: w.approvals,
			Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
			// The grants are saved, as in the composition root (ADR 0079).
			Grants: &commandtest.Grants{Perms: &commandtest.Permissions{}},
		})
		if err != nil {
			return err
		}
		w.handler = commandtest.NewHandler(name)
		w.handler.Impact = command.SideEffect
		w.cmd, err = core.Wrap(w.handler)
		return err
	})
	step(sc, `^the agent calls "[^"]+"$`, func() { w.call(false) })
	step(sc, `^the agent calls "[^"]+" in a tainted conversation$`, func() { w.call(true) })
	step(sc, `^a validation of "([^"]+)" is pending in the interface$`, func(tool string) error {
		p, err := w.pending()
		if err != nil {
			return err
		}
		if p.Tool != tool || p.Conversation != "c1" {
			return fmt.Errorf("pending %+v", p)
		}
		return nil
	})
	step(sc, `^the user approves it$`, func() error {
		return w.answer(wails.ApprovalResponse{Verdict: "approved"})
	})
	step(sc, `^the user refuses it with the note "([^"]*)"$`, func(note string) error {
		return w.answer(wails.ApprovalResponse{Verdict: "rejected", Note: note})
	})
	step(sc, `^the request is stopped before any answer$`, func() error {
		if _, err := w.pending(); err != nil {
			return err
		}
		w.cancel()
		_, err := w.result()
		return err
	})
	step(sc, `^"[^"]+" ran (\d+) times?$`, func(n int) error {
		if got := len(w.handler.Calls()); got != n {
			return fmt.Errorf("ran %d times", got)
		}
		return nil
	})
	step(sc, `^the call ends "([^"]+)" with the note "([^"]*)"$`, func(status, note string) error {
		r, err := w.result()
		if err != nil {
			return err
		}
		if string(r.Status) != status || !strings.Contains(r.Note, note) {
			return fmt.Errorf("result %+v", r)
		}
		return nil
	})
	step(sc, `^no validation is pending any more$`, func() error {
		if p := w.approvals.Pending(); len(p) != 0 {
			return fmt.Errorf("pending %+v", p)
		}
		return nil
	})
	step(sc, `^the pending validation offers the scopes ((?:"[^"]+"(?:, | and )?)+), flagged as tainted$`, func(list string) error {
		p, err := w.pending()
		if err != nil {
			return err
		}
		if !slices.Equal(p.Scopes, quotedWords(list)) || !p.Contaminated {
			return fmt.Errorf("scopes %v, contaminated %v", p.Scopes, p.Contaminated)
		}
		return nil
	})
}
