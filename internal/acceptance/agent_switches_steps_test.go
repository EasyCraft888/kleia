package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cucumber/godog"
	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
)

// Steps of the switches of the agents in Settings › Sub-agents (E39-2), on
// the Sub-agents world of background_delegation_steps_test.go: a real
// settings file in a folder of the scenario's own, the settings service of
// subagent_seam_test.go. The steps read what the frontend reads (the
// subAgents section of the settings view, on the wire) and what the user
// reads in the configuration file (subagents.agents.<name>.enabled).

// agentRow is an agent of the Sub-agents section, as the frontend reads it.
type agentRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Standard    bool   `json:"standard"`
	Enabled     bool   `json:"enabled"`
}

// agentsShown are the agents of the Sub-agents section of a settings view.
func agentsShown(ctx context.Context, svc *wails.SettingsService) ([]agentRow, error) {
	raw, err := json.Marshal(svc.Get(ctx))
	if err != nil {
		return nil, err
	}
	var view struct {
		SubAgents *struct {
			Agents []agentRow `json:"agents"`
		} `json:"subAgents"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		return nil, err
	}
	if view.SubAgents == nil {
		return nil, errors.New("the settings have no Sub-agents section")
	}
	return view.SubAgents.Agents, nil
}

// open starts the scenario on a settings file of that content (none: the
// user never changed anything), loaded as the application loads it and
// approved as the user does on a first start (incognito_steps_test.go).
func (w *subAgentSettings) open(ctx context.Context, content []byte) error {
	dir, err := os.MkdirTemp("", "kleia-subagents")
	if err != nil {
		return err
	}
	w.dir = dir
	path := filepath.Join(dir, "config.yaml")
	if content != nil {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			return err
		}
	}
	w.store = yamlconfig.New(path)
	_, w.loadErr = w.store.Load(ctx)
	if _, pending := w.store.Pending(); pending && w.loadErr == nil {
		_, w.loadErr = w.store.Approve()
	}
	w.service = subAgentSettingsService(w.store)
	return nil
}

// agentsFile is the Sub-agents section of the configuration file as the
// user reads it.
type agentsFile struct {
	SubAgents *struct {
		MaxParallel *int `yaml:"max_parallel"`
		Agents      map[string]struct {
			Enabled *bool `yaml:"enabled"`
		} `yaml:"agents"`
	} `yaml:"subagents"`
}

func (w *subAgentSettings) file() (agentsFile, error) {
	var f agentsFile
	data, err := os.ReadFile(w.store.Path())
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	return f, yaml.Unmarshal(data, &f)
}

func agentSwitchSteps(sc *godog.ScenarioContext, world func() *subAgentSettings) {
	step(sc, `^the user never changed the agents' switches$`, func(ctx context.Context) error {
		return world().open(ctx, nil)
	})
	step(sc, `^the configuration file of the settings contains:$`, func(ctx context.Context, doc *godog.DocString) error {
		return world().open(ctx, []byte(doc.Content))
	})
	step(sc, `^the user turns (off|on) the agent "([^"]+)" in the settings$`, func(word, name string) error {
		return setAgentEnabled(world().service, name, word == "on")
	})

	step(sc, `^the configuration file of the settings loaded without a problem$`, func() error {
		if err := world().loadErr; err != nil {
			return fmt.Errorf("loading the configuration file: %w", err)
		}
		return nil
	})
	step(sc, `^the settings show the agents:$`, func(ctx context.Context, table *godog.Table) error {
		got, err := agentsShown(ctx, world().service)
		if err != nil {
			return err
		}
		if len(got) != len(table.Rows)-1 {
			return fmt.Errorf("the settings show the agents %+v, expected %d", got, len(table.Rows)-1)
		}
		for i, row := range table.Rows[1:] {
			name, standard, enabled := row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value
			a := got[i]
			if a.Name != name || yesNo(a.Standard) != standard || yesNo(a.Enabled) != enabled || strings.TrimSpace(a.Description) == "" {
				return fmt.Errorf("agent %d shown as %+v, expected %s (standard %s, enabled %s) with its description",
					i+1, a, name, standard, enabled)
			}
		}
		return nil
	})
	step(sc, `^the configuration file turns off only the agents "([^"]+)"$`, func(list string) error {
		f, err := world().file()
		if err != nil {
			return err
		}
		if f.SubAgents == nil {
			return errors.New("the configuration file has no Sub-agents section")
		}
		if f.SubAgents.MaxParallel != nil {
			return fmt.Errorf("the configuration file also sets subagents.max_parallel to %d", *f.SubAgents.MaxParallel)
		}
		want := strings.Split(list, ", ")
		got := slices.Sorted(maps.Keys(f.SubAgents.Agents))
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("the configuration file switches the agents %q, expected only %q", got, want)
		}
		for name, a := range f.SubAgents.Agents {
			if a.Enabled == nil || *a.Enabled {
				return fmt.Errorf("the configuration file does not turn off subagents.agents.%s", name)
			}
		}
		return nil
	})
	step(sc, `^the configuration file has no Sub-agents section$`, func() error {
		f, err := world().file()
		if err != nil {
			return err
		}
		if f.SubAgents != nil {
			data, _ := os.ReadFile(world().store.Path())
			return fmt.Errorf("the configuration file keeps a Sub-agents section:\n%s", data)
		}
		return nil
	})
	step(sc, `^once the configuration is reloaded, the settings show the agent "([^"]+)" turned (off|on)$`,
		func(ctx context.Context, name, word string) error {
			store := yamlconfig.New(world().store.Path())
			if _, err := store.Load(ctx); err != nil {
				return fmt.Errorf("reload: %w", err)
			}
			got, err := agentsShown(ctx, subAgentSettingsService(store))
			if err != nil {
				return err
			}
			for _, a := range got {
				if a.Name == name {
					if a.Enabled != (word == "on") {
						return fmt.Errorf("once reloaded, the agent %s is shown %+v, expected turned %s", name, a, word)
					}
					return nil
				}
			}
			return fmt.Errorf("once reloaded, the settings show the agents %+v, none named %s", got, name)
		})
}
