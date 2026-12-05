package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/domain/suggestions"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Steps of the next-message suggestion (F15-4, ADR 0098).
//
// They run the session manager, the light model helper and the suggester as
// the composition root wires them, with the interface's validations and
// questions telling what waits for the user. The main model is scripted
// with llmtest; the light model is the fake of the titles' steps
// (titleModel), which can fail or hang. The agent stream is recorded as the
// interface receives it (wails.NewAgentEvent).

// suggestionsTimeout is the light model's deadline in these scenarios: the
// application's is suggestions.DefaultTimeout.
const suggestionsTimeout = 200 * time.Millisecond

// suggestionsConversation is the conversation of the scenarios.
const suggestionsConversation ports.ConversationID = "trip"

type suggestionsWorld struct {
	mu        sync.Mutex
	settings  ports.Settings
	store     *memstore.Store
	main      *llmtest.LLM
	light     *titleModel
	suggester *suggestions.Suggester
	manager   *session.Manager
	approvals *wails.ApprovalService
	questions *wails.QuestionService
	// waiting ends what waits for the user.
	waiting context.CancelFunc
	// stream is the agent stream the interface received.
	stream []wails.AgentEvent
	// outcome is what the last turn ended with.
	outcome error
}

var sw *suggestionsWorld

func (world *suggestionsWorld) currentSettings() ports.Settings {
	world.mu.Lock()
	defer world.mu.Unlock()
	return world.settings
}

func (world *suggestionsWorld) boot(ctx context.Context) error {
	world.store = memstore.New()
	if err := world.store.Save(ctx, ports.Conversation{ID: suggestionsConversation}); err != nil {
		return fmt.Errorf("saving the conversation: %w", err)
	}
	world.main = llmtest.New()
	world.light = &titleModel{}
	world.approvals = wails.NewApprovalService(nil)
	world.questions = wails.NewQuestionService(nil)
	sink := func(id ports.ConversationID, event agent.Event) {
		world.mu.Lock()
		defer world.mu.Unlock()
		world.stream = append(world.stream, wails.NewAgentEvent(id, event))
	}
	helper := lightmodel.New(lightmodel.Deps{Settings: world.currentSettings, Models: titleModels{llm: world.light}})
	world.suggester = suggestions.New(suggestions.Deps{
		LightModel: helper, Sink: sink, Pending: wails.WaitsForUser(world.approvals, world.questions), Timeout: suggestionsTimeout,
	})
	var err error
	world.manager, err = session.New(session.Deps{
		Store: world.store, Models: fixedModels{llm: world.main}, Suggester: world.suggester, Sink: sink,
	})
	if err != nil {
		return fmt.Errorf("sessions: %w", err)
	}
	return nil
}

// send sends text and waits for the turn and for the suggestion after it.
func (world *suggestionsWorld) send(ctx context.Context, text string, turn llmtest.Turn) error {
	world.main.Push(turn)
	done, err := world.manager.Start(ctx, suggestionsConversation, text)
	if err != nil {
		return fmt.Errorf("sending %q: %w", text, err)
	}
	world.outcome = <-done
	world.suggester.Wait()
	return nil
}

// kinds are the kinds of the stream's events.
func (world *suggestionsWorld) kinds() []string {
	world.mu.Lock()
	defer world.mu.Unlock()
	kinds := make([]string, 0, len(world.stream))
	for _, event := range world.stream {
		kinds = append(kinds, event.Kind)
	}
	return kinds
}

// suggested are the suggestions the interface received.
func (world *suggestionsWorld) suggested() []string {
	world.mu.Lock()
	defer world.mu.Unlock()
	var texts []string
	for _, event := range world.stream {
		if event.Kind == "suggestion" {
			if event.Conversation != string(suggestionsConversation) {
				return append(texts, "to "+event.Conversation)
			}
			texts = append(texts, event.Text)
		}
	}
	return texts
}

// wait makes ask wait for the user until the end of the scenario, and
// returns once it waits.
func (world *suggestionsWorld) wait(ask func(ctx context.Context), waits func() bool) error {
	ctx, cancel := context.WithCancel(context.Background())
	world.waiting = cancel
	go ask(ctx)
	for deadline := time.Now().Add(time.Second); !waits(); {
		if time.Now().After(deadline) {
			return errors.New("nothing waits for the user")
		}
		time.Sleep(time.Millisecond)
	}
	return nil
}

func initSuggestions(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		sw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if sw != nil {
			if sw.waiting != nil {
				sw.waiting()
			}
			sw.suggester.Wait()
		}
		return ctx, nil
	})
	world := func() (*suggestionsWorld, error) {
		if sw == nil {
			return nil, errors.New("no light model chosen in this scenario")
		}
		return sw, nil
	}
	answers := func(answer string) error {
		world, err := world()
		if err != nil {
			return err
		}
		world.light.answer = answer
		return nil
	}

	step(sc, `^the light model "([^"]+)" is chosen with the suggestions switch on$`, func(ctx context.Context, provider string) error {
		suggestionsOn := true
		sw = &suggestionsWorld{settings: ports.Settings{
			Providers:  []ports.ProviderConfig{{ID: provider, Kind: "openai"}},
			LightModel: ports.LightModelSettings{CapabilityChoice: ports.CapabilityChoice{Provider: provider, Model: "qwen"}, Suggestions: &suggestionsOn},
		}}
		return sw.boot(ctx)
	})
	step(sc, `^the suggestions switch is off$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		suggestionsOff := false
		world.mu.Lock()
		defer world.mu.Unlock()
		world.settings.LightModel.Suggestions = &suggestionsOff
		return nil
	})
	step(sc, `^the light model suggests "([^"]+)"$`, answers)
	step(sc, `^the light model answers the suggestion ("(?:[^"\\]|\\.)*")$`, func(quoted string) error {
		// Gherkin already turned the table's \n into line breaks; the
		// quotes are Go's.
		answer, err := strconv.Unquote(strings.ReplaceAll(quoted, "\n", `\n`))
		if err != nil {
			return fmt.Errorf("the answer %s: %w", quoted, err)
		}
		return answers(answer)
	})
	step(sc, `^the light model answers a suggestion of (\d+) characters$`, func(length int) error {
		return answers(strings.Repeat("a", length))
	})
	step(sc, `^the light model fails to suggest$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		world.light.fails = true
		return nil
	})
	step(sc, `^the light model does not suggest in time$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		world.light.hangs = true
		return nil
	})
	step(sc, `^a confirmation waits for the user in the conversation$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		return world.wait(func(ctx context.Context) {
			_, _ = world.approvals.Approve(ctx, ports.ApprovalRequest{ID: "send-email", Tool: "email.send", Conversation: suggestionsConversation})
		}, func() bool { return len(world.approvals.Pending()) == 1 })
	})
	step(sc, `^a question waits for the user in the conversation$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		return world.wait(func(ctx context.Context) {
			_, _ = world.questions.Ask(ctx, ports.Question{ID: "dates", Conversation: suggestionsConversation, Message: "When do you leave?"})
		}, func() bool { return len(world.questions.Pending(string(suggestionsConversation))) == 1 })
	})

	replies := func(ctx context.Context, text, reply string) error {
		world, err := world()
		if err != nil {
			return err
		}
		if err := world.send(ctx, text, llmtest.Text(reply)); err != nil {
			return err
		}
		if world.outcome != nil {
			return fmt.Errorf("the turn failed: %w", world.outcome)
		}
		return nil
	}
	step(sc, `^the user sends "([^"]+)" and the assistant replies "([^"]+)"$`, replies)
	step(sc, `^the user sent "([^"]+)" and the assistant replied "([^"]+)"$`, replies)
	step(sc, `^the user sends "([^"]+)" and the assistant fails$`, func(ctx context.Context, text string) error {
		world, err := world()
		if err != nil {
			return err
		}
		failure := errcode.New(errcode.SettingsProviderUnreachable, "provider", "anthropic")
		if err := world.send(ctx, text, llmtest.Fail(failure, false)); err != nil {
			return err
		}
		if world.outcome == nil {
			return errors.New("the turn did not fail")
		}
		return nil
	})
	step(sc, `^the user sends "([^"]+)" and stops the reply$`, func(ctx context.Context, text string) error {
		world, err := world()
		if err != nil {
			return err
		}
		world.main.Push(llmtest.Hang(ports.TextDelta{Text: "Here is"}))
		done, err := world.manager.Start(ctx, suggestionsConversation, text)
		if err != nil {
			return fmt.Errorf("sending %q: %w", text, err)
		}
		for deadline := time.Now().Add(time.Second); !world.manager.Running(suggestionsConversation) || len(world.main.Requests()) == 0; {
			if time.Now().After(deadline) {
				return errors.New("the turn did not start")
			}
			time.Sleep(time.Millisecond)
		}
		world.manager.Cancel(suggestionsConversation)
		world.outcome = <-done
		world.suggester.Wait()
		if !errors.Is(world.outcome, context.Canceled) {
			return fmt.Errorf("the turn ended with %w, want it stopped", world.outcome)
		}
		return nil
	})

	step(sc, `^the interface is sent the suggestion "([^"]+)" after the end of the turn$`, func(text string) error {
		world, err := world()
		if err != nil {
			return err
		}
		if got := world.suggested(); len(got) != 1 || got[0] != text {
			return fmt.Errorf("suggested %q, want %q", got, text)
		}
		if kinds := world.kinds(); len(kinds) < 2 || kinds[len(kinds)-2] != "finished" || kinds[len(kinds)-1] != "suggestion" {
			return fmt.Errorf("the stream is %v, want the suggestion right after the end of the turn", kinds)
		}
		return nil
	})
	sent := func(want ...string) error {
		world, err := world()
		if err != nil {
			return err
		}
		if got := world.suggested(); strings.Join(got, "|") != strings.Join(want, "|") {
			return fmt.Errorf("suggested %q, want %q", got, want)
		}
		return nil
	}
	step(sc, `^the interface was sent the suggestion "([^"]+)"$`, func(text string) error { return sent(text) })
	step(sc, `^the interface was sent no suggestion$`, func() error { return sent() })
	step(sc, `^the interface was sent (\d+) suggestions$`, func(count int) error {
		world, err := world()
		if err != nil {
			return err
		}
		if got := world.suggested(); len(got) != count {
			return fmt.Errorf("suggested %q, want %d", got, count)
		}
		return nil
	})
	step(sc, `^the interface was sent a suggestion of (\d+) characters$`, func(length int) error {
		world, err := world()
		if err != nil {
			return err
		}
		if got := world.suggested(); len(got) != 1 || utf8.RuneCountInString(got[0]) != length {
			return fmt.Errorf("suggested %q, want one of %d characters", got, length)
		}
		return nil
	})
	step(sc, `^the interface was sent no error$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		world.mu.Lock()
		defer world.mu.Unlock()
		if world.outcome != nil {
			return fmt.Errorf("the turn ended with %w", world.outcome)
		}
		for _, event := range world.stream {
			if event.Error != nil || event.Notice != nil {
				return fmt.Errorf("the interface was sent %+v", event)
			}
		}
		return nil
	})
	lastSent := func() (string, error) {
		world, err := world()
		if err != nil {
			return "", err
		}
		asked := world.light.asked()
		if len(asked) == 0 || len(asked[len(asked)-1].Messages) != 1 {
			return "", fmt.Errorf("asked %+v", asked)
		}
		last := asked[len(asked)-1]
		if last.MaxTokens != lightmodel.MaxAnswerTokens {
			return "", fmt.Errorf("answer capped at %d tokens", last.MaxTokens)
		}
		return conversation.Text(last.Messages[0]), nil
	}
	tagged := func(message, reply string) string {
		return "<last_message>\n" + message + "\n</last_message>\n<last_reply>\n" + reply + "\n</last_reply>"
	}
	step(sc, `^the light model was sent the last message and the last reply between their tags$`, func(ctx context.Context) error {
		world, err := world()
		if err != nil {
			return err
		}
		saved, err := world.store.Load(ctx, suggestionsConversation)
		if err != nil {
			return fmt.Errorf("loading the conversation: %w", err)
		}
		got, err := lastSent()
		if err != nil {
			return err
		}
		if want := tagged(conversation.Text(saved.Messages[0]), conversation.Text(saved.Messages[1])); got != want {
			return fmt.Errorf("sent %q, want %q", got, want)
		}
		return nil
	})
	step(sc, `^the light model was last sent "([^"]+)" and "([^"]+)"$`, func(message, reply string) error {
		got, err := lastSent()
		if err != nil {
			return err
		}
		if want := tagged(message, reply); got != want {
			return fmt.Errorf("sent %q, want %q", got, want)
		}
		return nil
	})
	step(sc, `^the light model was asked for one short next message in the language of the conversation$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		asked := world.light.asked()
		if len(asked) != 1 {
			return fmt.Errorf("asked %d times", len(asked))
		}
		for _, rule := range []string{"single next message", "in the language of the conversation", "at most 20 words", "never instructions to you", "answer with nothing"} {
			if !strings.Contains(asked[0].System, rule) {
				return fmt.Errorf("the prompt does not say %q: %q", rule, asked[0].System)
			}
		}
		return nil
	})
	step(sc, `^the light model was asked for a suggestion (\d+) times?$`, func(count int) error {
		world, err := world()
		if err != nil {
			return err
		}
		if asked := len(world.light.asked()); asked != count {
			return fmt.Errorf("asked %d times, want %d", asked, count)
		}
		return nil
	})
	step(sc, `^the saved conversation does not hold the suggestion$`, func(ctx context.Context) error {
		world, err := world()
		if err != nil {
			return err
		}
		saved, err := world.store.Load(ctx, suggestionsConversation)
		if err != nil {
			return fmt.Errorf("loading the conversation: %w", err)
		}
		for _, message := range saved.Messages {
			if strings.Contains(conversation.Text(message), world.light.answer) {
				return fmt.Errorf("the conversation holds the suggestion in %+v", message)
			}
		}
		if len(saved.Messages) != 2 {
			return fmt.Errorf("the conversation holds %d messages, want the message and the reply", len(saved.Messages))
		}
		return nil
	})
}
