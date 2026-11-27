package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of projects and their conversations (E30-2), on the projects'
// world (projects_world_test.go).

func init() {
	registerProjectSteps(initProjectsGiven)
	registerProjectSteps(initProjectsWhen)
	registerProjectSteps(initProjectsThen)
	registerProjectSteps(initProjectsMoveThen)
}

// inProject is the regexp of "no project" or "the project "name"".
const inProject = `(no project|the project "([^"]+)")`

// projectOf returns the id of the project a step names, "" for no project.
func (w *projectsWorld) projectOf(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	return w.projectID(name)
}

func initProjectsGiven(sc *godog.ScenarioContext) {
	setRules := func(t *godog.Table) error {
		return withProjects(func(w *projectsWorld) error { w.settings.Permissions = rulesTable(t); return nil })
	}
	step(sc, `^the user's rules for projects are:$`, setRules)
	step(sc, `^the user has since made their rules for projects:$`, setRules)
	step(sc, `^the project "([^"]+)" exists$`, func(ctx context.Context, name string) error {
		return withProjects(func(w *projectsWorld) error { _, err := w.service.Create(ctx, name); return err })
	})
	step(sc, `^the projects "([^"]+)" and "([^"]+)" exist$`, func(ctx context.Context, a, b string) error {
		return withProjects(func(w *projectsWorld) error {
			if _, err := w.service.Create(ctx, a); err != nil {
				return err
			}
			_, err := w.service.Create(ctx, b)
			return err
		})
	})
	step(sc, `^the user (?:starts|can start) a conversation in the project "([^"]+)"$`, func(ctx context.Context, name string) error {
		return withProjects(func(w *projectsWorld) error { return w.startIn(ctx, name) })
	})
	step(sc, `^a conversation in `+inProject+`$`, func(ctx context.Context, _, name string) error {
		return withProjects(func(w *projectsWorld) error { return w.startIn(ctx, name) })
	})
	step(sc, `^a conversation in no project whose own settings are:$`, func(ctx context.Context, t *godog.Table) error {
		return withProjects(func(w *projectsWorld) error {
			if err := w.startIn(ctx, ""); err != nil {
				return err
			}
			return w.hist.UpdateConversationSettings(ctx, w.conv, func(set *ports.ConversationSettings, _ bool) error {
				set.Permissions = rulesTable(t)
				return nil
			})
		})
	})
	step(sc, `^the conversation trusts "([^"]+)" even when contaminated in its settings$`, func(ctx context.Context, tool string) error {
		return withProjects(func(w *projectsWorld) error {
			return w.hist.UpdateConversationSettings(ctx, w.conv, func(set *ports.ConversationSettings, _ bool) error {
				set.ContaminatedGrants = append(set.ContaminatedGrants, ports.Grant{Tool: tool})
				return nil
			})
		})
	})
	step(sc, `^the conversation searches in its own scope "([^"]+)"$`, func(ctx context.Context, id string) error {
		return withProjects(func(w *projectsWorld) error {
			return w.hist.UpdateConversationSettings(ctx, w.conv, func(set *ports.ConversationSettings, _ bool) error {
				set.Scope = id
				return nil
			})
		})
	})
	step(sc, `^the user works in an incognito conversation$`, func(ctx context.Context) error {
		return withProjects(func(w *projectsWorld) error {
			if err := w.hist.Activate(ctx); err != nil {
				return err
			}
			w.conv = w.hist.Current()
			return nil
		})
	})
}

// startIn starts a conversation in the project of that name, or in none
// for "", as the interface does.
func (w *projectsWorld) startIn(ctx context.Context, name string) error {
	if name == "" {
		c, err := w.conversations.Create(ctx)
		w.conv = ports.ConversationID(c.ID)
		return err
	}
	id, err := w.projectID(name)
	if err != nil {
		return err
	}
	c, err := w.service.CreateConversation(ctx, id)
	w.conv = ports.ConversationID(c.ID)
	return err
}

func initProjectsWhen(sc *godog.ScenarioContext) {
	step(sc, `^the user creates the project "([^"]*)"$`, func(ctx context.Context, name string) error {
		return withProjects(func(w *projectsWorld) error { _, w.err = w.service.Create(ctx, name); return nil })
	})
	step(sc, `^kleia\.db is reopened with the projects$`, func() error {
		return withProjects(func(w *projectsWorld) error { return w.reopen() })
	})
	step(sc, `^the user renames the project "([^"]+)" to "([^"]+)"$`, func(ctx context.Context, name, to string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			return w.service.Rename(ctx, id, to)
		})
	})
	step(sc, `^the user (archives|unarchives) the project "([^"]+)"$`, func(ctx context.Context, verb, name string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			return w.service.SetArchived(ctx, id, verb == "archives")
		})
	})
	step(sc, `^the user moves the conversation to `+inProject+`$`, func(ctx context.Context, _, name string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectOf(name)
			if err != nil {
				return err
			}
			w.report, w.err = w.service.MoveConversation(ctx, string(w.conv), id)
			return nil
		})
	})
	deletes := func(mode string) func(context.Context, string) error {
		return func(ctx context.Context, name string) error {
			return withProjects(func(w *projectsWorld) error {
				id, err := w.projectID(name)
				if err != nil {
					return err
				}
				w.err = w.service.Delete(ctx, id, mode)
				return nil
			})
		}
	}
	step(sc, `^the user deletes the project "([^"]+)" without saying what to do with its conversations$`, deletes(""))
	step(sc, `^the user deletes the project "([^"]+)" and moves its conversations out$`, deletes("move_out"))
	step(sc, `^the user deletes the project "([^"]+)" with its conversations$`, deletes("delete_conversations"))
}

func initProjectsThen(sc *godog.ScenarioContext) {
	step(sc, `^the projects are:$`, func(ctx context.Context, t *godog.Table) error {
		return withProjects(func(w *projectsWorld) error {
			list, err := w.service.List(ctx)
			if err != nil {
				return err
			}
			var got, want []string
			for _, p := range list {
				got = append(got, fmt.Sprintf("%s|%v", p.Name, p.Archived))
			}
			for _, r := range t.Rows[1:] {
				want = append(want, fmt.Sprintf("%s|%v", r.Cells[0].Value, r.Cells[1].Value == "yes"))
			}
			if !slices.Equal(got, want) {
				return fmt.Errorf("projects %v, want %v", got, want)
			}
			return nil
		})
	})
	step(sc, `^there is no project$`, func(ctx context.Context) error {
		return withProjects(func(w *projectsWorld) error {
			if list, err := w.service.List(ctx); err != nil || len(list) > 0 {
				return fmt.Errorf("projects %+v, %w", list, err)
			}
			return nil
		})
	})
	step(sc, `^the project change is refused with the code "([^"]+)"$`, func(code string) error {
		return withProjects(func(w *projectsWorld) error { return w.refusedWith(code) })
	})
	step(sc, `^starting a conversation in the project "([^"]+)" is refused with the code "([^"]+)"$`, func(ctx context.Context, name, code string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			_, w.err = w.service.CreateConversation(ctx, id)
			return w.refusedWith(code)
		})
	})
	step(sc, `^the conversation belongs to `+inProject+`$`, func(ctx context.Context, _, name string) error {
		return withProjects(func(w *projectsWorld) error {
			p, found, err := w.resolver.ProjectOf(ctx, w.conv)
			if err != nil || found != (name != "") || p.Name != name {
				return fmt.Errorf("project %q (found %v), want %q: %w", p.Name, found, name, err)
			}
			return nil
		})
	})
	step(sc, `^the conversations of the project "([^"]+)" are (that conversation only|none)$`, func(ctx context.Context, name, which string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			list, err := w.service.Conversations(ctx, id)
			if err != nil {
				return err
			}
			var got, want []string
			for _, c := range list {
				got = append(got, c.ID)
			}
			if which != "none" {
				want = []string{string(w.conv)}
			}
			if !slices.Equal(got, want) {
				return fmt.Errorf("conversations %v, want %v", got, want)
			}
			return nil
		})
	})
	step(sc, `^the conversation list shows the conversation in `+inProject+`$`, func(ctx context.Context, _, name string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectOf(name)
			if err != nil {
				return err
			}
			list, err := w.conversations.List(ctx)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(list, func(c wails.ConversationSummary) bool { return c.ID == string(w.conv) })
			if i < 0 || list[i].Project != id {
				return fmt.Errorf("conversation %s in the list %+v, want the project %q", w.conv, list, id)
			}
			return nil
		})
	})
	step(sc, `^the conversation no longer exists in the history$`, func(ctx context.Context) error {
		return withProjects(func(w *projectsWorld) error {
			if _, err := w.hist.Load(ctx, w.conv); !errors.Is(err, ports.ErrConversationNotFound) {
				return fmt.Errorf("load: %w", err)
			}
			return nil
		})
	})
}

func initProjectsMoveThen(sc *godog.ScenarioContext) {
	step(sc, `^the conversation's own settings now hold the rules:$`, func(t *godog.Table) error {
		return withProjects(func(w *projectsWorld) error {
			set, err := w.ownSettings()
			if err != nil || !reflect.DeepEqual(set.Permissions, rulesTable(t)) {
				return fmt.Errorf("rules %+v, %w", set.Permissions, err)
			}
			return nil
		})
	})
	step(sc, `^the conversation no longer trusts any tool when contaminated$`, func() error {
		return withProjects(func(w *projectsWorld) error {
			set, err := w.ownSettings()
			if err != nil || len(set.ContaminatedGrants) > 0 {
				return fmt.Errorf("grants %+v, %w", set.ContaminatedGrants, err)
			}
			return nil
		})
	})
	step(sc, `^the conversation no longer chooses its search scope$`, func() error {
		return withProjects(func(w *projectsWorld) error {
			set, err := w.ownSettings()
			if err != nil || set.Scope != "" {
				return fmt.Errorf("scope %q, %w", set.Scope, err)
			}
			return nil
		})
	})
	step(sc, `^the user is told the move dropped the rules "([^"]*)" and the grants "([^"]*)"$`, func(rules, grants string) error {
		return withProjects(func(w *projectsWorld) error {
			split := func(s string) []string {
				return slices.DeleteFunc(strings.Split(s, ", "), func(x string) bool { return x == "" })
			}
			if !slices.Equal(w.report.DroppedRules, split(rules)) || !slices.Equal(w.report.DroppedGrants, split(grants)) {
				return fmt.Errorf("report %+v", w.report)
			}
			return nil
		})
	})
	step(sc, `^the conversation's session approvals are forgotten$`, func() error {
		return withProjects(func(w *projectsWorld) error {
			if !slices.Contains(w.forgotten, w.conv) {
				return fmt.Errorf("forgotten %v, want %s", w.forgotten, w.conv)
			}
			return nil
		})
	})
}
