package agent

import (
	"context"
	"errors"
	"math"
	"strconv"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Code gives the loop's own errors their code: a cancellation, the turn
// limit (with its max) and a model failure, named by its cause when the
// provider's adapter knows it (F1-2), with the provider and the delay it
// asked for. Any other error has none here. The Wails boundary and the
// failure marker both read it, so the code shown live and the one saved
// always agree.
func Code(err error) (*errcode.Error, bool) {
	var limit *TurnLimitError
	switch {
	case errors.Is(err, context.Canceled):
		return errcode.Wrap(errcode.Cancelled, err), true
	case errors.As(err, &limit):
		return errcode.Wrap(errcode.AgentTurnLimit, err, "max", strconv.Itoa(limit.Max)), true
	}
	if code, ok := modelCause(err); ok {
		return errcode.Wrap(code, err, modelParams(code, err)...), true
	}
	var unnamed *ports.ModelError
	if errors.Is(err, ErrModel) || errors.As(err, &unnamed) {
		return errcode.Wrap(errcode.ModelFailed, err), true
	}
	return nil, false
}

// modelCauses are the codes of the model failures whose cause is named, in
// the order they are checked.
var modelCauses = []struct {
	sentinel error
	code     errcode.Code
}{
	{ports.ErrModelUnauthorized, errcode.ModelUnauthorized},
	{ports.ErrModelUnreachable, errcode.ModelUnreachable},
	{ports.ErrModelRateLimited, errcode.ModelRateLimited},
	{ports.ErrModelContextTooLong, errcode.ModelContextTooLong},
	{ports.ErrModelNotFound, errcode.ModelNotFound},
}

// modelCause is the code of a model failure whose cause is named.
func modelCause(err error) (errcode.Code, bool) {
	for _, cause := range modelCauses {
		if errors.Is(err, cause.sentinel) {
			return cause.code, true
		}
	}
	return "", false
}

// modelParams are the params of a named model failure: the provider's id
// when the adapter named it, and for a rate limit the delay the provider
// asked for, in whole seconds rounded up, when it sent one, and for an
// unreachable provider the reason "timeout" when it sent nothing in time
// (F1-3).
func modelParams(code errcode.Code, err error) []string {
	var params []string
	var named *ports.ModelError
	if errors.As(err, &named) && named.Provider != "" {
		params = append(params, "provider", named.Provider)
	}
	if code == errcode.ModelUnreachable && errors.Is(err, ports.ErrModelTimeout) {
		params = append(params, "reason", "timeout")
	}
	var hint ports.RetryHint
	if code == errcode.ModelRateLimited && errors.As(err, &hint) {
		if delay, ok := hint.RetryAfter(); ok && delay > 0 {
			params = append(params, "retry_after", strconv.Itoa(int(math.Ceil(delay.Seconds()))))
		}
	}
	return params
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
