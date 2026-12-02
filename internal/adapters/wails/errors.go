package wails

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ErrorPayload is an error as the frontend receives it: a code of the
// catalogue and its parameters, never human text (E7-12).
type ErrorPayload struct {
	Code   errcode.Code      `json:"code"`
	Params map[string]string `json:"params,omitempty"`
	// Fields are the per-field errors of a form (ADR 0009).
	Fields []errcode.FieldError `json:"fields,omitempty"`
}

// Classify gives an error its code. An error without a known code becomes
// errcode.Internal and is logged: its text stays on the Go side.
func Classify(err error) *errcode.Error {
	if err == nil {
		return nil
	}
	if coded, ok := errcode.As(err); ok {
		return coded
	}
	var limit *agent.TurnLimitError
	switch {
	case errors.Is(err, context.Canceled):
		return errcode.Wrap(errcode.Cancelled, err)
	case errors.As(err, &limit):
		return errcode.Wrap(errcode.AgentTurnLimit, err, "max", strconv.Itoa(limit.Max))
	case errors.Is(err, agent.ErrModel):
		slog.Warn("model error", "err", err)
		return errcode.Wrap(errcode.ModelFailed, err)
	case errors.Is(err, ports.ErrConversationNotFound):
		return errcode.Wrap(errcode.ConversationNotFound, err)
	case errors.Is(err, ports.ErrProjectNotFound):
		return errcode.Wrap(errcode.ProjectNotFound, err)
	case errors.Is(err, ports.ErrMemoryNotFound):
		return errcode.Wrap(errcode.MemoryNotFound, err)
	case errors.Is(err, ports.ErrEmbeddingUnavailable), errors.Is(err, ports.ErrEmbeddingUnauthorized),
		errors.Is(err, ports.ErrEmbeddingRateLimited), errors.Is(err, ports.ErrEmbeddingMismatch):
		return errcode.Wrap(embedder.Code(err), err)
	}
	slog.Error("unclassified error at the Wails boundary", "err", err)
	return errcode.Wrap(errcode.Internal, err)
}

// payload converts an error for the frontend.
func payload(err error) *ErrorPayload {
	coded := Classify(err)
	if coded == nil {
		return nil
	}
	return &ErrorPayload{Code: coded.Code, Params: coded.Params, Fields: coded.Fields}
}

// fail is what every bound method returns instead of a raw error: the
// message Wails sends is then the code, never the Go error text.
func fail(err error) error {
	if err == nil {
		return nil
	}
	return Classify(err)
}

// MarshalError is the application's Options.MarshalError: the cause of a
// failed call is the ErrorPayload.
func MarshalError(err error) []byte {
	encoded, marshalErr := json.Marshal(payload(err))
	if marshalErr != nil {
		return []byte(`{"code":"internal"}`)
	}
	return encoded
}
