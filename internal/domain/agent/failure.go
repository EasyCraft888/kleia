package agent

import (
	"context"
	"errors"
	"strconv"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Code gives the loop's own errors their code: a cancellation, the turn
// limit (with its max) and a model failure. Any other error has none here.
// The Wails boundary and the failure marker both read it, so the code shown
// live and the one saved always agree.
func Code(err error) (*errcode.Error, bool) {
	var limit *TurnLimitError
	switch {
	case errors.Is(err, context.Canceled):
		return errcode.Wrap(errcode.Cancelled, err), true
	case errors.As(err, &limit):
		return errcode.Wrap(errcode.AgentTurnLimit, err, "max", strconv.Itoa(limit.Max)), true
	case errors.Is(err, ErrModel):
		return errcode.Wrap(errcode.ModelFailed, err), true
	}
	return nil, false
}

// Failure is the failure marker of a turn that ended on err (ADR 0089): the
// code the error carries, else the loop's own code, else errcode.Internal.
func Failure(err error) ports.TurnFailurePart {
	coded, ok := errcode.As(err)
	if !ok {
		coded, ok = Code(err)
	}
	if !ok {
		return ports.TurnFailurePart{Code: string(errcode.Internal)}
	}
	return ports.TurnFailurePart{Code: string(coded.Code), Params: coded.Params}
}
