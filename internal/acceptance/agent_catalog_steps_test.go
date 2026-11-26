package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the catalog of agents (E39-1), on the delegation world of
// delegation_steps_test.go: a scenario writes the profiles of its catalog,
// or takes the standard one Kleia ships, and the sub-agent tools are built
// on it through subagent_seam_test.go. The steps read the rest as the model
// and the interface do: the system prompt and the tools of the sub-agent's
// requests, the description of the delegate tool, the data of the delegate
// call.

// catalogWorld is the catalog of agents a scenario declares, and the
// user's switches of its agents (E39-2), which the scenario may change
// between two messages.
type catalogWorld struct {
	standard bool
	profiles []string
	// configDir holds the user's agents (E39-3); users are their files.
	configDir string
	users     []string

	mu       sync.Mutex
	switches map[string]bool // name → enabled, only the agents the user switched
}

var agentCatalog *catalogWorld

// declared: the scenario has a catalog of agents.
func (c *catalogWorld) declared() bool {
	return c != nil && (c.standard || len(c.profiles) > 0 || c.configDir != "")
}

func (c *catalogWorld) spec() catalogSpec {
	return catalogSpec{standard: c.standard, profiles: c.profiles, switches: c.currentSwitches, configDir: c.configDir}
}

// currentSwitches are the user's switches now, as the settings give them.
func (c *catalogWorld) currentSwitches() map[string]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]bool, len(c.switches))
	for name, on := range c.switches {
		out[name] = on
	}
	return out
}

func (c *catalogWorld) turnOff(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.switches[name] = false
}

// profileNameRe is the name in the front matter of a profile.
var profileNameRe = regexp.MustCompile(`(?m)^name:\s*(\S+)\s*$`)

// prompt is the body of the scenario's profile of an agent: what follows
// its front matter.
func (c *catalogWorld) prompt(name string) (string, error) {
	// The last version of a user's file wins: it may be rewritten.
	users := slices.Clone(c.users)
	slices.Reverse(users)
	for _, p := range slices.Concat(users, c.profiles) {
		m := profileNameRe.FindStringSubmatch(p)
		if m == nil || m[1] != name {
			continue
		}
		parts := strings.SplitN(strings.TrimSpace(p), "\n---\n", 2)
		if len(parts) != 2 {
			return "", fmt.Errorf("the profile of %q has no front matter", name)
		}
		return strings.TrimSpace(parts[1]), nil
	}
	return "", fmt.Errorf("the scenario's catalog has no agent %q", name)
}

// delegatedAgent is the data of a delegate call, as the interface reads it.
type delegatedAgent struct {
	Name  string `json:"name"`
	Agent string `json:"agent"`
}

// offeredDelegate is the delegate tool as the assistant's model is first
// offered it.
func offeredDelegate() (ports.ToolSpec, error) { return offeredDelegateAt(1) }

// offeredDelegateAt is the delegate tool as the assistant's model is
// offered it at its call turn (from 1, across the messages).
func offeredDelegateAt(turn int) (ports.ToolSpec, error) {
	req, err := delegation.assistantRequest(turn)
	if err != nil {
		return ports.ToolSpec{}, err
	}
	for _, t := range req.Tools {
		if t.Name == delegateTool {
			return t, nil
		}
	}
	return ports.ToolSpec{}, fmt.Errorf("the assistant's model is not offered %s", delegateTool)
}

// agentLine is the line of an agent in the delegate tool's description:
// "- <name>: <description>".
func agentLine(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^\s*- ` + regexp.QuoteMeta(name) + `: (\S.*)$`)
}

func initAgentCatalog(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		agentCatalog = &catalogWorld{switches: map[string]bool{}}
		return ctx, nil
	})

	step(sc, `^the catalog holds the agent:$`, func(doc *godog.DocString) error {
		if !profileNameRe.MatchString(doc.Content) {
			return errors.New("the profile names no agent")
		}
		agentCatalog.profiles = append(agentCatalog.profiles, doc.Content)
		return nil
	})
	step(sc, `^the catalog holds only the standard agents Kleia ships$`, func() {
		agentCatalog.standard, agentCatalog.profiles = true, nil
	})

	step(sc, `^the sub-agent's model "([^"]+)" works under the instructions of the agent "([^"]+)"$`, func(id, name string) error {
		prompt, err := agentCatalog.prompt(name)
		if err != nil {
			return err
		}
		m, err := delegation.model(id)
		if err != nil {
			return err
		}
		reqs := m.sub.Requests()
		if len(reqs) == 0 {
			return fmt.Errorf("the sub-agent's model %s was not called", id)
		}
		for i, req := range reqs {
			system := strings.TrimSpace(req.System)
			// The instructions of every sub-agent come first, the agent's after.
			if !strings.HasSuffix(system, prompt) || strings.TrimSpace(strings.TrimSuffix(system, prompt)) == "" {
				return fmt.Errorf("turn %d: the sub-agent works under %q, expected the sub-agents' instructions followed by %q", i+1, system, prompt)
			}
		}
		return nil
	})

	step(sc, `^the delegate call of "([^"]+)" names the agent "([^"]+)", as it starts and once the conversation is reopened$`,
		func(ctx context.Context, name, profile string) error {
			var started *delegatedAgent
			for _, f := range delegation.delegations() {
				var d delegatedAgent
				if json.Unmarshal(f.Data, &d) == nil && d.Name == name {
					started = &d
				}
			}
			if started == nil {
				return fmt.Errorf("no delegate call of %q carries data", name)
			}
			reopened, err := delegation.reopenedDelegates(ctx)
			if err != nil {
				return err
			}
			var late delegatedAgent
			_ = json.Unmarshal(reopened[name], &late)
			if started.Agent != profile || late.Agent != profile {
				return fmt.Errorf("the delegate call of %q names the agent %q as it starts and %q reopened (%s), expected %q",
					name, started.Agent, late.Agent, reopened[name], profile)
			}
			return nil
		})

	step(sc, `^the delegate tool offered to the assistant's model lists the agents:$`, func(table *godog.Table) error {
		spec, err := offeredDelegate()
		if err != nil {
			return err
		}
		for _, row := range table.Rows[1:] {
			name, want := row.Cells[0].Value, row.Cells[1].Value
			m := agentLine(name).FindStringSubmatch(spec.Description)
			if m == nil || strings.TrimSpace(m[1]) != want {
				return fmt.Errorf("the delegate tool's description %q does not list %q as %q", spec.Description, name, want)
			}
		}
		return nil
	})
	step(sc, `^the delegate tool offered to the assistant's model lists the agents "([^"]+)", each with its description$`, func(list string) error {
		spec, err := offeredDelegate()
		if err != nil {
			return err
		}
		for _, name := range strings.Split(list, ", ") {
			if !agentLine(name).MatchString(spec.Description) {
				return fmt.Errorf("the delegate tool's description %q does not list the agent %q with a description", spec.Description, name)
			}
		}
		return nil
	})

	// The switches of the agents (E39-2).
	step(sc, `^the user turned off the agent "([^"]+)"$`, func(name string) { agentCatalog.turnOff(name) })
	step(sc, `^the user has requested "([^"]*)"$`, func(ctx context.Context, text string) error {
		return delegation.ask(ctx, text)
	})
	step(sc, `^(?:at turn (\d+), )?the delegate tool offered to the assistant's model lists only the agents "([^"]+)"$`,
		func(turn, list string) error {
			n := 1
			if turn != "" {
				var err error
				if n, err = strconv.Atoi(turn); err != nil {
					return err
				}
			}
			spec, err := offeredDelegateAt(n)
			if err != nil {
				return err
			}
			want := strings.Split(list, ", ")
			var got []string
			for _, m := range anyAgentLine.FindAllStringSubmatch(spec.Description, -1) {
				got = append(got, m[1])
			}
			if strings.Join(got, ", ") != strings.Join(want, ", ") {
				return fmt.Errorf("at turn %d, the delegate tool lists the agents %q, expected only %q (description: %q)",
					n, got, want, spec.Description)
			}
			return nil
		})
}

// anyAgentLine is the line of any agent in the delegate tool's description.
var anyAgentLine = regexp.MustCompile(`(?m)^\s*- ([a-z0-9][a-z0-9-]*): \S`)
