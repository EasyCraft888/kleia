package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Steps of an agent written with a model's help (E39-4), on the Sub-agents
// world of background_delegation_steps_test.go (a real settings file and
// the "agents" folder of its configuration folder) and on the models and
// usage of the delegation world (delegation_steps_test.go): the offered
// models are scripted with llmtest, the drafting call plays the script of
// the model's non-assistant requests, and the usage goes to the real
// cost.Tracker over a real SQLite ledger, behind the spy that keeps each
// record. The draft is asked through the settings service as the editor
// asks it (subagent_seam_test.go); the steps read what the model received,
// what the editor gets, the disk, the ledger and the costs screen.

// draftModels are the offered models with the default one of the
// settings: the delegation world's, but the default the scenario sets, or
// none at all.
type draftModels struct {
	delegationModels
	world *agentDraftWorld
}

func (m draftModels) Available() []session.ModelInfo {
	if m.world.noModel {
		return nil
	}
	return m.delegationModels.Available()
}

func (m draftModels) Default() (session.Model, bool) {
	if m.world.noModel {
		return session.Model{}, false
	}
	s, ok := delegation.models[m.world.defaultModel]
	if !ok {
		return m.delegationModels.Default()
	}
	return s.info.Model, true
}

// agentDraftWorld is the state of a drafting scenario.
type agentDraftWorld struct {
	defaultModel string // "provider/model"; empty: the first offered
	noModel      bool   // the settings have no default model
	draft        agentDraft
}

// usage is the tracker of the drafting call, on the delegation world so
// that its usage and budget steps read it.
func (w *agentDraftWorld) usage(ctx context.Context) (session.Usage, error) {
	d := delegation
	if d.usage != nil {
		return d.usage, nil
	}
	ledger, err := openStore(ctx, ":memory:")
	if err != nil {
		return nil, err
	}
	d.ledger, d.conversations = ledger, ledger
	d.tracker, err = cost.NewTracker(ledger, d.settings,
		cost.WithClock(func() time.Time { return delegationNow }), cost.WithNotifier(d))
	if err != nil {
		return nil, fmt.Errorf("tracker: %w", err)
	}
	d.usage = &usageSpy{tracker: d.tracker}
	return d.usage, nil
}

// draftingRequests are the requests the drafting model of id received.
func draftingRequests(id string) ([]ports.Request, error) {
	m, err := delegation.model(id)
	if err != nil {
		return nil, err
	}
	return m.sub.Requests(), nil
}

// requestText is everything a request tells the model: its system prompt
// and the text of its messages.
func requestText(req ports.Request) string {
	parts := []string{req.System}
	for _, m := range req.Messages {
		parts = append(parts, conversation.Text(m))
	}
	return strings.Join(parts, "\n")
}

// onlyDraftingRequest is the one request the drafting model of id received.
func onlyDraftingRequest(id string) (ports.Request, error) {
	reqs, err := draftingRequests(id)
	if err != nil {
		return ports.Request{}, err
	}
	if len(reqs) != 1 {
		return ports.Request{}, fmt.Errorf("the drafting model %s was called %d times, expected once", id, len(reqs))
	}
	return reqs[0], nil
}

func agentDraftSteps(sc *godog.ScenarioContext, settings func() *subAgentSettings) {
	var w *agentDraftWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &agentDraftWorld{}
		return ctx, nil
	})

	step(sc, `^the default model of the settings is "([^"]+)"$`, func(id string) error {
		if _, err := delegation.model(id); err != nil {
			return err
		}
		w.defaultModel, w.noModel = id, false
		return nil
	})
	step(sc, `^the settings have no default model$`, func() { w.noModel = true })
	step(sc, `^the drafting model "([^"]+)" answers:$`, func(id string, doc *godog.DocString) error {
		m, err := delegation.model(id)
		if err != nil {
			return err
		}
		m.sub.Push(llmtest.Text(doc.Content))
		return nil
	})

	// The user's Draft in "Write with help", in the editor of a new agent.
	step(sc, `^the user asks the settings for a draft of the agent described as "([^"]*)"$`, func(ctx context.Context, description string) error {
		s := settings()
		if err := s.withUserAgents(ctx); err != nil {
			return err
		}
		usage, err := w.usage(ctx)
		if err != nil {
			return err
		}
		svc, err := draftingSettingsService(s.store, s.dir, declaredTools, draftModels{delegationModels{delegation}, w}, usage)
		if err != nil {
			return err
		}
		s.service = svc
		w.draft, s.refused = draftSubAgent(ctx, svc, description)
		if errors.Is(s.refused, errAgentDraftNotWired) {
			return s.refused
		}
		return nil
	})

	// What the editor gets.
	step(sc, `^the settings propose the agent:$`, func(table *godog.Table) error {
		want, err := draftOf(table)
		if err != nil {
			return err
		}
		if refused := settings().refused; refused != nil {
			return fmt.Errorf("the settings refuse the draft: %w", refused)
		}
		if !sameDraft(w.draft, want) {
			return fmt.Errorf("the settings propose %+v, expected %+v", w.draft, want)
		}
		return nil
	})

	// What the drafting model received.
	step(sc, `^the drafting model "([^"]+)" was called once, with no tool to call$`, func(id string) error {
		req, err := onlyDraftingRequest(id)
		if err != nil {
			return err
		}
		if len(req.Tools) > 0 {
			names := make([]string, 0, len(req.Tools))
			for _, t := range req.Tools {
				names = append(names, t.Name)
			}
			return fmt.Errorf("the drafting model %s was offered the tools %q, expected none", id, names)
		}
		return nil
	})
	step(sc, `^the drafting model "([^"]+)" was never called$`, func(id string) error {
		reqs, err := draftingRequests(id)
		if err != nil {
			return err
		}
		if len(reqs) > 0 {
			return fmt.Errorf("the drafting model %s was called %d times, expected never", id, len(reqs))
		}
		return nil
	})
	step(sc, `^the drafting model "([^"]+)" received the description "([^"]+)" as the user's message$`, func(id, description string) error {
		req, err := onlyDraftingRequest(id)
		if err != nil {
			return err
		}
		for _, m := range req.Messages {
			if m.Role == ports.RoleUser && strings.Contains(conversation.Text(m), description) {
				return nil
			}
		}
		return fmt.Errorf("no user message of the drafting request holds %q: %q", description, requestText(req))
	})
	step(sc, `^the drafting model "([^"]+)" was told the tools "([^"]+)", each with its description, and never "([^"]+)"$`,
		func(id, list, never string) error {
			req, err := onlyDraftingRequest(id)
			if err != nil {
				return err
			}
			text := requestText(req)
			for _, name := range splitList(list) {
				h, ok := world.handlers[name]
				if !ok {
					return fmt.Errorf("the scenario declares no tool %s", name)
				}
				if !strings.Contains(text, name) || !strings.Contains(text, h.Spec().Description) {
					return fmt.Errorf("the drafting request does not tell the tool %s with its description %q:\n%s", name, h.Spec().Description, text)
				}
			}
			if strings.Contains(text, never) {
				return fmt.Errorf("the drafting request names %s, which a sub-agent never gets:\n%s", never, text)
			}
			return nil
		})
	step(sc, `^the drafting model "([^"]+)" was told the models "([^"]+)"$`, func(id, list string) error {
		req, err := onlyDraftingRequest(id)
		if err != nil {
			return err
		}
		text := requestText(req)
		for _, model := range splitList(list) {
			if !strings.Contains(text, model) {
				return fmt.Errorf("the drafting request does not tell the model %s:\n%s", model, text)
			}
		}
		return nil
	})

	// What the drafting call costs.
	step(sc, `^the usage ledger holds, with no conversation:$`, func(ctx context.Context, table *godog.Table) error {
		d := delegation
		if d.usage == nil {
			return errors.New("no draft was asked")
		}
		calls := map[string]int{}
		for _, r := range d.usage.recorded() {
			if r.conv != "" {
				return fmt.Errorf("the usage of %s/%s is recorded on the conversation %q, expected none", r.provider, r.model, r.conv)
			}
			calls[r.provider+"/"+r.model]++
		}
		rows, err := d.ledger.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupConversationModel})
		if err != nil {
			return fmt.Errorf("ledger: %w", err)
		}
		var got, want []string
		for _, r := range rows {
			got = append(got, fmt.Sprintf("%q | %s | %s | %d | %d | %d | %s",
				r.Key, r.Provider, r.Model, calls[r.Provider+"/"+r.Model], r.InputTokens, r.OutputTokens, amount(r.Cost)))
		}
		for _, row := range table.Rows[1:] {
			c := row.Cells
			want = append(want, fmt.Sprintf("%q | %s | %s | %s | %s | %s | %s",
				"", c[0].Value, c[1].Value, c[2].Value, c[3].Value, c[4].Value, c[5].Value))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("ledger (conversation | provider | model | calls | input | output | cost):\n%s\nexpected:\n%s",
				strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})
	step(sc, `^the costs screen counts ([\d.]+) EUR this month$`, func(ctx context.Context, eur string) error {
		d := delegation
		if d.tracker == nil {
			return errors.New("no draft was asked")
		}
		summary, err := wails.NewCostService(d.tracker, d.conversations, d.settings).Summary(ctx, "")
		if err != nil {
			return fmt.Errorf("costs screen: %w", err)
		}
		raw, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		var screen incScreenJSON
		if err := json.Unmarshal(raw, &screen); err != nil {
			return err
		}
		if amount(screen.Cost) != eur {
			return fmt.Errorf("the costs screen counts %s EUR this month, expected %s", amount(screen.Cost), eur)
		}
		return nil
	})
}
