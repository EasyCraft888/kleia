package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
)

// A handler's coded error reaches the result, for the interface; the model
// still reads the note (E13-1).
func TestCodedFailureKeepsItsCode(t *testing.T) {
	e := newEnv(t, command.Deps{}, "*", "auto")
	h := e.handler("x.run", command.ReadOnly, command.Trusted)
	h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{}, fmt.Errorf("gh is not installed: %w", errcode.New(errcode.CLIBinaryMissing, "binary", "gh"))
	}
	res := execute(t, e.wrap(t, h), inv(), `{"path":"a"}`)
	if res.Status != command.StatusFailed || res.Error == nil || res.Error.Code != errcode.CLIBinaryMissing || res.Note == "" {
		t.Fatalf("%+v", res)
	}
	h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{}, errors.New("plain")
	}
	if res := execute(t, e.wrap(t, h), inv(), `{"path":"a"}`); res.Error != nil {
		t.Fatalf("uncoded failure has a code: %+v", res.Error)
	}
}
