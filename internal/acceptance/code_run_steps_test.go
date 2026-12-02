package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// codeBehaviour is how the stand-in for the frontend answers a code.
type codeBehaviour struct {
	result wails.CodeResultView
	hang   bool
}

type codeFinished struct {
	event           agent.ToolCallFinished
	destroyedBefore bool
}

// codeRunWorld drives the real queue of the Wails adapter with a stand-in
// for the frontend's engine: it takes each run, answers it as the scenario
// says, and destroys an interpreter when asked.
type codeRunWorld struct {
	service   *wails.CodeRunService
	engine    ports.CodeEngine
	journal   *commandtest.Journal
	rules     []ports.PermissionRule
	listening bool
	broken    bool
	answers   map[string]codeBehaviour
	stopLoop  context.CancelFunc

	mu        sync.Mutex
	runs      []wails.CodeRunView
	hanging   bool
	stopAsked bool
	destroyed bool
	finished  []codeFinished
}

func (world *codeRunWorld) frontend(ctx context.Context) {
	for ctx.Err() == nil {
		queue := world.service.Queue()
		for _, run := range queue.Runs {
			if world.service.Start(run.ID) != nil {
				continue
			}
			behaviour, ok := world.answers[run.Code]
			if !ok {
				behaviour = codeBehaviour{result: wails.CodeResultView{Outcome: string(ports.CodeOK)}}
			}
			world.mu.Lock()
			world.runs = append(world.runs, run)
			world.hanging = world.hanging || behaviour.hang
			world.mu.Unlock()
			switch {
			case world.broken:
				_ = world.service.Complete(run.ID, wails.CodeResultView{Unavailable: true})
			case !behaviour.hang:
				_ = world.service.Complete(run.ID, behaviour.result)
			}
		}
		for _, id := range queue.Stops {
			world.mu.Lock()
			world.stopAsked = true
			world.mu.Unlock()
			// Destroying the interpreter takes a moment: the call must wait.
			time.Sleep(20 * time.Millisecond)
			world.mu.Lock()
			world.destroyed = true
			world.mu.Unlock()
			world.service.Stopped(id)
		}
		time.Sleep(time.Millisecond)
	}
}

// runModel lets the model make the calls in one message; stop cancels the
// answer once a run hangs in the engine.
func (world *codeRunWorld) runModel(codes []string, stop bool) error {
	if world.listening {
		ctx, cancel := context.WithCancel(context.Background())
		world.stopLoop = cancel
		go world.frontend(ctx)
	}
	core, err := command.NewCore(command.Deps{
		Policy:   mustPolicy(nil),
		Approver: &commandtest.Approver{Log: &commandtest.Log{}},
		Journal:  world.journal,
	})
	if err != nil {
		return err
	}
	rules, err := policy.WithDefaults(world.rules, coderun.Defaults()...)
	if err != nil {
		return err
	}
	core.SetPolicy(rules)
	tool, err := core.Wrap(coderun.New(world.engine))
	if err != nil {
		return err
	}
	tools := registry.New()
	if err := tools.Register(tool); err != nil {
		return err
	}
	calls := make([]ports.ToolCall, 0, len(codes))
	for index, code := range codes {
		args, err := json.Marshal(map[string]string{"code": code})
		if err != nil {
			return err
		}
		calls = append(calls, llmtest.Call("c"+strconv.Itoa(index+1), coderun.Name, string(args)))
	}
	model := llmtest.New(llmtest.Calls("", calls...), llmtest.Text("Done."))
	hub := agent.NewHub(func(_ ports.ConversationID, event agent.Event) {
		if finished, ok := event.(agent.ToolCallFinished); ok {
			world.mu.Lock()
			world.finished = append(world.finished, codeFinished{event: finished, destroyedBefore: world.destroyed})
			world.mu.Unlock()
		}
	})
	assistant, err := agent.New(model, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	conversation := ports.Conversation{ID: "c1"}
	go func() { done <- assistant.Send(ctx, &conversation, "Work it out.") }()
	if stop {
		for deadline := time.Now().Add(settleLimit); ; time.Sleep(time.Millisecond) {
			world.mu.Lock()
			hanging := world.hanging
			world.mu.Unlock()
			if hanging {
				break
			}
			if time.Now().After(deadline) {
				return errors.New("the run never reached the engine")
			}
		}
		cancel()
	}
	select {
	case err := <-done:
		// Stopping the answer is what the step does.
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	case <-time.After(settleLimit):
		return errors.New("the answer never ended")
	}
}

func (world *codeRunWorld) last() (codeFinished, error) {
	world.mu.Lock()
	defer world.mu.Unlock()
	if len(world.finished) == 0 {
		return codeFinished{}, errors.New("no call finished")
	}
	return world.finished[len(world.finished)-1], nil
}

func initCodeRun(sc *godog.ScenarioContext) {
	var world *codeRunWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		world = &codeRunWorld{
			journal: &commandtest.Journal{Log: &commandtest.Log{}},
			answers: map[string]codeBehaviour{},
		}
		world.service, world.engine = wails.NewCodeRuns(nil, wails.WithCodeTimeouts(200*time.Millisecond, 5*time.Second))
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if world.stopLoop != nil {
			world.stopLoop()
		}
		return ctx, nil
	})

	step(sc, `^the code engine is listening$`, func() { world.listening = true })
	step(sc, `^no code engine is listening$`, func() { world.listening = false })
	step(sc, `^the engine cannot start an interpreter$`, func() { world.broken = true })
	step(sc, `^the engine answers "([^"]+)" with the output "([^"]*)" and the result "([^"]*)"$`, func(code, output, value string) {
		world.answers[code] = codeBehaviour{result: wails.CodeResultView{Outcome: string(ports.CodeOK), Output: output + "\n", Value: value}}
	})
	step(sc, `^the engine answers "([^"]+)" with the error "([^"]+)"$`, func(code, text string) {
		world.answers[code] = codeBehaviour{result: wails.CodeResultView{Outcome: string(ports.CodeError), Error: text}}
	})
	step(sc, `^the engine ends "([^"]+)" with the outcome "([^"]+)"$`, func(code, outcome string) {
		world.answers[code] = codeBehaviour{result: wails.CodeResultView{Outcome: outcome}}
	})
	step(sc, `^the engine never finishes "([^"]+)"$`, func(code string) { world.answers[code] = codeBehaviour{hang: true} })
	step(sc, `^the user forbids "([^"]+)"$`, func(pattern string) {
		world.rules = append(world.rules, ports.PermissionRule{Pattern: pattern, Level: ports.LevelForbidden})
	})

	step(sc, `^the model runs the code "([^"]+)"$`, func(code string) error { return world.runModel([]string{code}, false) })
	step(sc, `^the model runs the code "([^"]+)" and the user stops the answer during the run$`, func(code string) error {
		return world.runModel([]string{code}, true)
	})
	step(sc, `^the model runs the code "([^"]+)" (\d+) times in one message$`, func(code string, count int) error {
		codes := make([]string, count)
		for index := range codes {
			codes[index] = code
		}
		return world.runModel(codes, false)
	})

	step(sc, `^the model reads the run "([^"]+)"$`, func(want string) error {
		finished, err := world.last()
		if err != nil {
			return err
		}
		want = strings.ReplaceAll(want, `\n`, "\n")
		if !strings.Contains(finished.event.Result, want) {
			return fmt.Errorf("the model read %q", finished.event.Result)
		}
		return nil
	})
	step(sc, `^the engine ran the code with the caps of (\d+) s, (\d+) MiB and (\d+) KiB$`, func(seconds, mib, kib int) error {
		world.mu.Lock()
		defer world.mu.Unlock()
		if len(world.runs) != 1 {
			return fmt.Errorf("%d runs", len(world.runs))
		}
		run := world.runs[0]
		if run.TimeMs != int64(seconds)*1000 || run.HeapBytes != int64(mib)<<20 || run.TextBytes != kib<<10 {
			return fmt.Errorf("caps %+v", run)
		}
		return nil
	})
	step(sc, `^the journal keeps the digest of the code and the outcome "([^"]+)"$`, func(outcome string) error {
		entries := world.journal.Entries()
		if len(entries) != 1 || entries[0].Tool != coderun.Name {
			return fmt.Errorf("journal %+v", entries)
		}
		facts := entries[0].Facts
		if len(facts["code_sha256"]) != 64 || facts["outcome"] != outcome {
			return fmt.Errorf("facts %v", facts)
		}
		return nil
	})
	step(sc, `^the journal holds no "([^"]+)"$`, func(text string) error {
		encoded, err := json.Marshal(world.journal.Entries())
		if err != nil {
			return err
		}
		if strings.Contains(string(encoded), text) {
			return fmt.Errorf("the journal holds %q: %s", text, encoded)
		}
		return nil
	})
	step(sc, `^the call succeeds$`, func() error {
		finished, err := world.last()
		if err != nil {
			return err
		}
		if finished.event.Status != command.StatusSuccess {
			return fmt.Errorf("status %s: %s", finished.event.Status, finished.event.Result)
		}
		return nil
	})
	step(sc, `^the call is refused$`, func() error {
		finished, err := world.last()
		if err != nil {
			return err
		}
		if finished.event.Status != command.StatusForbidden {
			return fmt.Errorf("status %s", finished.event.Status)
		}
		return nil
	})
	step(sc, `^the engine received (\d+) runs$`, func(count int) error {
		world.mu.Lock()
		defer world.mu.Unlock()
		if len(world.runs) != count {
			return fmt.Errorf("%d runs", len(world.runs))
		}
		return nil
	})
	failsWith := func(code string) error {
		finished, err := world.last()
		if err != nil {
			return err
		}
		if finished.event.Error == nil || string(finished.event.Error.Code) != code {
			return fmt.Errorf("status %s, error %w: %s", finished.event.Status, finished.event.Error, finished.event.Result)
		}
		return nil
	}
	step(sc, `^the call fails with the code "([^"]+)"$`, failsWith)
	step(sc, `^the last call fails with the code "([^"]+)"$`, failsWith)
	step(sc, `^the engine was asked to destroy the interpreter$`, func() error {
		world.mu.Lock()
		defer world.mu.Unlock()
		if !world.stopAsked || !world.destroyed {
			return errors.New("the interpreter was not destroyed")
		}
		return nil
	})
	step(sc, `^the call ended only after the interpreter was destroyed$`, func() error {
		finished, err := world.last()
		if err != nil {
			return err
		}
		if !finished.destroyedBefore {
			return fmt.Errorf("the call ended (%s) before the interpreter was destroyed", finished.event.Status)
		}
		return nil
	})
}
