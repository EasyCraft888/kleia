package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Steps of the search scope of a project (E30-4), on the projects' world
// (projects_world_test.go): the real SQLite knowledge index filled with
// fake vectors, knowledge.search wired as the composition root wires it
// (knowledge.ConversationScope over the history's settings and the
// project resolver) and wrapped by the real security core, and the real
// ConversationSettingsService the conversation panel calls.
type projectScopeWorld struct {
	dir      string
	index    *sqlite.Knowledge
	search   *command.Command
	settings *wails.ConversationSettingsService
	result   command.Result
	// chooseErr is the failure of the conversation's own choice of scope.
	chooseErr error
}

const projectScopeDims = 64

var (
	// projectScopes are the user's search settings of the scenario; the
	// project service and the search read them at each use.
	projectScopes ports.KnowledgeSettings
	psw           *projectScopeWorld
)

func init() { registerProjectSteps(initProjectScope) }

// projectKnowledge returns the user's current search settings.
func projectKnowledge() ports.KnowledgeSettings { return projectScopes }

// projectScope returns the scope world of the scenario, built on first
// use over the projects' world.
func projectScope(ctx context.Context, w *projectsWorld) (*projectScopeWorld, error) {
	if psw != nil {
		return psw, nil
	}
	dir, err := os.MkdirTemp("", "kleia-project-scope-")
	if err != nil {
		return nil, err
	}
	s := &projectScopeWorld{dir: dir}
	psw = s
	if s.index, err = sqlite.OpenKnowledge(ctx, filepath.Join(dir, "knowledge.db"), nil); err != nil {
		return nil, err
	}
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: projectScopeDims})
	if _, err := s.index.SetModel(ctx, emb.Model()); err != nil {
		return nil, err
	}
	p, err := policy.WithDefaults(nil, knowledge.Defaults()...)
	if err != nil {
		return nil, err
	}
	core, err := command.NewCore(command.Deps{
		Policy: p, Approver: &commandtest.Approver{Log: &commandtest.Log{}}, Journal: &commandtest.Journal{Log: &commandtest.Log{}},
		Timeout: agentToolTimeout, Permissions: w.hist.Permissions(),
	})
	if err != nil {
		return nil, err
	}
	s.search, err = core.Wrap(knowledge.NewSearch(knowledge.SearchDeps{
		Index: s.index, Embedder: func() (ports.Embedder, error) { return emb, nil },
		Scope: knowledge.ConversationScope(projectKnowledge, w.hist.Settings(), w.resolver),
	}))
	if err != nil {
		return nil, err
	}
	s.settings = wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: w.hist.Settings(), Ceiling: core.Policy, Tools: func() []string { return []string{knowledge.SearchName} },
		Defaults: func() []ports.PermissionRule { return nil }, Forget: core.ForgetConversation, Knowledge: projectKnowledge,
		Projects: w.resolver,
	})
	return s, err
}

// withProjectScope runs a step on both worlds of the scenario.
func withProjectScope(ctx context.Context, fn func(*projectsWorld, *projectScopeWorld) error) error {
	return withProjects(func(w *projectsWorld) error {
		s, err := projectScope(ctx, w)
		if err != nil {
			return err
		}
		return fn(w, s)
	})
}

func initProjectScope(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		projectScopes = ports.KnowledgeSettings{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if psw != nil {
			if psw.index != nil {
				_ = psw.index.Close()
			}
			_ = os.RemoveAll(psw.dir)
			psw = nil
		}
		return ctx, nil
	})
	initProjectScopeGiven(sc)
	initProjectScopeWhen(sc)
	initProjectScopeThen(sc)
}

func initProjectScopeGiven(sc *godog.ScenarioContext) {
	step(sc, `^the search scopes of the projects, the first being the default one:$`, func(t *godog.Table) error {
		for i, r := range t.Rows[1:] {
			projectScopes.Scopes = append(projectScopes.Scopes, ports.KnowledgeScope{
				ID: r.Cells[0].Value, Name: r.Cells[1].Value,
				Sources: []ports.KnowledgeScopeSource{{Kind: ports.KnowledgeFile, Ref: r.Cells[2].Value}},
			})
			if i == 0 {
				projectScopes.DefaultScope = r.Cells[0].Value
			}
		}
		return nil
	})
	step(sc, `^the indexed passages of the projects' search scopes:$`, func(ctx context.Context, t *godog.Table) error {
		return withProjectScope(ctx, func(_ *projectsWorld, s *projectScopeWorld) error {
			for _, r := range t.Rows[1:] {
				text := r.Cells[1].Value
				src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: r.Cells[0].Value}}
				if err := s.index.Upsert(ctx, src, []ports.KnowledgeChunk{{Text: text, Vector: embeddertest.Vector(text, projectScopeDims)}}); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

func initProjectScopeWhen(sc *godog.ScenarioContext) {
	step(sc, `^the user sets the search scope of the project "([^"]+)" to "([^"]+)"$`, func(ctx context.Context, name, scopeID string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			w.err = w.service.SetScope(ctx, id, scopeID)
			return nil
		})
	})
	step(sc, `^the user deletes the projects' search scope "([^"]+)"$`, func(scopeID string) error {
		projectScopes.Scopes = slices.DeleteFunc(projectScopes.Scopes, func(s ports.KnowledgeScope) bool { return s.ID == scopeID })
		return nil
	})
	step(sc, `^knowledge\.search runs in that conversation for "([^"]+)"$`, func(ctx context.Context, query string) error {
		return withProjectScope(ctx, func(w *projectsWorld, s *projectScopeWorld) error {
			args, err := json.Marshal(map[string]string{"query": query})
			if err != nil {
				return err
			}
			s.result, err = s.search.Execute(ctx, command.Invocation{Conversation: w.conv}, args)
			return err
		})
	})
	step(sc, `^the user chooses the search scope "([^"]+)" in the settings of that conversation$`, func(ctx context.Context, scopeID string) error {
		return withProjectScope(ctx, func(w *projectsWorld, s *projectScopeWorld) error {
			s.chooseErr = s.settings.SetScope(ctx, string(w.conv), scopeID)
			return nil
		})
	})
}

func initProjectScopeThen(sc *godog.ScenarioContext) {
	step(sc, `^the project search finds only passages of "([^"]+)"$`, func(ctx context.Context, want string) error {
		return withProjectScope(ctx, func(w *projectsWorld, s *projectScopeWorld) error {
			if w.err != nil {
				return fmt.Errorf("the project's scope was not set: %w", w.err)
			}
			if s.result.Status != command.StatusSuccess {
				return fmt.Errorf("search %s: %s", s.result.Status, s.result.Note)
			}
			var data knowledge.Results
			if err := json.Unmarshal(s.result.Output.Data, &data); err != nil {
				return fmt.Errorf("results: %w", err)
			}
			if len(data.Results) == 0 {
				return errors.New("nothing found")
			}
			for _, r := range data.Results {
				if r.Source != want {
					return fmt.Errorf("found a passage of %s: %+v", r.Source, data.Results)
				}
			}
			return nil
		})
	})
	step(sc, `^the scope choice of that conversation is refused with the code "([^"]+)"$`, func(ctx context.Context, code string) error {
		return withProjectScope(ctx, func(w *projectsWorld, s *projectScopeWorld) error {
			w.err = s.chooseErr
			return w.refusedWith(code)
		})
	})
	step(sc, `^the settings of that conversation show the project's search scope "([^"]+)", read-only$`, func(ctx context.Context, scopeID string) error {
		return withProjectScope(ctx, func(w *projectsWorld, s *projectScopeWorld) error {
			v, err := panelScope(ctx, w, s)
			if err != nil || v.Scope != scopeID || !v.ScopeFromProject || v.ScopeMissing {
				return fmt.Errorf("settings %+v, %w", v, err)
			}
			return nil
		})
	})
	step(sc, `^the settings of that conversation report the project's search scope "([^"]+)" as missing$`, func(ctx context.Context, scopeID string) error {
		return withProjectScope(ctx, func(w *projectsWorld, s *projectScopeWorld) error {
			v, err := panelScope(ctx, w, s)
			if err != nil || v.Scope != scopeID || !v.ScopeFromProject || !v.ScopeMissing {
				return fmt.Errorf("settings %+v, %w", v, err)
			}
			return nil
		})
	})
	step(sc, `^the project "([^"]+)" names no search scope$`, func(ctx context.Context, name string) error {
		return withProjects(func(w *projectsWorld) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			p, err := w.service.Get(ctx, id)
			if err != nil || p.Scope != "" {
				return fmt.Errorf("project %+v, %w", p, err)
			}
			return nil
		})
	})
}

// scopeView is the search scope of a conversation as the conversation
// panel reads it.
type scopeView struct {
	Scope            string `json:"scope"`
	ScopeMissing     bool   `json:"scopeMissing"`
	ScopeFromProject bool   `json:"scopeFromProject"`
}

// panelScope reads the conversation's scope as the frontend receives it.
func panelScope(ctx context.Context, w *projectsWorld, s *projectScopeWorld) (scopeView, error) {
	var v scopeView
	set, err := s.settings.Get(ctx, string(w.conv))
	if err != nil {
		return v, err
	}
	raw, err := json.Marshal(set)
	if err != nil {
		return v, err
	}
	return v, json.Unmarshal(raw, &v)
}
