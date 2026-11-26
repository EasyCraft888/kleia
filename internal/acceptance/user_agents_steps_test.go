package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the user's own agents (E39-3), on the Sub-agents world of
// background_delegation_steps_test.go: a real settings file and the
// "agents" folder of its configuration folder, the settings service of
// subagent_seam_test.go given the tools the scenario declares. The same
// folder is the one the delegate tool's catalog reads (agentCatalog), so a
// scenario writes the user's files once and reads them from the settings
// and from the assistant's side. The steps read what the frontend reads
// (the subAgents section of the settings view, on the wire) and what the
// user finds on disk.

// userAgentsFolder is the folder of the user's agents in a configuration
// folder.
const userAgentsFolder = "agents"

// Defaults of an agent created from its name and tools alone: the
// refusals do not depend on them.
const (
	draftDescription = "Writes the weekly digest of your notes."
	draftPrompt      = "You are the digest agent. List what changed in the notes this week."
)

// userAgentRow is an agent of the Sub-agents section as the frontend reads
// it, its error included (a file the settings cannot read).
type userAgentRow struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Standard    bool     `json:"standard"`
	Enabled     bool     `json:"enabled"`
	Tools       []string `json:"tools"`
	Model       string   `json:"model"`
	Prompt      string   `json:"prompt"`
	Error       *struct {
		Code   string            `json:"code"`
		Params map[string]string `json:"params"`
	} `json:"error"`
}

// eligibleTool is a tool the editor of an agent offers.
type eligibleTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// userAgentsView is the Sub-agents section of a settings view, as the
// frontend reads it.
type userAgentsView struct {
	Agents []userAgentRow `json:"agents"`
	Tools  []eligibleTool `json:"tools"`
}

func subAgentsView(ctx context.Context, svc *wails.SettingsService) (userAgentsView, error) {
	raw, err := json.Marshal(svc.Get(ctx))
	if err != nil {
		return userAgentsView{}, err
	}
	var view struct {
		SubAgents *userAgentsView `json:"subAgents"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		return userAgentsView{}, err
	}
	if view.SubAgents == nil {
		return userAgentsView{}, errors.New("the settings have no Sub-agents section")
	}
	return *view.SubAgents, nil
}

// declaredTools are the tools the assistant has now: the ones the scenario
// declares, read at each call.
func declaredTools() []ports.ToolSpec {
	out := make([]ports.ToolSpec, 0, len(world.order))
	for _, name := range world.order {
		s := world.handlers[name].Spec()
		out = append(out, ports.ToolSpec{Name: s.Name, Description: s.Description, InputSchema: s.InputSchema})
	}
	return out
}

// buildService is the settings service of the scenario: the user's agents
// join it once the scenario has some.
func (w *subAgentSettings) buildService() error {
	if !w.userAgents {
		w.service = subAgentSettingsService(w.store)
		return nil
	}
	svc, err := userAgentSettingsService(w.store, w.dir, declaredTools)
	if err != nil {
		return err
	}
	w.service = svc
	return nil
}

// withUserAgents opens the settings (none changed yet) if the scenario did
// not, and gives them the user's agents of their configuration folder,
// which the delegate tool's catalog reads too.
func (w *subAgentSettings) withUserAgents(ctx context.Context) error {
	if w.store == nil {
		if err := w.open(ctx, nil); err != nil {
			return err
		}
	}
	w.userAgents = true
	agentCatalog.configDir = w.dir
	if len(agentCatalog.profiles) == 0 {
		agentCatalog.standard = true
	}
	return w.buildService()
}

func (w *subAgentSettings) agentsDir() string { return filepath.Join(w.dir, userAgentsFolder) }

// writeAgentFile writes a user's agent file as the user would, outside the
// application.
func (w *subAgentSettings) writeAgentFile(file, content string) error {
	if err := os.MkdirAll(w.agentsDir(), 0o700); err != nil {
		return err
	}
	agentCatalog.users = append(agentCatalog.users, content)
	return os.WriteFile(filepath.Join(w.agentsDir(), file), []byte(content), 0o600)
}

// agentFiles are the files of the agents folder, sorted.
func (w *subAgentSettings) agentFiles() ([]string, error) {
	entries, err := os.ReadDir(w.agentsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	slices.Sort(out)
	return out, nil
}

// draftOf reads the editor's fields from a two-column table: field, value.
func draftOf(table *godog.Table) (agentDraft, error) {
	var d agentDraft
	for _, row := range table.Rows {
		if len(row.Cells) != 2 {
			return d, errors.New("an agent is a table of two columns: field, value")
		}
		value := strings.TrimSpace(row.Cells[1].Value)
		switch row.Cells[0].Value {
		case "name":
			d.Name = value
		case "description":
			d.Description = value
		case "tools":
			d.Tools = splitList(value)
		case "model":
			d.Model = value
		case "prompt":
			d.Prompt = value
		default:
			return d, fmt.Errorf("an agent has no field %q", row.Cells[0].Value)
		}
	}
	return d, nil
}

// splitList reads "a, b": nothing when empty.
func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(p)
	}
	return parts
}

func sameDraft(got, want agentDraft) bool {
	return got.Name == want.Name && got.Description == want.Description && slices.Equal(got.Tools, want.Tools) &&
		got.Model == want.Model && got.Prompt == want.Prompt
}

func userAgentSteps(sc *godog.ScenarioContext, world func() *subAgentSettings) {
	step(sc, `^the user has no agents of their own$`, func(ctx context.Context) error {
		return world().withUserAgents(ctx)
	})
	step(sc, `^the user's agent file "([^"]+)" (?:contains|is rewritten outside Kleia as):$`,
		func(ctx context.Context, file string, doc *godog.DocString) error {
			w := world()
			if err := w.withUserAgents(ctx); err != nil {
				return err
			}
			return w.writeAgentFile(file, doc.Content)
		})

	// The user's actions in the editor of Settings › Sub-agents.
	saved := func(err error) error {
		world().refused = err
		if errors.Is(err, errUserAgentsNotWired) {
			return err
		}
		return nil
	}
	step(sc, `^the user creates in the settings the agent:$`, func(table *godog.Table) error {
		d, err := draftOf(table)
		if err != nil {
			return err
		}
		if err := saved(createUserAgent(world().service, d)); err != nil {
			return err
		}
		if world().refused != nil {
			return fmt.Errorf("the settings refuse the agent: %w", world().refused)
		}
		return nil
	})
	step(sc, `^the user creates in the settings the agent "([^"]+)" with the tools "([^"]+)"$`, func(name, tools string) error {
		return saved(createUserAgent(world().service,
			agentDraft{Name: name, Description: draftDescription, Tools: splitList(tools), Prompt: draftPrompt}))
	})
	step(sc, `^the user edits in the settings the agent "([^"]+)" into:$`, func(name string, table *godog.Table) error {
		d, err := draftOf(table)
		if err != nil {
			return err
		}
		if err := saved(updateUserAgent(world().service, name, d)); err != nil {
			return err
		}
		if world().refused != nil {
			return fmt.Errorf("the settings refuse the edit: %w", world().refused)
		}
		return nil
	})
	step(sc, `^the user deletes in the settings the agent "([^"]+)"$`, func(name string) error {
		if err := saved(deleteUserAgent(world().service, name)); err != nil {
			return err
		}
		if world().refused != nil {
			return fmt.Errorf("the settings refuse the deletion: %w", world().refused)
		}
		return nil
	})

	// What the settings and the disk show.
	step(sc, `^the settings refuse it with the error code "([^"]+)" and the parameters "([^"]*)"$`, func(code, params string) error {
		got := wails.Classify(world().refused)
		if got == nil || string(got.Code) != code {
			return fmt.Errorf("the settings answered %w, expected the refusal %s", world().refused, code)
		}
		if want := parameters(params); fmt.Sprint(got.Params) != fmt.Sprint(want) {
			return fmt.Errorf("the refusal %s carries %v, expected %v", code, got.Params, want)
		}
		return nil
	})
	step(sc, `^the agents folder of the configuration folder holds only "([^"]+)", readable by the user alone$`, func(file string) error {
		w := world()
		files, err := w.agentFiles()
		if err != nil {
			return err
		}
		if !slices.Equal(files, []string{file}) {
			return fmt.Errorf("the agents folder %s holds %q, expected only %q", w.agentsDir(), files, file)
		}
		if runtime.GOOS == "windows" {
			return nil // no Unix modes
		}
		dir, err := os.Stat(w.agentsDir())
		if err != nil {
			return err
		}
		info, err := os.Stat(filepath.Join(w.agentsDir(), file))
		if err != nil {
			return err
		}
		if dir.Mode().Perm() != 0o700 || info.Mode().Perm() != 0o600 {
			return fmt.Errorf("the agents folder is %v and %s is %v, expected 0700 and 0600", dir.Mode().Perm(), file, info.Mode().Perm())
		}
		return nil
	})
	step(sc, `^the agents folder of the configuration folder holds no agent file$`, func() error {
		files, err := world().agentFiles()
		if err != nil {
			return err
		}
		if len(files) > 0 {
			return fmt.Errorf("the agents folder still holds %q", files)
		}
		return nil
	})
	step(sc, `^the agent file "([^"]+)" reads as the agent:$`, func(file string, table *godog.Table) error {
		want, err := draftOf(table)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(filepath.Join(world().agentsDir(), file))
		if err != nil {
			return err
		}
		got, err := readAgentFile(content)
		if err != nil {
			return fmt.Errorf("the file %s is not an agent profile (%w):\n%s", file, err, content)
		}
		if !sameDraft(got, want) {
			return fmt.Errorf("the file %s reads as %+v, expected %+v", file, got, want)
		}
		return nil
	})
	step(sc, `^the settings offer an agent only the tools "([^"]+)", each with its description$`, func(ctx context.Context, list string) error {
		view, err := subAgentsView(ctx, world().service)
		if err != nil {
			return err
		}
		var got []string
		for _, t := range view.Tools {
			if strings.TrimSpace(t.Description) == "" {
				return fmt.Errorf("the settings offer the tool %s without its description", t.Name)
			}
			got = append(got, t.Name)
		}
		if want := splitList(list); !slices.Equal(got, want) {
			return fmt.Errorf("the settings offer an agent the tools %q, expected only %q", got, want)
		}
		return nil
	})
	step(sc, `^the settings list the user's agent files in error:$`, func(ctx context.Context, table *godog.Table) error {
		view, err := subAgentsView(ctx, world().service)
		if err != nil {
			return err
		}
		inError := map[string]userAgentRow{}
		for _, a := range view.Agents {
			if a.Error != nil {
				inError[a.Name] = a
			}
		}
		if len(inError) != len(table.Rows)-1 {
			return fmt.Errorf("the settings list %d agents in error (%+v), expected %d", len(inError), view.Agents, len(table.Rows)-1)
		}
		for _, row := range table.Rows[1:] {
			file, code, with := row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value
			name := strings.TrimSuffix(file, ".md")
			a, ok := inError[name]
			if !ok {
				return fmt.Errorf("the settings do not list the file %s in error: %+v", file, view.Agents)
			}
			if a.Standard || a.Error.Code != code {
				return fmt.Errorf("the file %s is listed as %+v, expected one of the user's, in error with %s", file, a, code)
			}
			for k, v := range parameters(with) {
				if a.Error.Params[k] != v {
					return fmt.Errorf("the error of %s carries %v, expected %s=%s", file, a.Error.Params, k, v)
				}
			}
		}
		return nil
	})
	step(sc, `^at turn (\d+), the delegate tool offered to the assistant's model lists the agent "([^"]+)" as "([^"]+)"$`,
		func(turn int, name, want string) error {
			spec, err := offeredDelegateAt(turn)
			if err != nil {
				return err
			}
			m := agentLine(name).FindStringSubmatch(spec.Description)
			if m == nil || strings.TrimSpace(m[1]) != want {
				return fmt.Errorf("at turn %d, the delegate tool's description %q does not list %q as %q", turn, spec.Description, name, want)
			}
			return nil
		})
}
