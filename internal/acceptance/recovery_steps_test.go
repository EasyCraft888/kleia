package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of a failed turn kept in the conversation and resumed (F1-1).
//
// The user drives the conversation through the chat service of the Wails
// boundary (Send, Cancel, Resume, Open), on a session Manager over the real
// SQLite store, the fake LLM of the agent steps and the shared world's core.
// The agent steps' vocabulary is reused: "the model answers in turn" and "the
// model requests … at every turn" script the model, and the checks on the
// model's calls and the tools' runs read the same fake LLM and handlers.
//
// The events of the conversation are kept as the interface receives them
// (wails.NewAgentEvent), and the chat service reads the tools' activity from
// the registry of the session (F1-8, tool_activity_steps_test.go).

// recoveryReference is the reference date of the feature: the session's
// clock, never the real one.
var recoveryReference = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

// recoveryID is the conversation of the scenarios.
const recoveryID = "recovery"

// recoveryWorld is a conversation run by a session Manager, end to end.
type recoveryWorld struct {
	store   *sqlite.Store
	llm     *llmtest.LLM
	manager *session.Manager
	service *wails.ChatService

	// tools is the registry of the session, which the chat service reads the
	// tools' activity from (F1-8).
	tools *registry.Registry

	// resumeErr is what Resume returned (a refusal); nil when it started.
	resumeErr error

	// provider and model are the conversation's own model; "": the default
	// one. toolsOff: the model cannot use tools (F1-8).
	provider, model string
	toolsOff        bool

	mu       sync.Mutex
	streamed strings.Builder    // text streamed since the last action
	events   []wails.AgentEvent // every event, as the interface receives it
}

var recoveryState *recoveryWorld

// setup assembles, on the first action, the store holding the conversation,
// the fake LLM scripted by the agent steps and the session with the shared
// world's core.
func (recovery *recoveryWorld) setup(ctx context.Context) error {
	if recovery.service != nil {
		return nil
	}
	store, err := openStore(ctx, ":memory:")
	if err != nil {
		return err
	}
	recovery.store = store
	saved := ports.Conversation{
		ID: recoveryID, Provider: recovery.provider, Model: recovery.model,
		CreatedAt: recoveryReference, UpdatedAt: recoveryReference,
	}
	if err := store.Save(ctx, saved); err != nil {
		return fmt.Errorf("saving the conversation: %w", err)
	}
	turns := agentState.turns
	if agentState.loopTool != "" {
		// Enough calls for the turn limit, then a fresh budget after Continue.
		for index := range 2*agent.DefaultMaxTurns + 5 {
			turns = append(turns, llmtest.Calls("", llmtest.Call(fmt.Sprintf("loop-%d", index), agentState.loopTool, `{}`)))
		}
	}
	recovery.llm = llmtest.New(turns...)
	if recovery.toolsOff {
		recovery.llm = recovery.llm.WithCapabilities(ports.Capabilities{Images: true, ContextWindow: 200_000})
	}
	// The agent steps' checks ("the model was called", "at turn N, the model
	// receives") read this LLM.
	agentState.llm = recovery.llm
	tools, err := buildRegistry(agent.NewHub(nil))
	if err != nil {
		return err
	}
	manager, err := session.New(session.Deps{
		Store:  store,
		Models: fixedModels{llm: &blockingLLM{LLM: recovery.llm, world: agentState}},
		Tools:  tools,
		Sink:   recovery.record,
		Now:    func() time.Time { return recoveryReference },
	})
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	recovery.manager, recovery.tools = manager, tools
	recovery.service = wails.NewChatService(manager, store, nil, nil, nil, wails.WithToolActivities(tools))
	return nil
}

func (recovery *recoveryWorld) record(id ports.ConversationID, event agent.Event) {
	recovery.mu.Lock()
	defer recovery.mu.Unlock()
	recovery.events = append(recovery.events, wails.NewAgentEvent(id, event))
	if delta, ok := event.(agent.TextDelta); ok {
		recovery.streamed.WriteString(delta.Text)
	}
}

// received returns the events the interface received, in order.
func (recovery *recoveryWorld) received() []wails.AgentEvent {
	recovery.mu.Lock()
	defer recovery.mu.Unlock()
	return slices.Clone(recovery.events)
}

func (recovery *recoveryWorld) resetStream() {
	recovery.mu.Lock()
	defer recovery.mu.Unlock()
	recovery.streamed.Reset()
}

func (recovery *recoveryWorld) streamedText() string {
	recovery.mu.Lock()
	defer recovery.mu.Unlock()
	return recovery.streamed.String()
}

// settle waits for the request of the conversation to end: once it no longer
// runs, the conversation is saved.
func (recovery *recoveryWorld) settle() error {
	for deadline := time.Now().Add(settleLimit); recovery.manager.Running(recoveryID); {
		if time.Now().After(deadline) {
			return errors.New("the request did not end")
		}
		time.Sleep(time.Millisecond)
	}
	return nil
}

// send sends the user's message and waits for the request to end, whatever
// its outcome: the outcome is read from the saved conversation.
func (recovery *recoveryWorld) send(ctx context.Context, text string) error {
	if err := recovery.setup(ctx); err != nil {
		return err
	}
	recovery.resetStream()
	if err := recovery.service.Send(ctx, recoveryID, text, "", nil); err != nil {
		return fmt.Errorf("the message was refused: %w", err)
	}
	return recovery.settle()
}

// sendAndStop sends the message, waits for the model to be blocked in its
// answer, then stops the request as the Stop button does.
func (recovery *recoveryWorld) sendAndStop(ctx context.Context, text string) error {
	if err := recovery.setup(ctx); err != nil {
		return err
	}
	if err := recovery.service.Send(ctx, recoveryID, text, "", nil); err != nil {
		return fmt.Errorf("the message was refused: %w", err)
	}
	select {
	case point := <-agentState.blocked:
		if point != "model" {
			return fmt.Errorf("the loop waits for the %s, not the model", point)
		}
	case <-time.After(waitTimeout):
		return errors.New("the model never waited for a cancellation")
	}
	if !recovery.service.Cancel(recoveryID) {
		return errors.New("nothing to stop")
	}
	return recovery.settle()
}

// resume is the Retry (or Continue) action of the failed turn.
func (recovery *recoveryWorld) resume(ctx context.Context) error {
	if recovery.service == nil {
		return errors.New("no message sent")
	}
	recovery.resetStream()
	// A refusal is the outcome the checks read, not a failed step.
	if recovery.resumeErr = recovery.service.Resume(ctx, recoveryID); recovery.resumeErr == nil {
		return recovery.settle()
	}
	return nil
}

func (recovery *recoveryWorld) saved(ctx context.Context) (ports.Conversation, error) {
	if recovery.store == nil {
		return ports.Conversation{}, errors.New("no message sent")
	}
	return recovery.store.Load(ctx, recoveryID) //nolint:wrapcheck // the adapter's own errors
}

// describeSaved lists the saved messages as "author | origin | content".
func describeSaved(messages []ports.Message) []string {
	described := make([]string, 0, len(messages))
	for _, message := range messages {
		described = append(described, fmt.Sprintf("%s | %s | %s", roleWords[message.Role], originWords[message.Origin], render(message)))
	}
	return described
}

// retryAfterError is a provider's answer asking to wait before retrying
// (Retry-After): it carries the delay as ports.RetryHint asks for it.
type retryAfterError struct {
	delay time.Duration
}

func (hint retryAfterError) Error() string {
	return "429 Too Many Requests, retry after " + hint.delay.String()
}

func (hint retryAfterError) RetryAfter() (time.Duration, bool) {
	return hint.delay, true
}

// failureMarkers counts the failure markers of messages.
func failureMarkers(messages []ports.Message) int {
	count := 0
	for _, message := range messages {
		for _, part := range message.Parts {
			if _, ok := part.(ports.TurnFailurePart); ok {
				count++
			}
		}
	}
	return count
}

func initRecovery(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		recoveryState = &recoveryWorld{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		recovery := recoveryState
		if recovery.manager != nil {
			recovery.manager.Cancel(recoveryID)
			_ = recovery.settle()
		}
		if recovery.store != nil {
			_ = recovery.store.Close()
		}
		return ctx, nil
	})

	// The model's provider fails with a named cause (F1-2): the error an
	// adapter emits, a ports.ModelError wrapping one of the ports.ErrModel*
	// sentinels, with the delay asked for when the provider sent one. A
	// timeout (F1-3) is the error the model client gives when the provider
	// sent nothing in time; the model may then answer the retry.
	step(sc, `^the provider "([^"]+)" fails because (it refuses the key|it cannot be reached|it sends nothing in time|it limits requests and asks to wait (\d+) seconds|it limits requests without saying how long)(?:, then answers "([^"]*)")?$`,
		func(provider, cause, seconds, answer string) error {
			var failure error
			switch {
			case cause == "it refuses the key":
				failure = ports.ErrModelUnauthorized
			case cause == "it cannot be reached":
				failure = fmt.Errorf("%w: %w", ports.ErrModelUnreachable, errors.New("connection refused"))
			case cause == "it sends nothing in time":
				failure = fmt.Errorf("%w: %w", ports.ErrModelUnreachable, ports.ErrModelTimeout)
			case seconds != "":
				delay, err := time.ParseDuration(seconds + "s")
				if err != nil {
					return fmt.Errorf("delay %q: %w", seconds, err)
				}
				failure = fmt.Errorf("%w: %w", ports.ErrModelRateLimited, retryAfterError{delay: delay})
			default:
				failure = fmt.Errorf("%w: %w", ports.ErrModelRateLimited, errors.New("429 Too Many Requests"))
			}
			agentState.turns = []llmtest.Turn{{Events: []ports.Event{
				ports.Failure{Err: &ports.ModelError{Provider: provider, Err: failure}},
			}}}
			if answer != "" {
				agentState.turns = append(agentState.turns, llmtest.Text(answer))
			}
			return nil
		})

	// Actions.
	step(sc, `^the user (?:sends|sent) "([^"]*)" in the conversation$`, func(ctx context.Context, text string) error {
		return recoveryState.send(ctx, text)
	})
	step(sc, `^the user sends "([^"]*)" in the conversation, then stops it during the model's answer$`,
		func(ctx context.Context, text string) error {
			return recoveryState.sendAndStop(ctx, text)
		})
	step(sc, `^the user (?:retries|continues) the failed turn$`, func(ctx context.Context) error {
		return recoveryState.resume(ctx)
	})

	// Checks: the saved conversation.
	step(sc, `^the saved conversation contains, in order:$`, func(ctx context.Context, table *godog.Table) error {
		conversation, err := recoveryState.saved(ctx)
		if err != nil {
			return err
		}
		want := make([]string, 0, len(table.Rows)-1)
		for _, row := range table.Rows[1:] {
			want = append(want, fmt.Sprintf("%s | %s | %s", row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value))
		}
		if got := describeSaved(conversation.Messages); !slices.Equal(got, want) {
			return fmt.Errorf("saved history:\n  %s\nexpected:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
		}
		return nil
	})
	step(sc, `^the last message of the saved conversation is "([^"]*)"$`, func(ctx context.Context, content string) error {
		conversation, err := recoveryState.saved(ctx)
		if err != nil {
			return err
		}
		if len(conversation.Messages) == 0 {
			return errors.New("the saved conversation has no message")
		}
		last := conversation.Messages[len(conversation.Messages)-1]
		if got := render(last); last.Role != ports.RoleAssistant || got != content {
			return fmt.Errorf("last saved message: %s %q, expected the assistant's %q", roleWords[last.Role], got, content)
		}
		return nil
	})
	step(sc, `^the saved conversation holds (\d+) failure markers?$`, func(ctx context.Context, count int) error {
		conversation, err := recoveryState.saved(ctx)
		if err != nil {
			return err
		}
		if got := failureMarkers(conversation.Messages); got != count {
			return fmt.Errorf("%d failure marker(s) saved, expected %d", got, count)
		}
		return nil
	})
	step(sc, `^reopened, the conversation shows the failure "([^"]*)" on its last answer$`, func(ctx context.Context, content string) error {
		recovery := recoveryState
		if recovery.service == nil {
			return errors.New("no message sent")
		}
		opened, err := recovery.service.Open(ctx, recoveryID)
		if err != nil {
			return fmt.Errorf("reopening: %w", err)
		}
		if len(opened.Messages) == 0 {
			return errors.New("the reopened conversation shows no message")
		}
		last := opened.Messages[len(opened.Messages)-1]
		if last.Role != "assistant" || last.Failure == nil {
			return fmt.Errorf("last message shown: %+v, expected an assistant answer with a failure", last)
		}
		if got := failureText(string(last.Failure.Code), last.Failure.Params); got != content {
			return fmt.Errorf("failure shown: %q, expected %q", got, content)
		}
		if last.Text != "" {
			return fmt.Errorf("the failed answer shows the text %q, expected none", last.Text)
		}
		return nil
	})

	// Checks: the model.
	step(sc, `^no request to the model carried a failure marker$`, func() error {
		if recoveryState.llm == nil {
			return errors.New("no message sent")
		}
		for index, request := range recoveryState.llm.Requests() {
			if count := failureMarkers(request.Messages); count > 0 {
				return fmt.Errorf("request %d carried %d failure marker(s)", index+1, count)
			}
		}
		return nil
	})
	step(sc, `^at turn (\d+), the model receives the (\d+) earlier tool results$`, func(turn, count int) error {
		request, err := agentState.request(turn)
		if err != nil {
			return err
		}
		results := 0
		for _, message := range request.Messages {
			for _, part := range message.Parts {
				if _, ok := part.(ports.ToolResultPart); ok {
					results++
				}
			}
		}
		if results != count {
			return fmt.Errorf("the request of turn %d carries %d tool result(s), expected %d", turn, results, count)
		}
		return nil
	})

	// Checks: the retry.
	step(sc, `^the retry streams "([^"]*)"$`, func(text string) error {
		if err := recoveryState.resumeErr; err != nil {
			return fmt.Errorf("the retry was refused: %w", err)
		}
		if got := recoveryState.streamedText(); got != text {
			return fmt.Errorf("the retry streamed %q, expected %q", got, text)
		}
		return nil
	})
	step(sc, `^the retry is refused with the error code "([^"]+)"$`, func(code string) error {
		got := wails.Classify(recoveryState.resumeErr)
		if got == nil || string(got.Code) != code {
			return fmt.Errorf("%s, expected a refusal with the code %q", outcomeText(recoveryState.resumeErr), code)
		}
		return nil
	})
}
