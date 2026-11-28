package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the project permissions (E30-3, ADR 0082 § Permissions), on the
// projects' world: a security core wired as the composition root wires it,
// over the world's history, project resolver and project service, with the
// world's tools registered (files.write has a side effect).

func init() {
	registerProjectSteps(initProjectPermissions)
}

// projectCore is the security core of a scenario, built on first use.
type projectCore struct {
	core     *command.Core
	tools    *registry.Registry
	approver *commandtest.Approver
	journal  *commandtest.Journal
	result   command.Result
}

var pcore *projectCore

// projectCoreOf builds the core over the world: the user's rules with the
// built-in default of permissions.request, each conversation's rules, its
// project's, and the grants saved through the history and the project
// service.
func projectCoreOf(w *projectsWorld) (*projectCore, error) {
	if pcore != nil {
		return pcore, nil
	}
	rules, err := policy.WithDefaults(w.settings.Permissions, ports.PermissionRule{Pattern: command.PermissionRequestName, Level: ports.LevelAuto})
	if err != nil {
		return nil, err
	}
	c := &projectCore{approver: &commandtest.Approver{}, journal: &commandtest.Journal{}, tools: registry.New()}
	c.core, err = command.NewCore(command.Deps{
		Policy:      rules,
		Approver:    c.approver,
		Journal:     c.journal,
		Permissions: w.hist.Permissions(),
		Projects:    w.resolver,
		Grants:      project.NewGrants(w.hist.Grants(), w.resolver, func() *project.Service { return w.projects }),
		IsIncognito: w.hist.IsIncognito,
	})
	if err != nil {
		return nil, err
	}
	for _, name := range projectTools {
		h := commandtest.NewHandler(name)
		if name == "files.write" || name == "email.send" {
			h.Impact = command.SideEffect
		}
		cmd, err := c.core.Wrap(h)
		if err != nil {
			return nil, err
		}
		if err := c.tools.Register(cmd); err != nil {
			return nil, err
		}
	}
	req, err := c.core.Wrap(c.core.PermissionRequest(c.tools.Lookup))
	if err != nil {
		return nil, err
	}
	if err := c.tools.Register(req); err != nil {
		return nil, err
	}
	pcore = c
	return c, nil
}

// withProjectCore runs a step on the world and its core.
func withProjectCore(fn func(*projectsWorld, *projectCore) error) error {
	return withProjects(func(w *projectsWorld) error {
		c, err := projectCoreOf(w)
		if err != nil {
			return err
		}
		return fn(w, c)
	})
}

// call has the model of conv call a tool.
func (c *projectCore) call(ctx context.Context, conv ports.ConversationID, contaminated bool, tool string, args any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	inv := command.Invocation{Conversation: conv, Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}}, Contaminated: contaminated}
	c.result, err = c.tools.Execute(ctx, inv, ports.ToolCall{ID: "call", Name: tool, Args: raw})
	return err
}

// runsWithoutAsking calls a tool in conv and checks it ran with no dialog.
func (c *projectCore) runsWithoutAsking(ctx context.Context, conv ports.ConversationID, tool string) error {
	before := len(c.approver.Requests())
	if err := c.call(ctx, conv, false, tool, map[string]any{}); err != nil {
		return err
	}
	if c.result.Status != command.StatusSuccess || len(c.approver.Requests()) != before {
		return fmt.Errorf("status %q after %d dialogs, want it run without asking", c.result.Status, len(c.approver.Requests())-before)
	}
	return nil
}

// answer is the structured answer of the last permission request.
func (c *projectCore) answer() (command.RequestAnswer, error) {
	var a command.RequestAnswer
	if c.result.Status != command.StatusSuccess {
		return a, fmt.Errorf("the request ended %q: %s", c.result.Status, c.result.Note)
	}
	err := json.Unmarshal(c.result.Output.Data, &a)
	return a, err
}

// projectRules are the rules the project of that name holds.
func (w *projectsWorld) projectRules(ctx context.Context, name string) ([]ports.PermissionRule, error) {
	id, err := w.projectID(name)
	if err != nil {
		return nil, err
	}
	p, err := w.projects.Get(ctx, ports.ProjectID(id))
	return p.Permissions, err
}

func initProjectPermissions(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		pcore = nil
		return ctx, nil
	})
	initProjectPermissionsGiven(sc)
	initProjectPermissionsWhen(sc)
	initProjectPermissionsThen(sc)
}

func initProjectPermissionsGiven(sc *godog.ScenarioContext) {
	step(sc, `^the project "([^"]+)" gives "([^"]+)" the level "([^"]+)"$`, func(ctx context.Context, name, tool, level string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			return w.service.SetToolLevel(ctx, id, tool, level)
		})
	})
	step(sc, `^the user trusts "([^"]+)" even when contaminated on the page of the project "([^"]+)"$`, func(ctx context.Context, tool, name string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			return w.service.SetContaminatedGrants(ctx, id, []wails.GrantView{{Tool: tool}})
		})
	})
	step(sc, `^the project conversation's own rules give "([^"]+)" the level "([^"]+)"$`, func(ctx context.Context, tool, level string) error {
		return withProjects(func(w *projectsWorld) error {
			return w.hist.UpdateConversationSettings(ctx, w.conv, func(set *ports.ConversationSettings, _ bool) error {
				set.Permissions = policy.WithLevel(set.Permissions, tool, ports.PermissionLevel(level))
				return nil
			})
		})
	})
	step(sc, `^the user will grant the next permission request for this project$`, func() error {
		return withProjectCore(func(_ *projectsWorld, c *projectCore) error {
			c.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
				return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeProject}, nil
			}
			return nil
		})
	})
}

func initProjectPermissionsWhen(sc *godog.ScenarioContext) {
	step(sc, `^the model of the (contaminated )?project conversation calls "([^"]+)"$`, func(ctx context.Context, contaminated, tool string) error {
		return withProjectCore(func(w *projectsWorld, c *projectCore) error {
			return c.call(ctx, w.conv, contaminated != "", tool, map[string]any{})
		})
	})
	step(sc, `^the model of the (contaminated )?project conversation asks for "([^"]+)" at the level "([^"]+)"$`, func(ctx context.Context, contaminated, tool, level string) error {
		return withProjectCore(func(w *projectsWorld, c *projectCore) error {
			return c.call(ctx, w.conv, contaminated != "", command.PermissionRequestName, map[string]any{"tool": tool, "level": level, "reason": "the task needs it"})
		})
	})
	step(sc, `^the user gives "([^"]+)" the level "([^"]+)" on the page of the project "([^"]+)"$`, func(ctx context.Context, tool, level, name string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			w.err = w.service.SetToolLevel(ctx, id, tool, level)
			return nil
		})
	})
}

func initProjectPermissionsThen(sc *godog.ScenarioContext) {
	step(sc, `^the project conversation's call asks the user first$`, func() error {
		return withProjectCore(func(_ *projectsWorld, c *projectCore) error {
			if n := len(c.approver.Requests()); n != 1 {
				return fmt.Errorf("%d dialogs, want 1", n)
			}
			return nil
		})
	})
	step(sc, `^a conversation in no project still runs "([^"]+)" without asking$`, func(ctx context.Context, tool string) error {
		return withProjectCore(func(w *projectsWorld, c *projectCore) error {
			other, err := w.conversations.Create(ctx)
			if err != nil {
				return err
			}
			return c.runsWithoutAsking(ctx, ports.ConversationID(other.ID), tool)
		})
	})
	step(sc, `^another conversation of the project "([^"]+)" now runs "([^"]+)" without asking$`, func(ctx context.Context, name, tool string) error {
		return withProjectCore(func(w *projectsWorld, c *projectCore) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			other, err := w.service.CreateConversation(ctx, id)
			if err != nil {
				return err
			}
			return c.runsWithoutAsking(ctx, ports.ConversationID(other.ID), tool)
		})
	})
	step(sc, `^the project permission request is answered "([^"]+)"(?: for the scope "([^"]+)")?$`, func(status, scope string) error {
		return withProjectCore(func(_ *projectsWorld, c *projectCore) error {
			a, err := c.answer()
			if err != nil {
				return err
			}
			if string(a.Status) != status || (scope != "" && string(a.Scope) != scope) {
				return fmt.Errorf("answer %+v, want the status %q and the scope %q", a, status, scope)
			}
			return nil
		})
	})
	step(sc, `^no dialog was opened for the project conversation$`, func() error {
		return withProjectCore(func(_ *projectsWorld, c *projectCore) error {
			if n := len(c.approver.Requests()); n != 0 {
				return fmt.Errorf("%d dialogs opened", n)
			}
			return nil
		})
	})
	step(sc, `^the permission dialog offered "([^"]+)"$`, func(want string) error {
		return withProjectCore(func(_ *projectsWorld, c *projectCore) error {
			reqs := c.approver.Requests()
			if len(reqs) == 0 {
				return errors.New("no dialog opened")
			}
			var got []string
			for _, s := range reqs[len(reqs)-1].Scopes {
				got = append(got, string(s))
			}
			if strings.Join(got, ", ") != want {
				return fmt.Errorf("scopes offered %v, want %s", got, want)
			}
			return nil
		})
	})
	step(sc, `^the project "([^"]+)" holds no rule$`, func(ctx context.Context, name string) error {
		return withProjects(func(w *projectsWorld) error {
			rules, err := w.projectRules(ctx, name)
			if err != nil || len(rules) > 0 {
				return fmt.Errorf("rules %+v, %w", rules, err)
			}
			return nil
		})
	})
	step(sc, `^the project "([^"]+)" gives "([^"]+)" the level "([^"]+)" in its rules$`, func(ctx context.Context, name, tool, level string) error {
		return withProjects(func(w *projectsWorld) error {
			rules, err := w.projectRules(ctx, name)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(rules, func(r ports.PermissionRule) bool { return r.Pattern == tool })
			if i < 0 || string(rules[i].Level) != level {
				return fmt.Errorf("rules %+v, want %s at %s", rules, tool, level)
			}
			return nil
		})
	})
	step(sc, `^the project conversation's call runs without asking, on the project's grant$`, func() error {
		return withProjectCore(func(_ *projectsWorld, c *projectCore) error {
			if c.result.Status != command.StatusSuccess || len(c.approver.Requests()) != 0 {
				return fmt.Errorf("status %q after %d dialogs", c.result.Status, len(c.approver.Requests()))
			}
			entries := c.journal.Entries()
			if len(entries) == 0 || entries[len(entries)-1].Grant == nil || entries[len(entries)-1].Grant.Scope != ports.ScopeProject {
				return fmt.Errorf("journal %+v, want the call on the project's grant", entries)
			}
			return nil
		})
	})
}
