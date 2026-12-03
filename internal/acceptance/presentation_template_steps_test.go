package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the default presentation template in the settings (F7-10, ADR
// 0088, "The Office kinds"), in the world of the files in and out of the code
// tool: the user saves the template through the Wails settings service, over
// a real configuration file, whose saved settings become the world's; the
// model is then offered code.run, whose description follows them, and runs
// it through the real security core. What F7-10 adds is reached through
// presentation_template_seam_test.go only.

// presentationTemplateKey is the key of the template in the configuration
// file.
const presentationTemplateKey = "presentation_template"

// presentationTemplateState is the state of a scenario of
// presentation-template.feature.
type presentationTemplateState struct {
	store   *yamlconfig.Store
	service *wails.SettingsService
	// refused is the settings' answer to the user's last choice.
	refused error
}

// settings is the settings service over the configuration file, created on
// first use with the world's folders, its saved settings applied to the
// world as Kleia applies them.
func (state *presentationTemplateState) settings(ctx context.Context, world *artifactWorld) (*wails.SettingsService, error) {
	if state.service != nil {
		return state.service, nil
	}
	state.store = yamlconfig.New(filepath.Join(world.root, "config.yaml"))
	if _, err := state.store.Load(ctx); err != nil {
		return nil, err
	}
	current := state.store.Current()
	current.AllowedFolders = append([]string{}, world.settings.AllowedFolders...)
	current.ArtifactsFolder = world.settings.ArtifactsFolder
	if err := state.store.Save(current); err != nil {
		return nil, err
	}
	world.settings = current
	state.service = wails.NewSettingsService(state.store, keychain{}, func(saved ports.Settings) {
		world.settings = saved
	}, nil)
	return state.service, nil
}

// choose has the user choose the template at path, under the world's root,
// in the settings.
func (state *presentationTemplateState) choose(ctx context.Context, world *artifactWorld, path string) error {
	service, err := state.settings(ctx, world)
	if err != nil {
		return err
	}
	template, err := presentationTemplateService(service)
	if err != nil {
		return err
	}
	state.refused = template.SavePresentationTemplate(filepath.Join(world.root, path))
	return nil
}

// configuration is the text of the configuration file, checked to load.
func (state *presentationTemplateState) configuration(ctx context.Context) (string, error) {
	if state.store == nil {
		return "", errors.New("the settings were never opened")
	}
	if _, err := yamlconfig.New(state.store.Path()).Load(ctx); err != nil {
		return "", fmt.Errorf("the configuration file does not load: %w", err)
	}
	data, err := os.ReadFile(state.store.Path())
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// codeRunDescription is the description of code.run the model was offered
// on its first turn of the scenario; with no turn yet, the model takes one,
// running code.
func codeRunDescription(ctx context.Context, world *artifactWorld, code *codeFiles) (string, error) {
	if world.llm == nil {
		if err := code.run(ctx, world, "build_deck()", "", ""); err != nil {
			return "", err
		}
	}
	requests := world.llm.Requests()
	if len(requests) == 0 {
		return "", errors.New("the model was never asked")
	}
	for _, tool := range requests[0].Tools {
		if tool.Name == coderun.Name {
			return tool.Description, nil
		}
	}
	return "", fmt.Errorf("the model was not offered %s", coderun.Name)
}

func initPresentationTemplate(sc *godog.ScenarioContext, current func() *artifactWorld, codeOf func() *codeFiles) {
	var state *presentationTemplateState
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		state = &presentationTemplateState{}
		return ctx, nil
	})

	// The user's files.
	step(sc, `^the user keeps the template "([^"]+)" in the folder "(Projects|outside)"$`, func(name, folder string) error {
		data, err := presentationFile("template the user downloaded")
		if err != nil {
			return err
		}
		path := filepath.Join(current().folder(folder), name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o600)
	})
	step(sc, `^the user deleted "([^"]+)" from the folder "Projects"$`, func(name string) error {
		return os.Remove(filepath.Join(current().projects, name))
	})

	// The settings.
	step(sc, `^the user chose "([^"]+)" as the presentation template$`, func(ctx context.Context, path string) error {
		if err := state.choose(ctx, current(), path); err != nil {
			return err
		}
		if state.refused != nil {
			return fmt.Errorf("the settings refused %s: %w", path, state.refused)
		}
		return nil
	})
	step(sc, `^the user chooses "([^"]+)" as the presentation template in the settings$`, func(ctx context.Context, path string) error {
		return state.choose(ctx, current(), path)
	})
	step(sc, `^the user clears the presentation template in the settings$`, func(ctx context.Context) error {
		service, err := state.settings(ctx, current())
		if err != nil {
			return err
		}
		template, err := presentationTemplateService(service)
		if err != nil {
			return err
		}
		state.refused = template.SavePresentationTemplate("")
		return nil
	})
	step(sc, `^the user no longer allows the folder "Projects" in the settings$`, func(ctx context.Context) error {
		world := current()
		service, err := state.settings(ctx, world)
		if err != nil {
			return err
		}
		var kept []string
		for _, folder := range world.settings.AllowedFolders {
			if folder != world.projects {
				kept = append(kept, folder)
			}
		}
		return service.SaveFolders(kept)
	})
	step(sc, `^the settings accept the presentation template$`, func() error {
		if state.refused != nil {
			return fmt.Errorf("the settings refused the template: %w", state.refused)
		}
		return nil
	})
	step(sc, `^the settings refuse the presentation template with the error code "([^"]+)" naming "([^"]+)"$`, func(code, path string) error {
		refusal := wails.Classify(state.refused)
		if refusal == nil || string(refusal.Code) != code {
			return fmt.Errorf("the settings answered %w, want the error code %s", state.refused, code)
		}
		if want := filepath.Join(current().root, path); refusal.Params["path"] != want {
			return fmt.Errorf("the refusal names %v, want the path %s", refusal.Params, want)
		}
		return nil
	})
	step(sc, `^the configuration file holds "([^"]+)" as the presentation template$`, func(ctx context.Context, path string) error {
		text, err := state.configuration(ctx)
		if err != nil {
			return err
		}
		if want := presentationTemplateKey + ": " + filepath.Join(current().root, path); !strings.Contains(text, want) {
			return fmt.Errorf("the configuration file holds no %q:\n%s", want, text)
		}
		return nil
	})
	step(sc, `^the configuration file holds no presentation template$`, func(ctx context.Context) error {
		text, err := state.configuration(ctx)
		if err != nil {
			return err
		}
		if strings.Contains(text, presentationTemplateKey) {
			return fmt.Errorf("the configuration file holds a presentation template:\n%s", text)
		}
		return nil
	})

	// What the model is told.
	step(sc, `^the user asks for a presentation$`, func(ctx context.Context) error {
		return codeOf().run(ctx, current(), "build_deck()", "", "")
	})
	step(sc, `^code\.run tells the model that "([^"]+)" is the user's default presentation template, to give in its inputs$`,
		func(ctx context.Context, path string) error {
			world := current()
			description, err := codeRunDescription(ctx, world, codeOf())
			if err != nil {
				return err
			}
			want := "the user's default presentation template is " + filepath.Join(world.root, path)
			index := strings.Index(description, want)
			if index < 0 || !strings.Contains(description[index:], "inputs") {
				return fmt.Errorf("code.run tells the model %q, without %q followed by the inputs", description, want)
			}
			return nil
		})
	step(sc, `^code\.run tells the model that the configured presentation template "([^"]+)" is missing, and to use python-pptx's default$`,
		func(ctx context.Context, path string) error {
			world := current()
			description, err := codeRunDescription(ctx, world, codeOf())
			if err != nil {
				return err
			}
			want := "the configured presentation template " + filepath.Join(world.root, path) + " is missing"
			index := strings.Index(description, want)
			if index < 0 || !strings.Contains(description[index:], "python-pptx's default") {
				return fmt.Errorf("code.run tells the model %q, without %q followed by python-pptx's default", description, want)
			}
			if strings.Contains(description, "the user's default presentation template is") {
				return fmt.Errorf("code.run still gives the missing template as the default: %q", description)
			}
			return nil
		})
	step(sc, `^code\.run tells the model that the configured presentation template "([^"]+)" is outside the allowed folders, and to use python-pptx's default$`,
		func(ctx context.Context, path string) error {
			world := current()
			description, err := codeRunDescription(ctx, world, codeOf())
			if err != nil {
				return err
			}
			want := "the configured presentation template " + filepath.Join(world.root, path) + " is outside the allowed folders"
			index := strings.Index(description, want)
			if index < 0 || !strings.Contains(description[index:], "python-pptx's default") {
				return fmt.Errorf("code.run tells the model %q, without %q followed by python-pptx's default", description, want)
			}
			if strings.Contains(description, "the user's default presentation template is") {
				return fmt.Errorf("code.run still gives the template outside the allowed folders as the default: %q", description)
			}
			return nil
		})
	step(sc, `^code\.run tells the model nothing of a default presentation template$`, func(ctx context.Context) error {
		description, err := codeRunDescription(ctx, current(), codeOf())
		if err != nil {
			return err
		}
		for _, sentence := range []string{"default presentation template", "configured presentation template"} {
			if strings.Contains(description, sentence) {
				return fmt.Errorf("code.run tells the model of a %s: %q", sentence, description)
			}
		}
		return nil
	})
}
