package command_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
)

type waitingHandler struct {
	*commandtest.Handler
	timeout time.Duration
	seen    command.Invocation
}

func (h *waitingHandler) Spec() command.Spec {
	s := h.Handler.Spec()
	s.Timeout = h.timeout
	return s
}

func (h *waitingHandler) Run(ctx context.Context, _ json.RawMessage) (command.Output, error) {
	h.seen, _ = command.InvocationFrom(ctx)
	select {
	case <-time.After(30 * time.Millisecond):
		return command.Output{Text: "done"}, nil
	case <-ctx.Done():
		return command.Output{}, ctx.Err()
	}
}

func TestHandlerSeesInvocationAndOwnTimeout(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{Timeout: 10 * time.Millisecond}, "core.wait", "auto")
	h := &waitingHandler{Handler: commandtest.NewHandler("core.wait"), timeout: time.Second}
	cmd := env.Wrap(t, h)
	inv := command.Invocation{Conversation: "c1", Contaminated: true, Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}}}
	res, err := cmd.Execute(context.Background(), inv, nil)
	if err != nil || res.Status != command.StatusSuccess {
		t.Fatalf("%+v %v (the tool's own timeout must apply)", res, err)
	}
	if h.seen.Conversation != "c1" || !h.seen.Contaminated || len(h.seen.Chain) != 1 {
		t.Errorf("invocation %+v", h.seen)
	}
}

func TestHandlerCanRefuseArguments(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "core.check", "auto")
	h := commandtest.NewHandler("core.check")
	h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{}, fmt.Errorf("schema: %w", command.ErrInvalidArgs)
	}
	res, _ := env.Wrap(t, h).Execute(context.Background(), command.Invocation{}, nil)
	if res.Status != command.StatusInvalidArgs {
		t.Errorf("%+v", res)
	}
}
