package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/explain"
	"github.com/easycraft/kleia/internal/ports"
)

// Bash tool steps (F16-6, ADR 0099 restating ADR 0054): bash.run wired as
// the composition root wires it, beside the runner's tools of the CLI world
// (cli_steps_test.go), on the real runner and locator over the fake "bash",
// and a fake sandbox. When the scenario declared a light model (the light
// model world's Background steps), the confirmation goes through the real
// Hub and explainer on its helper, and the user reads the summary before
// answering. What F16-6 creates is reached through bash_tool_seam_test.go
// only.

// bashScenery is what the bash scenarios set around the CLI world.
type bashScenery struct {
	// config is the module's settings, as the user saved them.
	config    json.RawMessage
	sandbox   *fakeSandbox
	summaries *scriptSummaries // nil unless a light model is declared
}

// fakeSandboxName is the name the fake sandbox gives itself.
const fakeSandboxName = "fake-sandbox"

// fakeSandbox records each policy and request it is asked to confine and
// leaves the request as it is: the scenarios check what Kleia asks of the
// sandbox; the adapter's probes check the real ones.
type fakeSandbox struct {
	mu       sync.Mutex
	absent   bool
	policies []ports.SandboxPolicy
	requests []ports.ProcessRequest
}

func (sandbox *fakeSandbox) Name() string {
	if sandbox.absent {
		return ""
	}
	return fakeSandboxName
}

func (sandbox *fakeSandbox) Available() bool { return !sandbox.absent }

func (sandbox *fakeSandbox) Wrap(request ports.ProcessRequest, policy ports.SandboxPolicy) (ports.ProcessRequest, error) {
	sandbox.mu.Lock()
	defer sandbox.mu.Unlock()
	sandbox.policies = append(sandbox.policies, policy)
	sandbox.requests = append(sandbox.requests, request)
	if sandbox.absent {
		return ports.ProcessRequest{}, ports.ErrSandboxUnavailable
	}
	return request, nil
}

func (sandbox *fakeSandbox) confined() ([]ports.SandboxPolicy, []ports.ProcessRequest) {
	sandbox.mu.Lock()
	defer sandbox.mu.Unlock()
	return slices.Clone(sandbox.policies), slices.Clone(sandbox.requests)
}

// scriptSummaries are the summary events of the confirmations.
type scriptSummaries struct {
	mu         sync.Mutex
	explaining []bool   // per confirmation: a summary was announced
	summaries  []string // per summary written ("" when none could be)
	explained  chan struct{}
}

func (summaries *scriptSummaries) sink(_ ports.ConversationID, event agent.Event) {
	summaries.mu.Lock()
	defer summaries.mu.Unlock()
	switch event := event.(type) {
	case agent.ApprovalRequested:
		summaries.explaining = append(summaries.explaining, event.Explaining)
	case agent.ApprovalExplained:
		summaries.summaries = append(summaries.summaries, event.Summary)
		summaries.explained <- struct{}{}
	}
}

func (summaries *scriptSummaries) state() (explaining []bool, written []string) {
	summaries.mu.Lock()
	defer summaries.mu.Unlock()
	return slices.Clone(summaries.explaining), slices.Clone(summaries.summaries)
}

// readingUser lets the summary arrive before the user answers, when one
// was announced.
type readingUser struct {
	summaries *scriptSummaries
	user      ports.Approver
}

func (reader readingUser) Approve(ctx context.Context, request ports.ApprovalRequest) (ports.Decision, error) {
	reader.summaries.mu.Lock()
	announced := len(reader.summaries.explaining) > 0 && reader.summaries.explaining[len(reader.summaries.explaining)-1]
	reader.summaries.mu.Unlock()
	if announced {
		select {
		case <-reader.summaries.explained:
		case <-time.After(settleLimit):
		}
	}
	return reader.user.Approve(ctx, request)
}

// scenery is the bash scenery, set up on first use.
func (world *cliWorld) scenery() *bashScenery {
	if world.bash == nil {
		world.bash = &bashScenery{config: json.RawMessage(`{"network": false, "unsandboxed": false}`), sandbox: &fakeSandbox{}}
	}
	return world.bash
}

// withBash adds bash.run to the tools of a run, once a bash step set the
// scenery.
func (world *cliWorld) withBash(handlers []command.Handler, defaults []ports.PermissionRule) ([]command.Handler, []ports.PermissionRule, error) {
	if world.bash == nil {
		return handlers, defaults, nil
	}
	scenery := world.bash
	tools, rules, err := bashTools(bashToolWiring{
		Programs: world.programs,
		Settings: func() ports.Settings {
			settings := world.settings()
			settings.Modules[bashModule] = ports.ModuleConfig{Enabled: true, Config: scenery.config}
			return settings
		},
		Environ: func() []string { return world.environment },
		Sandbox: scenery.sandbox,
	})
	if err != nil {
		return nil, nil, err
	}
	return append(handlers, tools...), append(defaults, rules...), nil
}

// confirming is the approver the core asks: the user's, behind the Hub
// and the explainer on the light model when the scenario declared one.
func (world *cliWorld) confirming(user ports.Approver) ports.Approver {
	if world.bash == nil || lmw == nil {
		return user
	}
	summaries := &scriptSummaries{explained: make(chan struct{}, 4)}
	world.bash.summaries = summaries
	explainer := explain.New(lmw.helper, func() string { return "en" })
	return agent.NewHub(summaries.sink).Explaining(explainer).Approver(readingUser{summaries: summaries, user: user})
}

func (world *cliWorld) runScript(script, folder string) error {
	world.scenery()
	input := map[string]string{"script": script}
	if folder != "" {
		input["cwd"] = world.expand(folder)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	return world.run(bashRunTool, raw)
}

// sandboxed checks the one policy the sandbox was given, and that the
// script's TMPDIR is its private folder.
func (world *cliWorld) sandboxed(network bool) error {
	policy, err := world.onePolicy()
	if err != nil {
		return err
	}
	if !slices.Equal(policy.Writable, []string{world.allowed}) || policy.Temp == "" || policy.Network != network {
		return fmt.Errorf("policy %+v, want writable %s, a private temporary folder, network %t", policy, world.allowed, network)
	}
	call, err := world.lastCall("bash")
	if err != nil {
		return err
	}
	if !slices.Contains(call.Env, "TMPDIR="+policy.Temp) {
		return fmt.Errorf("TMPDIR is not the private folder %s: %v", policy.Temp, call.Env)
	}
	return nil
}

func (world *cliWorld) onePolicy() (ports.SandboxPolicy, error) {
	if world.bash == nil {
		return ports.SandboxPolicy{}, errors.New("no script was run")
	}
	policies, _ := world.bash.sandbox.confined()
	if len(policies) != 1 {
		return ports.SandboxPolicy{}, fmt.Errorf("%d sandboxed runs, want 1", len(policies))
	}
	return policies[0], nil
}

func (world *cliWorld) journalEntry() (ports.JournalEntry, error) {
	if world.journal == nil {
		return ports.JournalEntry{}, errors.New("nothing was run")
	}
	entries := world.journal.Entries()
	if len(entries) != 1 {
		return ports.JournalEntry{}, fmt.Errorf("%d journal entries, want 1", len(entries))
	}
	return entries[0], nil
}

func (world *cliWorld) scriptSummaries() (*scriptSummaries, error) {
	if world.bash == nil || world.bash.summaries == nil {
		return nil, errors.New("no script was confirmed with a light model declared")
	}
	return world.bash.summaries, nil
}

// bashSteps are the steps of the bash tool's feature.
func bashSteps(sc *godog.ScenarioContext, with func(func(*cliWorld) error) error) {
	step(sc, `^the model runs the script "([^"]*)"$`, func(script string) error {
		return with(func(world *cliWorld) error { return world.runScript(script, "") })
	})
	step(sc, `^the model runs the script "([^"]*)" in "([^"]*)"$`, func(script, folder string) error {
		return with(func(world *cliWorld) error { return world.runScript(script, folder) })
	})
	step(sc, `^the bash settings are (\{.*\})$`, func(config string) error {
		return with(func(world *cliWorld) error { world.scenery().config = json.RawMessage(config); return nil })
	})
	step(sc, `^this computer has no sandbox$`, func() error {
		return with(func(world *cliWorld) error { world.scenery().sandbox.absent = true; return nil })
	})
	step(sc, `^the confirmation shows the (folder|sandbox|network) "([^"]*)"$`, func(detail, value string) error {
		return with(func(world *cliWorld) error {
			request, err := world.request()
			if err != nil {
				return err
			}
			if want, got := world.expand(value), request.Details[detail]; got != want {
				return fmt.Errorf("the confirmation shows the %s %q, want %q", detail, got, want)
			}
			return nil
		})
	})
	step(sc, `^the script ran in the sandbox, writable only in the allowed folder and its private temporary folder, without network$`, func() error {
		return with(func(world *cliWorld) error { return world.sandboxed(false) })
	})
	step(sc, `^the script ran in the sandbox, with the network$`, func() error {
		return with(func(world *cliWorld) error { return world.sandboxed(true) })
	})
	step(sc, `^the private temporary folder is gone after the call$`, func() error {
		return with(func(world *cliWorld) error {
			policy, err := world.onePolicy()
			if err != nil {
				return err
			}
			if _, err := os.Stat(policy.Temp); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("the temporary folder %s is still there (%w)", policy.Temp, err)
			}
			return nil
		})
	})
	step(sc, `^the sandbox was never asked to confine anything$`, func() error {
		return with(func(world *cliWorld) error {
			if world.bash == nil {
				return errors.New("no script was run")
			}
			if policies, _ := world.bash.sandbox.confined(); len(policies) != 0 {
				return fmt.Errorf("the sandbox confined %d runs: %+v", len(policies), policies)
			}
			return nil
		})
	})
	step(sc, `^the journal keeps the script "([^"]*)", the exit code "([^"]*)" and the size of the output$`, func(script, code string) error {
		return with(func(world *cliWorld) error {
			entry, err := world.journalEntry()
			if err != nil {
				return err
			}
			facts := entry.Facts
			if facts["script"] != script || facts["exit_code"] != code {
				return fmt.Errorf("facts %v, want the script %q and the exit code %s", facts, script, code)
			}
			if size, err := strconv.Atoi(facts["output_bytes"]); err != nil || size <= 0 {
				return fmt.Errorf("facts %v, want the size of the output", facts)
			}
			return nil
		})
	})
	step(sc, `^the journal keeps nothing of what the script printed$`, func() error {
		return with(func(world *cliWorld) error {
			entry, err := world.journalEntry()
			if err != nil {
				return err
			}
			for key := range entry.Facts {
				if !slices.Contains([]string{"script", "exit_code", "output_bytes"}, key) {
					return fmt.Errorf("the journal keeps the fact %q: %v", key, entry.Facts)
				}
			}
			// The fake prints its call as JSON: its arguments under "args".
			if printed := `"args":`; strings.Contains(fmt.Sprintf("%+v", entry), printed) {
				return fmt.Errorf("the journal keeps what the script printed: %+v", entry)
			}
			return nil
		})
	})
	step(sc, `^the confirmation of the script carries the summary "([^"]+)"$`, func(want string) error {
		return with(func(world *cliWorld) error {
			summaries, err := world.scriptSummaries()
			if err != nil {
				return err
			}
			explaining, written := summaries.state()
			if len(explaining) != 1 || !explaining[0] || len(written) != 1 || written[0] != want {
				return fmt.Errorf("announced %v, summaries %q, want %q", explaining, written, want)
			}
			return nil
		})
	})
	step(sc, `^the confirmation of the script announces no summary$`, func() error {
		return with(func(world *cliWorld) error {
			summaries, err := world.scriptSummaries()
			if err != nil {
				return err
			}
			explaining, written := summaries.state()
			if len(explaining) != 1 || explaining[0] || len(written) != 0 {
				return fmt.Errorf("announced %v, summaries %q, want none", explaining, written)
			}
			return nil
		})
	})
}
