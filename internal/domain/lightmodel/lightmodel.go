package lightmodel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The caps of a light model call (ADR 0098), the ones the toolkit gateway
// enforces too.
const (
	// MaxInputTokens bounds the input, the system prompt included: the
	// oldest text is dropped beyond it.
	MaxInputTokens = ports.LightModelMaxInputTokens
	// MaxAnswerTokens bounds the answer (the request's MaxTokens).
	MaxAnswerTokens = ports.LightModelMaxAnswerTokens
	// DefaultTimeout bounds a call whose context sets no shorter deadline.
	DefaultTimeout = 15 * time.Second
)

// Models are what the helper needs of the offered models (session.Models
// satisfies it).
type Models interface {
	// LLM returns the port of a provider, ready to serve the model.
	LLM(provider, model string) (ports.LLM, error)
}

// ToolkitFactory builds the Kleia toolkit's light model for the toolkit's
// settings: the gateway's client (LightModel.Complete, ADR 0098).
type ToolkitFactory func(toolkit ports.ToolkitSettings) ports.LLM

// Deps are what the helper needs.
type Deps struct {
	// Settings reads the settings in force, at each call.
	Settings func() ports.Settings
	// Offer is what is known of the toolkit's light model; nil: the
	// toolkit never offers one.
	Offer *Offer
	// Models serves the providers of the settings.
	Models Models
	// Usage prices and records each call with no conversation; nil: not
	// recorded.
	Usage session.Usage
	// Toolkit builds the toolkit's light model (the gateway client's
	// LightModel, F15-3); nil: a choice of the toolkit is no light model.
	Toolkit ToolkitFactory
}

// Helper gives the micro-features the light model.
type Helper struct {
	deps Deps
}

// New creates the helper.
func New(deps Deps) *Helper {
	return &Helper{deps: deps}
}

// Advertises tells whether the toolkit at toolkit's address advertised a
// light model in its last answer.
func (helper *Helper) Advertises(toolkit ports.ToolkitSettings) bool {
	return helper.deps.Offer.Advertises(toolkit)
}

// Offers tells whether the toolkit offers a light model in settings: it is
// in use and advertises one (ToolkitOffers).
func (helper *Helper) Offers(settings ports.Settings) bool {
	return ToolkitOffers(settings, helper.Advertises(settings.Toolkit))
}

// Enabled tells whether feature is on in the settings in force: a light
// model is in force and the feature's switch is on.
func (helper *Helper) Enabled(feature Feature) bool {
	settings := helper.deps.Settings()
	return Enabled(settings, helper.Offers(settings), feature)
}

// Complete asks the light model for feature: system is the feature's
// prompt, messages the text it sends, cut to MaxInputTokens (the most
// recent kept); the answer is capped at MaxAnswerTokens and returned as
// plain text (Plain). The call is bounded by ctx's deadline and by
// DefaultTimeout. It answers "", false when the feature is off, when no
// light model is in force or can be reached, and when the call fails or
// does not answer in time: the failure is logged with the provider and its
// code only, never shown, never retried on another model.
func (helper *Helper) Complete(ctx context.Context, feature Feature, system string, messages []ports.Message) (string, bool) {
	text, ok := helper.CompleteRaw(ctx, feature, system, messages)
	if !ok {
		return "", false
	}
	answer := Plain(text)
	return answer, answer != ""
}

// CompleteRaw is Complete with the answer as the model wrote it, its line
// breaks kept, for a feature that reads it line by line (the titles keep
// the first line). The answer is still untrusted text: the feature makes
// it plain itself. A blank answer is "", false.
func (helper *Helper) CompleteRaw(ctx context.Context, feature Feature, system string, messages []ports.Message) (string, bool) {
	settings := helper.deps.Settings()
	offers := helper.Offers(settings)
	if !Enabled(settings, offers, feature) {
		return "", false
	}
	choice := Effective(settings, offers)
	llm, err := helper.llm(settings, choice)
	if err != nil {
		logFailure(ctx, feature, choice.Provider, err)
		return "", false
	}
	if llm == nil {
		return "", false
	}
	messages = Cut(system, messages)
	if len(messages) == 0 {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	request := ports.Request{Model: choice.Model, System: system, MaxTokens: MaxAnswerTokens, Messages: messages}
	text, err := Call(ctx, llm, request, func(usage ports.Usage) { helper.record(ctx, choice, usage) })
	if err != nil {
		logFailure(ctx, feature, choice.Provider, err)
		return "", false
	}
	if strings.TrimSpace(text) == "" {
		return "", false
	}
	return text, true
}

// llm is the light model of choice; nil with no error for a toolkit the
// desktop cannot reach yet.
func (helper *Helper) llm(settings ports.Settings, choice ports.CapabilityChoice) (ports.LLM, error) {
	if choice.Provider == ports.KleiaToolkit {
		if helper.deps.Toolkit == nil {
			return nil, nil
		}
		return helper.deps.Toolkit(settings.Toolkit), nil
	}
	if helper.deps.Models == nil {
		return nil, nil
	}
	llm, err := helper.deps.Models.LLM(choice.Provider, choice.Model)
	if err != nil {
		return nil, fmt.Errorf("light model: %w", err)
	}
	return llm, nil
}

func (helper *Helper) record(ctx context.Context, choice ports.CapabilityChoice, usage ports.Usage) {
	if helper.deps.Usage == nil {
		return
	}
	model := choice.Model
	if model == "" && choice.Provider == ports.KleiaToolkit {
		model = ports.ToolkitLightModel
	}
	if err := helper.deps.Usage.Record(context.WithoutCancel(ctx), "", choice.Provider, model, usage); err != nil {
		slog.Warn("light model: usage not recorded", "provider", choice.Provider, "code", string(codeOf(err)))
	}
}

// logFailure logs a failed call with the provider and the code only, never
// the content: at debug when the caller gave up first.
func logFailure(ctx context.Context, feature Feature, provider string, err error) {
	if errors.Is(ctx.Err(), context.Canceled) {
		slog.Debug("light model: no answer", "feature", string(feature), "provider", provider, "code", "cancelled")
		return
	}
	code := string(codeOf(err))
	if errors.Is(err, context.DeadlineExceeded) {
		code = "timeout"
	}
	slog.Warn("light model: no answer", "feature", string(feature), "provider", provider, "code", code)
}

// codeOf is the error code of err; errcode.Internal when it carries none.
func codeOf(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	return errcode.Internal
}

// Call makes a call with no tool and returns its text; record is given the
// usage the call reports, whatever its outcome. A failure of the stream, or
// the end of ctx, is an error.
func Call(ctx context.Context, llm ports.LLM, request ports.Request, record func(ports.Usage)) (string, error) {
	events, err := llm.Complete(ctx, request)
	if err != nil {
		return "", fmt.Errorf("light model: %w", err)
	}
	var out strings.Builder
	var failure error
	for event := range events {
		switch event := event.(type) {
		case ports.TextDelta:
			out.WriteString(event.Text)
		case ports.Done:
			if record != nil {
				record(event.Usage)
			}
		case ports.Failure:
			failure = event.Err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("light model: %w", err)
	}
	if failure != nil {
		return "", fmt.Errorf("light model: %w", failure)
	}
	return out.String(), nil
}
