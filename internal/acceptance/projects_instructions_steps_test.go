package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Steps of the instructions and model of a project (E30-6), on the
// projects' world (projects_world_test.go): the real session.Manager over
// the history, wired as the composition root wires it (the conversations'
// settings and the project resolver for the system prompt, its model
// switch for the project service), each message a real turn whose model
// is scripted (llmtest).
type projectInstructionsWorld struct {
	sessions *session.Manager
	models   *wails.ModelService
	// system and model are those of the first request of the last message.
	system, model string
}

var (
	// projectModelsOffered are the models offered in the scenario.
	projectModelsOffered = &projectModelsCatalog{}
	pinw                 *projectInstructionsWorld
)

func init() { registerProjectSteps(initProjectInstructions) }

// projectModelsCatalog is the user's configured models: those offered in
// the settings, the first being the default one. Each model call gets a
// scripted LLM, kept to read its request.
type projectModelsCatalog struct {
	mu        sync.Mutex
	available []session.ModelInfo
	last      *llmtest.LLM
}

func (c *projectModelsCatalog) set(models ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.available = nil
	for _, m := range models {
		provider, model, _ := strings.Cut(m, "/")
		c.available = append(c.available, session.ModelInfo{Model: session.Model{Provider: provider, Model: model}})
	}
}

func (c *projectModelsCatalog) Available() []session.ModelInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]session.ModelInfo(nil), c.available...)
}

func (*projectModelsCatalog) Discover(context.Context, session.Model) {}

func (c *projectModelsCatalog) LLM(string, string) (ports.LLM, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last = llmtest.New(llmtest.Text("Done."))
	return c.last, nil
}

func (c *projectModelsCatalog) Default() (session.Model, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.available) == 0 {
		return session.Model{}, false
	}
	return c.available[0].Model, true
}

// projectModelSwitch builds the sessions of the scenario over the world's
// history and gives the project service their model switch.
func projectModelSwitch(w *projectsWorld) project.Models {
	m, err := session.New(session.Deps{
		Store: w.hist, Models: projectModelsOffered, System: "You are Kleia.",
		Settings: w.hist.Settings(), Projects: project.NewResolver(w.hist.Settings(), w.db),
		Changed: func(ports.ConversationID) {},
	})
	if err != nil {
		panic(err) // the store and the models are given
	}
	pinw = &projectInstructionsWorld{sessions: m, models: wails.NewModelService(m, projectModelsOffered, nil, nil)}
	return session.NewModelSwitch(m)
}

// send writes a message in the scenario's conversation and keeps its
// first request.
func (s *projectInstructionsWorld) send(ctx context.Context, conv ports.ConversationID, text string) error {
	done, err := s.sessions.Start(ctx, conv, text)
	if err != nil {
		return err
	}
	if err := <-done; err != nil {
		return err
	}
	projectModelsOffered.mu.Lock()
	llm := projectModelsOffered.last
	projectModelsOffered.mu.Unlock()
	if llm == nil || len(llm.Requests()) == 0 {
		return errors.New("no request sent")
	}
	req := llm.Requests()[0]
	s.system, s.model = req.System, req.Model
	return nil
}

func initProjectInstructions(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		projectModelsOffered.set("anthropic/claude-sonnet-5-5", "anthropic/claude-opus-5-5")
		pinw = nil
		return ctx, nil
	})
	step(sc, `^the models offered to the projects are "([^"]+)", the default, and "([^"]+)"$`, func(def, other string) error {
		projectModelsOffered.set(def, other)
		return nil
	})
	step(sc, `^the models offered to the projects are now "([^"]+)" only$`, func(only string) error {
		projectModelsOffered.set(only)
		return nil
	})
	step(sc, `^the user sets the instructions of the project "([^"]+)" to "([^"]*)"$`, func(ctx context.Context, name, text string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			return w.service.SetInstructions(ctx, id, text)
		})
	})
	step(sc, `^the user sets the model of the project "([^"]+)" to "([^"]+)"$`, func(ctx context.Context, name, m string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			provider, model, _ := strings.Cut(m, "/")
			return w.service.SetModel(ctx, id, provider, model)
		})
	})
	step(sc, `^the own instructions of that project conversation are "([^"]*)"$`, func(ctx context.Context, text string) error {
		return withProjects(func(w *projectsWorld) error {
			return w.hist.UpdateConversationSettings(ctx, w.conv, func(set *ports.ConversationSettings, _ bool) error {
				set.Instructions = text
				return nil
			})
		})
	})
	step(sc, `^the user writes "([^"]*)" in the project conversation$`, func(ctx context.Context, text string) error {
		return withProjects(func(w *projectsWorld) error { return pinw.send(ctx, w.conv, text) })
	})
	step(sc, `^the system prompt of that project message is:$`, func(doc *godog.DocString) error {
		if pinw == nil {
			return errors.New("no message was written")
		}
		return sameText("system prompt", pinw.system, doc.Content)
	})
	step(sc, `^the project conversation runs on "([^"]+)"$`, func(ctx context.Context, want string) error {
		return withProjects(func(w *projectsWorld) error {
			sel, err := pinw.models.Selection(ctx, string(w.conv))
			if err != nil {
				return err
			}
			if sel == nil {
				return errors.New("the conversation has no model")
			}
			if got := sel.Provider + "/" + sel.Model; got != want {
				return fmt.Errorf("the conversation runs on %s, want %s", got, want)
			}
			return nil
		})
	})
	step(sc, `^the next project message is sent to "([^"]+)"$`, func(ctx context.Context, want string) error {
		return withProjects(func(w *projectsWorld) error {
			if err := pinw.send(ctx, w.conv, "Hello"); err != nil {
				return err
			}
			if pinw.model != want {
				return fmt.Errorf("the message was sent to %s, want %s", pinw.model, want)
			}
			return nil
		})
	})
	step(sc, `^the user is told the move (changed|did not change) the model of the conversation$`, func(verb string) error {
		return withProjects(func(w *projectsWorld) error {
			if w.err != nil {
				return fmt.Errorf("the move failed: %w", w.err)
			}
			if want := verb == "changed"; w.report.ModelChanged != want {
				return fmt.Errorf("the move reports a model change %t, want %t", w.report.ModelChanged, want)
			}
			return nil
		})
	})
}
