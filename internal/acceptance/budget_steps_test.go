package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Context budget steps (E17-15), on the world of the send steps: the
// interface asks for the estimate of the message being written, as the
// composer does.

// budgetState is what the estimate steps keep.
type budgetState struct {
	estimate wails.MessageEstimate
	err      error
}

// estimateNames asks for the estimate of text with the registered files of
// names, each with the choice ("truncated", "summarized" or "").
func (w *sendWorld) estimateNames(ctx context.Context, b *budgetState, text, choice string, names ...string) error {
	if err := w.services(); err != nil {
		return err
	}
	overflow := map[string]string{"truncated": "truncate", "summarized": "summary"}[choice]
	refs := make([]wails.AttachmentRef, 0, len(names))
	for _, n := range names {
		info, ok := w.registered[n]
		if !ok {
			return fmt.Errorf("%s is not registered", n)
		}
		refs = append(refs, wails.AttachmentRef{ID: info.ID, Name: n, Overflow: overflow})
	}
	b.estimate, b.err = w.chat.EstimateMessage(ctx, string(sendConv), text, refs)
	return nil
}

// holdExchange saves in the conversation a question of about tokens
// tokens and its answer; covered: a summary covers them.
func (w *sendWorld) holdExchange(ctx context.Context, tokens int, covered bool) error {
	conv, err := w.db.Load(ctx, sendConv)
	if err != nil {
		return err
	}
	now := time.Now()
	conv.Messages = append(conv.Messages,
		ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, At: now, Parts: []ports.Part{ports.TextPart{Text: strings.Repeat("word ", tokens*4/5)}}},
		ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, At: now, Parts: []ports.Part{ports.TextPart{Text: "Noted."}}},
	)
	if covered {
		conv.Summary = &ports.Summary{Text: "The user shared a long text.", Covers: len(conv.Messages), CreatedAt: now}
	}
	return w.db.Save(ctx, conv)
}

func groupedInt(s string) (int, error) {
	return strconv.Atoi(strings.ReplaceAll(s, ",", ""))
}

func budgetSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	b := &budgetState{}
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*b = budgetState{}
		return ctx, nil
	})
	step(sc, `^the interface estimates "([^"]*)" with "([^"]+)"(?: (truncated|summarized))?$`, func(ctx context.Context, text, name, choice string) error {
		return world().estimateNames(ctx, b, text, choice, name)
	})
	step(sc, `^the interface estimates "([^"]*)" with no attachment$`, func(ctx context.Context, text string) error {
		return world().estimateNames(ctx, b, text, "")
	})
	step(sc, `^the estimate of "([^"]+)" is ([\d,]+) tokens$`, func(name, tokens string) error {
		want, err := groupedInt(tokens)
		if err != nil {
			return err
		}
		if b.err != nil {
			return b.err
		}
		for _, a := range b.estimate.Attachments {
			if a.Name == name {
				if a.Tokens != want {
					return fmt.Errorf("%s is estimated at %d tokens, want %d", name, a.Tokens, want)
				}
				return nil
			}
		}
		return fmt.Errorf("no estimate of %s in %+v", name, b.estimate)
	})
	step(sc, `^the estimate of the message is the tokens of "([^"]+)" and of its text "([^"]*)"$`, func(name, text string) error {
		if b.err != nil {
			return b.err
		}
		if len(b.estimate.Attachments) != 1 || b.estimate.Attachments[0].Name != name {
			return fmt.Errorf("estimate %+v", b.estimate)
		}
		// Each part counts its framing (summary.Estimate): 8 tokens.
		want := b.estimate.Attachments[0].Tokens + len(text)/4 + 2*8
		if b.estimate.Tokens != want {
			return fmt.Errorf("the message is estimated at %d tokens, want %d", b.estimate.Tokens, want)
		}
		return nil
	})
	step(sc, `^the estimated input cost is the tokens of the message at (\d+) per million$`, func(perM int) error {
		e := b.estimate
		if b.err != nil {
			return b.err
		}
		want := float64(e.Tokens) * float64(perM) / 1e6
		if !e.Priced || e.Local || e.Tokens == 0 || math.Abs(e.Cost-want) > 1e-12 {
			return fmt.Errorf("estimate %+v, want a cost of %g", e, want)
		}
		return nil
	})
	step(sc, `^the estimate has no cost$`, func() error {
		if e := b.estimate; b.err != nil || e.Priced || e.Local || e.Cost != 0 || e.Tokens == 0 {
			return fmt.Errorf("estimate %+v (%w)", e, b.err)
		}
		return nil
	})
	step(sc, `^the estimate is free$`, func() error {
		if e := b.estimate; b.err != nil || !e.Priced || !e.Local || e.Cost != 0 || e.Tokens == 0 {
			return fmt.Errorf("estimate %+v (%w)", e, b.err)
		}
		return nil
	})
	step(sc, `^the estimate (warns|does not warn) that the message may exceed the context window$`, func(warns string) error {
		if b.err != nil {
			return b.err
		}
		if e := b.estimate; e.ExceedsWindow != (warns == "warns") {
			return fmt.Errorf("estimate %+v", e)
		}
		return nil
	})
	step(sc, `^the conversation already holds an exchange of about (\d+) tokens(, covered by its summary)?$`, func(ctx context.Context, tokens int, covered string) error {
		return world().holdExchange(ctx, tokens, covered != "")
	})
	step(sc, `^the model's context window is unknown$`, func() {
		world().llm.WithCapabilities(ports.Capabilities{Tools: true})
	})
	step(sc, `^the conversation's model runs locally$`, func(ctx context.Context) error {
		w := world()
		if w.usage == nil {
			w.usage = &textUsage{}
		}
		// The local model is offered: a conversation on a model no longer
		// offered continues with the default one.
		if w.local == nil {
			w.local = llmtest.New()
		}
		conv, err := w.db.Load(ctx, sendConv)
		if err != nil {
			return err
		}
		conv.Provider, conv.Model = localProvider, localModel
		return w.db.Save(ctx, conv)
	})
	step(sc, `^the usage of the answer is the provider's counts: (\d+) input tokens and (\d+) output tokens$`, func(ctx context.Context, in, out int) error {
		w := world()
		if w.sendErr != nil {
			return w.sendErr
		}
		state, err := w.chat.Open(ctx, string(sendConv))
		if err != nil {
			return err
		}
		for i := len(state.Messages) - 1; i >= 0; i-- {
			m := state.Messages[i]
			if m.Role != string(ports.RoleAssistant) {
				continue
			}
			if len(m.Usage) != 1 || m.Usage[0].InputTokens != in || m.Usage[0].OutputTokens != out {
				return fmt.Errorf("usage %+v", m.Usage)
			}
			return nil
		}
		return errors.New("no answer")
	})
}
