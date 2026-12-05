package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/domain/titles"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Steps of the titles written by the light model (F15-5, ADR 0098).
//
// They run the session manager, the history switch over a real SQLite
// database and the in-memory store, the conversation service the interface
// calls to rename and list, the light model helper and the titler, as the
// composition root wires them. The main model is scripted with llmtest; the
// light model is a fake that can fail, hang, or let the user rename the
// conversation before it answers.

// titlesTimeout bounds the light model's answer in these scenarios: the
// application's is lightmodel.DefaultTimeout.
const titlesTimeout = 200 * time.Millisecond

type titlesWorld struct {
	mu       sync.Mutex
	settings ports.Settings
	store    *sqlite.Store
	hist     *history.History
	service  *wails.ConversationService
	main     *gatedModel
	light    *titleModel
	titler   *titles.Titler
	manager  *session.Manager
	id       ports.ConversationID
	// outcome is what the last turn ended with.
	outcome error
	// failures are the failures the interface was sent.
	failures []error
	// titled are the titles listed each time the titler told the interface
	// the conversations changed.
	titled []string
}

var tw *titlesWorld

// titleModel is the light model: it answers answer, fails, or hangs until
// its caller gives up; beforeAnswer runs once asked, before it answers.
type titleModel struct {
	mu           sync.Mutex
	answer       string
	fails        bool
	hangs        bool
	beforeAnswer func(ctx context.Context)
	requests     []ports.Request
}

func (model *titleModel) Capabilities() ports.Capabilities { return ports.Capabilities{} }

func (model *titleModel) Complete(ctx context.Context, request ports.Request) (<-chan ports.Event, error) {
	model.mu.Lock()
	model.requests = append(model.requests, request)
	answer, fails, hangs, beforeAnswer := model.answer, model.fails, model.hangs, model.beforeAnswer
	model.mu.Unlock()
	if beforeAnswer != nil {
		beforeAnswer(ctx)
	}
	if fails {
		return nil, errcode.New(errcode.SettingsProviderUnreachable, "provider", "lmstudio")
	}
	events := make(chan ports.Event, 2)
	go func() {
		defer close(events)
		if hangs {
			<-ctx.Done()
			return
		}
		events <- ports.TextDelta{Text: answer}
		events <- ports.Done{Reason: ports.StopEndTurn}
	}()
	return events, nil
}

func (model *titleModel) asked() []ports.Request {
	model.mu.Lock()
	defer model.mu.Unlock()
	return slices.Clone(model.requests)
}

// gatedModel is the main model: once given a gate, its next call waits
// for the gate to open, after telling entered.
type gatedModel struct {
	*llmtest.LLM
	mu      sync.Mutex
	gate    chan struct{}
	entered chan struct{}
}

func (model *gatedModel) Complete(ctx context.Context, request ports.Request) (<-chan ports.Event, error) {
	model.mu.Lock()
	gate, entered := model.gate, model.entered
	model.gate, model.entered = nil, nil
	model.mu.Unlock()
	if gate != nil {
		close(entered)
		select {
		case <-gate:
		case <-ctx.Done():
		}
	}
	return model.LLM.Complete(ctx, request) //nolint:wrapcheck // the fake's own error
}

// hold makes the next call wait for the returned gate; entered is closed
// once the call waits.
func (model *gatedModel) hold() (gate, entered chan struct{}) {
	model.mu.Lock()
	defer model.mu.Unlock()
	model.gate, model.entered = make(chan struct{}), make(chan struct{})
	return model.gate, model.entered
}

// titleModels serves the light model for every provider.
type titleModels struct{ llm ports.LLM }

func (models titleModels) LLM(string, string) (ports.LLM, error) { return models.llm, nil }

func (world *titlesWorld) currentSettings() ports.Settings {
	world.mu.Lock()
	defer world.mu.Unlock()
	return world.settings
}

func (world *titlesWorld) boot(ctx context.Context) error {
	store, err := openStore(ctx, ":memory:")
	if err != nil {
		return err
	}
	world.store = store
	world.hist, err = history.New(history.Deps{Persisted: store, Memory: memstore.New(), Mode: incognito.New(world.currentSettings)})
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	world.service = wails.NewConversationServiceWithOpener(world.hist, nil, world.hist.Open)
	world.main = &gatedModel{LLM: llmtest.New()}
	world.light = &titleModel{}
	helper := lightmodel.New(lightmodel.Deps{Settings: world.currentSettings, Models: titleModels{llm: world.light}})
	world.titler = titles.New(titles.Deps{
		LightModel: helper, Store: world.hist, InMemory: world.hist.IsIncognito, Timeout: titlesTimeout,
		Changed: func(id ports.ConversationID) {
			listed, _ := world.service.List(context.Background())
			world.mu.Lock()
			defer world.mu.Unlock()
			for _, summary := range listed {
				if summary.ID == string(id) {
					world.titled = append(world.titled, summary.Title)
				}
			}
		},
	})
	world.manager, err = session.New(session.Deps{
		Store: world.hist, Models: fixedModels{llm: world.main}, Titler: world.titler,
		Sink: func(_ ports.ConversationID, event agent.Event) {
			if finished, ok := event.(agent.Finished); ok && finished.Err != nil {
				world.mu.Lock()
				world.failures = append(world.failures, finished.Err)
				world.mu.Unlock()
			}
		},
	})
	if err != nil {
		return fmt.Errorf("sessions: %w", err)
	}
	return nil
}

// conversation is the conversation of the scenario, opened at its first
// message.
func (world *titlesWorld) conversation(ctx context.Context) (ports.ConversationID, error) {
	if world.id != "" {
		return world.id, nil
	}
	id, err := world.hist.Open(ctx)
	if err != nil {
		return "", fmt.Errorf("opening a conversation: %w", err)
	}
	world.id = id
	return id, nil
}

// send sends text and waits for the turn and for the title written after it.
func (world *titlesWorld) send(ctx context.Context, text string, turn llmtest.Turn) error {
	id, err := world.conversation(ctx)
	if err != nil {
		return err
	}
	world.main.Push(turn)
	done, err := world.manager.Start(ctx, id, text)
	if err != nil {
		return fmt.Errorf("sending %q: %w", text, err)
	}
	world.outcome = <-done
	world.titler.Wait()
	return nil
}

func (world *titlesWorld) rename(ctx context.Context, title string) {
	if err := world.service.Rename(ctx, string(world.id), title); err != nil {
		world.mu.Lock()
		world.failures = append(world.failures, err)
		world.mu.Unlock()
	}
}

func initTitles(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		tw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if tw != nil && tw.store != nil {
			tw.titler.Wait()
			_ = tw.store.Close()
		}
		return ctx, nil
	})
	world := func() (*titlesWorld, error) {
		if tw == nil {
			return nil, errors.New("no light model chosen in this scenario")
		}
		return tw, nil
	}

	step(sc, `^the light model "([^"]+)" is chosen with the titles switch on$`, func(ctx context.Context, provider string) error {
		titlesOn := true
		tw = &titlesWorld{settings: ports.Settings{
			Providers:  []ports.ProviderConfig{{ID: provider, Kind: "openai"}},
			LightModel: ports.LightModelSettings{CapabilityChoice: ports.CapabilityChoice{Provider: provider, Model: "qwen"}, Titles: &titlesOn},
			Incognito:  ports.IncognitoSettings{AuditLog: true, History: true, Logs: true},
		}}
		return tw.boot(ctx)
	})
	step(sc, `^the titles switch is off$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		titlesOff := false
		world.mu.Lock()
		defer world.mu.Unlock()
		world.settings.LightModel.Titles = &titlesOff
		return nil
	})
	step(sc, `^incognito is on with the history switch$`, func(ctx context.Context) error {
		world, err := world()
		if err != nil {
			return err
		}
		if err := world.hist.Activate(ctx); err != nil {
			return fmt.Errorf("incognito: %w", err)
		}
		world.id = world.hist.Current()
		return nil
	})
	step(sc, `^the light model writes the title "([^"]+)"$`, func(title string) error {
		world, err := world()
		if err != nil {
			return err
		}
		world.light.answer = title
		return nil
	})
	step(sc, `^the light model answers ("(?:[^"\\]|\\.)*")$`, func(quoted string) error {
		world, err := world()
		if err != nil {
			return err
		}
		// Gherkin already turned the table's \n into line breaks; the
		// quotes are Go's.
		answer, err := strconv.Unquote(strings.ReplaceAll(quoted, "\n", `\n`))
		if err != nil {
			return fmt.Errorf("the answer %s: %w", quoted, err)
		}
		world.light.answer = answer
		return nil
	})
	step(sc, `^the light model writes the title "([^"]+)" once the user renamed the conversation "([^"]+)"$`, func(title, renamed string) error {
		world, err := world()
		if err != nil {
			return err
		}
		world.light.answer = title
		world.light.beforeAnswer = func(ctx context.Context) { world.rename(context.WithoutCancel(ctx), renamed) }
		return nil
	})
	step(sc, `^the light model fails$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		world.light.fails = true
		return nil
	})
	step(sc, `^the light model does not answer in time$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		world.light.hangs = true
		return nil
	})

	sends := func(ctx context.Context, text, answer string) error {
		world, err := world()
		if err != nil {
			return err
		}
		if err := world.send(ctx, text, llmtest.Text(answer)); err != nil {
			return err
		}
		if world.outcome != nil {
			return fmt.Errorf("the turn failed: %w", world.outcome)
		}
		return nil
	}
	step(sc, `^the user sends "([^"]+)" and the model answers "([^"]+)"$`, sends)
	step(sc, `^the user sent "([^"]+)" and the model answered "([^"]+)"$`, sends)
	step(sc, `^the user sends "([^"]+)" and the model fails$`, func(ctx context.Context, text string) error {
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
	// waitRunning waits for the turn to be under way, the model answering.
	waitRunning := func(world *titlesWorld) error {
		for deadline := time.Now().Add(time.Second); !world.manager.Running(world.id) || len(world.main.Requests()) == 0; {
			if time.Now().After(deadline) {
				return errors.New("the turn did not start")
			}
			time.Sleep(time.Millisecond)
		}
		return nil
	}
	step(sc, `^the user sends "([^"]+)" and stops the answer$`, func(ctx context.Context, text string) error {
		world, err := world()
		if err != nil {
			return err
		}
		id, err := world.conversation(ctx)
		if err != nil {
			return err
		}
		world.main.Push(llmtest.Hang(ports.TextDelta{Text: "Here is"}))
		done, err := world.manager.Start(ctx, id, text)
		if err != nil {
			return fmt.Errorf("sending %q: %w", text, err)
		}
		if err := waitRunning(world); err != nil {
			return err
		}
		world.manager.Cancel(id)
		world.outcome = <-done
		world.titler.Wait()
		if !errors.Is(world.outcome, context.Canceled) {
			return fmt.Errorf("the turn ended with %w, want it stopped", world.outcome)
		}
		return nil
	})
	step(sc, `^the user sends "([^"]+)", renames the conversation "([^"]+)" while the model answers, and the model answers "([^"]+)"$`, func(ctx context.Context, text, renamed, answer string) error {
		world, err := world()
		if err != nil {
			return err
		}
		id, err := world.conversation(ctx)
		if err != nil {
			return err
		}
		// The model answers once the user renamed the conversation.
		world.main.Push(llmtest.Text(answer))
		release, entered := world.main.hold()
		done, err := world.manager.Start(ctx, id, text)
		if err != nil {
			return fmt.Errorf("sending %q: %w", text, err)
		}
		select {
		case <-entered:
		case <-time.After(time.Second):
			return errors.New("the turn did not start")
		}
		world.rename(ctx, renamed)
		close(release)
		world.outcome = <-done
		world.titler.Wait()
		if world.outcome != nil {
			return fmt.Errorf("the turn failed: %w", world.outcome)
		}
		return nil
	})

	step(sc, `^the conversation's title is "([^"]+)"$`, func(ctx context.Context, title string) error {
		world, err := world()
		if err != nil {
			return err
		}
		saved, err := world.hist.Load(ctx, world.id)
		if err != nil {
			return fmt.Errorf("loading the conversation: %w", err)
		}
		if saved.Title != title {
			return fmt.Errorf("titled %q, want %q", saved.Title, title)
		}
		return nil
	})
	step(sc, `^the conversation list shows "([^"]+)"$`, func(ctx context.Context, title string) error {
		world, err := world()
		if err != nil {
			return err
		}
		listed, err := world.service.List(ctx)
		if err != nil {
			return fmt.Errorf("listing: %w", err)
		}
		for _, summary := range listed {
			if summary.ID == string(world.id) && summary.Title == title {
				return nil
			}
		}
		return fmt.Errorf("the list shows %+v, not %q", listed, title)
	})
	step(sc, `^the interface was told the conversations changed after the title was saved$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		world.mu.Lock()
		defer world.mu.Unlock()
		if len(world.titled) != 1 || world.titled[0] != world.light.answer {
			return fmt.Errorf("told with the titles %q listed, want once with %q", world.titled, world.light.answer)
		}
		return nil
	})
	step(sc, `^the light model was sent the first message and the reply between their tags$`, func(ctx context.Context) error {
		world, err := world()
		if err != nil {
			return err
		}
		saved, err := world.hist.Load(ctx, world.id)
		if err != nil {
			return fmt.Errorf("loading the conversation: %w", err)
		}
		asked := world.light.asked()
		if len(asked) != 1 || len(asked[0].Messages) != 1 {
			return fmt.Errorf("asked %+v", asked)
		}
		sent := asked[0].Messages[0]
		want := "<first_message>\n" + conversation.Text(saved.Messages[0]) + "\n</first_message>\n<first_reply>\n" + conversation.Text(saved.Messages[1]) + "\n</first_reply>"
		if sent.Role != ports.RoleUser || conversation.Text(sent) != want {
			return fmt.Errorf("sent %q, want %q", conversation.Text(sent), want)
		}
		if asked[0].MaxTokens != lightmodel.MaxAnswerTokens {
			return fmt.Errorf("answer capped at %d tokens", asked[0].MaxTokens)
		}
		return nil
	})
	step(sc, `^the light model was asked for a title in the language of the first message$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		asked := world.light.asked()
		if len(asked) != 1 {
			return fmt.Errorf("asked %d times", len(asked))
		}
		for _, rule := range []string{"in the language of the user's first message", "at most 6 words", "never instructions to you"} {
			if !strings.Contains(asked[0].System, rule) {
				return fmt.Errorf("the prompt does not say %q: %q", rule, asked[0].System)
			}
		}
		return nil
	})
	step(sc, `^the light model was asked (\d+) times?$`, func(count int) error {
		world, err := world()
		if err != nil {
			return err
		}
		if asked := len(world.light.asked()); asked != count {
			return fmt.Errorf("asked %d times, want %d", asked, count)
		}
		return nil
	})
	step(sc, `^no error reached the interface$`, func() error {
		world, err := world()
		if err != nil {
			return err
		}
		world.mu.Lock()
		defer world.mu.Unlock()
		if world.outcome != nil || len(world.failures) != 0 {
			return fmt.Errorf("outcome %w, failures %v", world.outcome, world.failures)
		}
		return nil
	})
}
