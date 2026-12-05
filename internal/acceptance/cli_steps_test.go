package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/explain"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// CLI runner steps (F16-2, ADR 0099 restating ADR 0053): the tools of the
// test profile "demo" wired as the composition root wires a profile, on the
// real runner and locator, over a fake program installed in a folder of the
// scenario's: no network, no real program. Each call is a real session turn
// whose model is scripted (llmtest), through the real security core with the
// profile's default levels. What F16-2 creates is reached through
// cli_runner_seam_test.go only.
type cliWorld struct {
	allowed     string // the allowed folder, resolved
	outside     string // a folder outside it, resolved
	programs    string // where the fakes are installed
	environment []string
	refuse      bool
	ignoreCLI   bool          // the user turned the source "cli" off
	timeout     time.Duration // the demo profile's, when a scenario sets it
	approver    *commandtest.Approver
	finished    []agent.ToolCallFinished
	tainted     bool
	// modules are the settings of the program modules a scenario turned
	// on, by module id; profiles are their tools, wired beside demo's.
	modules  map[string]json.RawMessage
	profiles []programTools
	journal  *commandtest.Journal
	bash     *bashScenery // bash.run's scenery, once a bash step set it (bash_steps_test.go)
}

// programTools builds the tools of one profile and their default rules.
type programTools func(programRunnerWiring) ([]command.Handler, []ports.PermissionRule, error)

// programSource is the source of contamination of what a program prints.
const programSource = ports.TaintSource("cli")

// programToolsWiring builds the tools of one profile and their default
// permission rules.
type programToolsWiring func(programRunnerWiring) ([]command.Handler, []ports.PermissionRule, error)

// otherProgramTools are the profiles other than "demo", by id: the seam
// file of each adds its own. A tool "pandoc.write" runs on the profile
// "pandoc".
var otherProgramTools = map[string]programToolsWiring{}

// moreCLISteps are the steps of the other profiles' features, added by
// their own files.
var moreCLISteps []func(*godog.ScenarioContext, func(func(*cliWorld) error) error)

func newCLIWorld() (*cliWorld, error) {
	world := &cliWorld{}
	for _, folder := range []*string{&world.allowed, &world.outside, &world.programs} {
		created, err := os.MkdirTemp("", "kleia-cli-")
		if err != nil {
			return nil, err
		}
		if *folder, err = filepath.EvalSymlinks(created); err != nil {
			return nil, err
		}
	}
	world.environment = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + world.allowed}
	if root := os.Getenv("SystemRoot"); root != "" {
		world.environment = append(world.environment, "SystemRoot="+root)
	}
	return world, nil
}

func (world *cliWorld) close() {
	for _, folder := range []string{world.allowed, world.outside, world.programs} {
		_ = os.RemoveAll(folder)
	}
}

// folderPlaceholder is a folder of the scenario and the path that follows
// it, written with slashes: "<allowed>/notes/a.md".
var folderPlaceholder = regexp.MustCompile(`<(allowed|outside)>((?:/[\w.\-]+)*)`)

// expand replaces each placeholder by its folder, and the path after it by
// the system's separators: only those, so "acme/site" stays as it is.
func (world *cliWorld) expand(text string) string {
	return folderPlaceholder.ReplaceAllStringFunc(text, func(match string) string {
		parts := folderPlaceholder.FindStringSubmatch(match)
		base := world.allowed
		if parts[1] == "outside" {
			base = world.outside
		}
		return base + filepath.FromSlash(parts[2])
	})
}

func (world *cliWorld) settings() ports.Settings {
	settings := ports.Settings{AllowedFolders: []string{world.allowed}, Modules: map[string]ports.ModuleConfig{}}
	for id, config := range world.modules {
		settings.Modules[id] = ports.ModuleConfig{Enabled: true, Config: config}
	}
	return settings
}

// run sends one message whose model makes this call, then answers.
func (world *cliWorld) run(tool string, arguments json.RawMessage) error {
	wiring := programRunnerWiring{
		Programs: world.programs,
		Settings: world.settings,
		Environ:  func() []string { return world.environment },
		Timeout:  world.timeout,
	}
	handlers, defaults, err := demoProgramTools(wiring)
	if err != nil {
		return err
	}
	for _, build := range world.profiles {
		more, rules, err := build(wiring)
		if err != nil {
			return err
		}
		handlers, defaults = append(handlers, more...), append(defaults, rules...)
	}
	if profile, _, _ := strings.Cut(tool, "."); otherProgramTools[profile] != nil {
		more, rules, err := otherProgramTools[profile](wiring)
		if err != nil {
			return err
		}
		handlers, defaults = append(handlers, more...), append(defaults, rules...)
	}
	if handlers, defaults, err = world.withBash(handlers, defaults); err != nil {
		return err
	}
	rules, err := policy.WithDefaults(nil, defaults...)
	if err != nil {
		return err
	}
	if world.ignoreCLI {
		if rules, err = rules.WithContamination(ports.ContaminationSettings{Ignored: []ports.TaintSource{programSource}}); err != nil {
			return err
		}
	}
	world.approver = &commandtest.Approver{Log: &commandtest.Log{}, Decide: func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		if world.refuse {
			return ports.Decision{Verdict: ports.VerdictRejected}, nil
		}
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
	}}
	world.journal = &commandtest.Journal{Log: &commandtest.Log{}}
	core, err := command.NewCore(command.Deps{Policy: rules, Approver: world.confirming(world.approver), Journal: world.journal})
	if err != nil {
		return err
	}
	tools := registry.New()
	for _, handler := range handlers {
		wrapped, err := core.Wrap(handler)
		if err != nil {
			return err
		}
		if err := tools.Register(wrapped); err != nil {
			return err
		}
	}
	store := memstore.New()
	const conversation = ports.ConversationID("c-cli")
	if err := store.Save(context.Background(), ports.Conversation{ID: conversation}); err != nil {
		return err
	}
	model := llmtest.New(llmtest.Calls("", llmtest.Call("k1", tool, string(arguments))), llmtest.Text("Done."))
	world.finished, world.tainted = nil, false
	manager, err := session.New(session.Deps{
		Store: store, Models: fixedModels{llm: model}, Tools: tools, System: "You are Kleia.",
		Sink: func(_ ports.ConversationID, event agent.Event) {
			switch event := event.(type) {
			case agent.ToolCallFinished:
				world.finished = append(world.finished, event)
			case agent.Contaminated:
				world.tainted = true
			}
		},
		Changed: func(ports.ConversationID) {},
	})
	if err != nil {
		return err
	}
	done, err := manager.Start(context.Background(), conversation, "Go.")
	if err != nil {
		return err
	}
	return <-done
}

func (world *cliWorld) runArgv(tool, argv, folder string) error {
	var arguments []string
	if err := json.Unmarshal([]byte(argv), &arguments); err != nil {
		return fmt.Errorf("arguments %s: %w", argv, err)
	}
	for index := range arguments {
		arguments[index] = world.expand(arguments[index])
	}
	input := map[string]any{"args": arguments}
	if folder != "" {
		input["cwd"] = world.expand(folder)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	return world.run(tool, raw)
}

func (world *cliWorld) last() (agent.ToolCallFinished, error) {
	if len(world.finished) != 1 {
		return agent.ToolCallFinished{}, fmt.Errorf("%d tool calls finished, want 1", len(world.finished))
	}
	return world.finished[0], nil
}

func (world *cliWorld) calls(program string) ([]programCall, error) {
	all, err := fakeProgramCalls(world.programs)
	if err != nil {
		return nil, err
	}
	var calls []programCall
	for _, call := range all {
		if call.Name == program {
			calls = append(calls, call)
		}
	}
	return calls, nil
}

func (world *cliWorld) lastCall(program string) (programCall, error) {
	calls, err := world.calls(program)
	if err != nil {
		return programCall{}, err
	}
	if len(calls) == 0 {
		return programCall{}, fmt.Errorf("%s never ran", program)
	}
	return calls[len(calls)-1], nil
}

func (world *cliWorld) ranWith(program, argv, folder string) error {
	var want []string
	if err := json.Unmarshal([]byte(argv), &want); err != nil {
		return err
	}
	for index := range want {
		want[index] = world.expand(want[index])
	}
	call, err := world.lastCall(program)
	if err != nil {
		return err
	}
	if !slices.Equal(call.Args, want) {
		return fmt.Errorf("%s ran with %q, want %q", program, call.Args, want)
	}
	wantFolder := world.allowed
	if folder != "" {
		wantFolder = world.expand(folder)
	}
	if got, _ := filepath.EvalSymlinks(call.Dir); got != wantFolder {
		return fmt.Errorf("%s ran in %s, want %s", program, call.Dir, wantFolder)
	}
	return nil
}

func (world *cliWorld) endsWith(status, code, program string) error {
	finished, err := world.last()
	if err != nil {
		return err
	}
	if string(finished.Status) != status {
		return fmt.Errorf("status %s (%s), want %s", finished.Status, finished.Result, status)
	}
	if code == "" {
		return nil
	}
	if finished.Error == nil {
		return fmt.Errorf("no code (%s), want %s", finished.Result, code)
	}
	if string(finished.Error.Code) != code {
		return fmt.Errorf("code %s (%s), want %s", finished.Error.Code, finished.Result, code)
	}
	if program != "" && finished.Error.Params["binary"] != program {
		return fmt.Errorf("program %q, want %q", finished.Error.Params["binary"], program)
	}
	return nil
}

func (world *cliWorld) request() (ports.ApprovalRequest, error) {
	if world.approver == nil {
		return ports.ApprovalRequest{}, errors.New("nothing was run")
	}
	requests := world.approver.Requests()
	if len(requests) != 1 {
		return ports.ApprovalRequest{}, fmt.Errorf("%d confirmations asked, want 1", len(requests))
	}
	return requests[0], nil
}

func initCLI(sc *godog.ScenarioContext) {
	var current *cliWorld
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if current != nil {
			current.close()
			current = nil
		}
		return ctx, nil
	})
	with := func(do func(*cliWorld) error) error {
		if current == nil {
			created, err := newCLIWorld()
			if err != nil {
				return err
			}
			current = created
		}
		return do(current)
	}
	cliSteps(sc, with)
	ghSteps(sc, with)
	for _, more := range moreCLISteps {
		more(sc, with)
	}
	bashSteps(sc, with)
}

// cliSteps are the steps of the runner's feature.
func cliSteps(sc *godog.ScenarioContext, with func(func(*cliWorld) error) error) {
	step(sc, `^the program "([^"]*)" is installed$`, func(name string) error {
		return with(func(world *cliWorld) error { return installFakeProgram(world.programs, name) })
	})
	step(sc, `^the program "([^"]*)" is not installed$`, func(name string) error {
		return with(func(world *cliWorld) error {
			for _, file := range []string{name, name + ".exe"} {
				if err := os.Remove(filepath.Join(world.programs, file)); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
			return nil
		})
	})
	step(sc, `^the user refuses every confirmation$`, func() error {
		return with(func(world *cliWorld) error { world.refuse = true; return nil })
	})
	step(sc, `^the user no longer counts what programs print as tainting$`, func() error {
		return with(func(world *cliWorld) error {
			if !slices.Contains(ports.TaintSources(), programSource) {
				return fmt.Errorf("the source %q is not one the user can turn off", programSource)
			}
			world.ignoreCLI = true
			return nil
		})
	})
	step(sc, `^Kleia's environment holds "([^"]*)" and "([^"]*)"$`, func(first, second string) error {
		return with(func(world *cliWorld) error { world.environment = append(world.environment, first, second); return nil })
	})
	step(sc, `^the allowed folder holds the file "([^"]*)"$`, func(relative string) error {
		return with(func(world *cliWorld) error {
			path := filepath.Join(world.allowed, filepath.FromSlash(relative))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			return os.WriteFile(path, []byte("content of "+relative+"\n"), 0o600)
		})
	})
	step(sc, `^the profile "demo" stops a call after (\d+) seconds?$`, func(seconds int) error {
		return with(func(world *cliWorld) error { world.timeout = time.Duration(seconds) * time.Second; return nil })
	})
	step(sc, `^the model runs "([^"]*)" with (\[.*\])$`, func(tool, argv string) error {
		return with(func(world *cliWorld) error { return world.runArgv(tool, argv, "") })
	})
	step(sc, `^the model runs "([^"]*)" with (\[.*\]) in "([^"]*)"$`, func(tool, argv, folder string) error {
		return with(func(world *cliWorld) error { return world.runArgv(tool, argv, folder) })
	})
	step(sc, `^the program call succeeds$`, func() error {
		return with(func(world *cliWorld) error { return world.endsWith("success", "", "") })
	})
	step(sc, `^the program call ends with "([^"]*)"$`, func(status string) error {
		return with(func(world *cliWorld) error { return world.endsWith(status, "", "") })
	})
	step(sc, `^the program call ends with "([^"]*)" and the code "([^"]*)"$`, func(status, code string) error {
		return with(func(world *cliWorld) error { return world.endsWith(status, code, "") })
	})
	step(sc, `^the program call ends with "([^"]*)" and the code "([^"]*)" for the program "([^"]*)"$`, func(status, code, program string) error {
		return with(func(world *cliWorld) error { return world.endsWith(status, code, program) })
	})
	step(sc, `^"([^"]*)" ran with (\[.*\]) in the allowed folder$`, func(program, argv string) error {
		return with(func(world *cliWorld) error { return world.ranWith(program, argv, "") })
	})
	step(sc, `^"([^"]*)" ran with (\[.*\]) in "([^"]*)"$`, func(program, argv, folder string) error {
		return with(func(world *cliWorld) error { return world.ranWith(program, argv, folder) })
	})
	step(sc, `^"([^"]*)" ran once, with (\[.*\])$`, func(program, argv string) error {
		return with(func(world *cliWorld) error {
			calls, err := world.calls(program)
			if err != nil {
				return err
			}
			if len(calls) != 1 {
				return fmt.Errorf("%s ran %d times, want once", program, len(calls))
			}
			return world.ranWith(program, argv, "")
		})
	})
	step(sc, `^"([^"]*)" never ran$`, func(program string) error {
		return with(func(world *cliWorld) error {
			calls, err := world.calls(program)
			if err != nil {
				return err
			}
			if len(calls) != 0 {
				return fmt.Errorf("%s ran %d times: %v", program, len(calls), calls)
			}
			return nil
		})
	})
	step(sc, `^no confirmation was asked for the program$`, func() error {
		return with(func(world *cliWorld) error {
			if world.approver == nil {
				return errors.New("nothing was run")
			}
			if count := len(world.approver.Requests()); count != 0 {
				return fmt.Errorf("%d confirmations asked", count)
			}
			return nil
		})
	})
	step(sc, `^a confirmation was asked, showing "([^"]*)"$`, func(line string) error {
		return with(func(world *cliWorld) error {
			request, err := world.request()
			if err != nil {
				return err
			}
			if request.View != programConfirmationView {
				return fmt.Errorf("view %q, want %q", request.View, programConfirmationView)
			}
			if want, got := world.expand(line), request.Details[explain.CommandDetail]; got != want {
				return fmt.Errorf("the confirmation shows %q, want %q", got, want)
			}
			return nil
		})
	})
	step(sc, `^the confirmation says the call (writes|reads|is destructive)$`, func(what string) error {
		return with(func(world *cliWorld) error {
			request, err := world.request()
			if err != nil {
				return err
			}
			want := map[string]string{"writes": "write", "reads": "read", "is destructive": "destructive"}[what]
			if request.Details["effect"] != want {
				return fmt.Errorf("effect %q, want %q", request.Details["effect"], want)
			}
			return nil
		})
	})
	step(sc, `^the confirmation offers "once" only$`, func() error {
		return with(func(world *cliWorld) error {
			request, err := world.request()
			if err != nil {
				return err
			}
			if !slices.Equal(request.Scopes, []ports.Scope{ports.ScopeOnce}) {
				return fmt.Errorf("scopes %v, want once only", request.Scopes)
			}
			return nil
		})
	})
	step(sc, `^"([^"]*)" saw the variable "([^"]*)"$`, func(program, variable string) error {
		return with(func(world *cliWorld) error {
			call, err := world.lastCall(program)
			if err != nil {
				return err
			}
			if !slices.Contains(call.Env, variable) {
				return fmt.Errorf("%s saw %v, want %s in it", program, call.Env, variable)
			}
			return nil
		})
	})
	step(sc, `^"([^"]*)" did not see "([^"]*)"$`, func(program, name string) error {
		return with(func(world *cliWorld) error {
			call, err := world.lastCall(program)
			if err != nil {
				return err
			}
			for _, variable := range call.Env {
				if strings.HasPrefix(variable, name+"=") {
					return fmt.Errorf("%s saw %s", program, variable)
				}
			}
			return nil
		})
	})
	step(sc, `^the model receives "([^"]*)" from the program$`, func(text string) error {
		return with(func(world *cliWorld) error {
			finished, err := world.last()
			if err != nil {
				return err
			}
			if !strings.Contains(finished.Result, world.expand(text)) {
				return fmt.Errorf("the model received %q, want %q in it", finished.Result, text)
			}
			return nil
		})
	})
	step(sc, `^the program's output is marked untrusted$`, func() error {
		return with(func(world *cliWorld) error {
			finished, err := world.last()
			if err != nil {
				return err
			}
			if !finished.Untrusted {
				return errors.New("the result is trusted")
			}
			return nil
		})
	})
	step(sc, `^the conversation (is|is not) tainted by the program$`, func(verb string) error {
		return with(func(world *cliWorld) error {
			if _, err := world.last(); err != nil {
				return err
			}
			if want := verb == "is"; world.tainted != want {
				return fmt.Errorf("the conversation tainted: %t, want %t", world.tainted, want)
			}
			return nil
		})
	})
}
