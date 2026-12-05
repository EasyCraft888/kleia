package acceptance_test

import (
	"encoding/json"

	"github.com/cucumber/godog"
)

// GitHub CLI steps (F16-3, ADR 0099 "gh reaches only the GitHub host"):
// the gh profile's tools wired beside the demo profile's, on the same
// runner and fake program, with the module's settings as the user would
// set them. What F16-3 creates is reached through gh_profile_seam_test.go
// only.

// ghModule is the id of the GitHub CLI module: the prefix of its tools.
const ghModule = "gh"

// setting sets one key of a module's settings, keeping the others.
func (world *cliWorld) setting(module, key string, value any) error {
	settings := map[string]any{}
	if raw := world.modules[module]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &settings); err != nil {
			return err
		}
	}
	settings[key] = value
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	world.modules[module] = raw
	return nil
}

func ghSteps(sc *godog.ScenarioContext, with func(func(*cliWorld) error) error) {
	step(sc, `^the GitHub CLI module is on$`, func() error {
		return with(func(world *cliWorld) error {
			if world.modules == nil {
				world.modules = map[string]json.RawMessage{}
			}
			world.modules[ghModule] = json.RawMessage(`{}`)
			world.profiles = append(world.profiles, ghProgramTools)
			return nil
		})
	})
	step(sc, `^the GitHub CLI may touch only "([^"]*)"$`, func(repository string) error {
		return with(func(world *cliWorld) error { return world.setting(ghModule, "repos", []string{repository}) })
	})
	step(sc, `^the GitHub host of the settings is "([^"]*)"$`, func(host string) error {
		return with(func(world *cliWorld) error { return world.setting(ghModule, "host", host) })
	})
}
