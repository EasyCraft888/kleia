package yamlconfig

import (
	"github.com/easycraft/kleia/internal/ports"
)

// lightModelFile is the light model of the micro-features (ADR 0098): the
// chosen provider and model, and one switch per micro-feature. Every key is
// optional: an absent choice and an absent switch follow the situation.
type lightModelFile struct {
	Provider         string `yaml:"provider,omitempty"`
	Model            string `yaml:"model,omitempty"`
	Suggestions      *bool  `yaml:"suggestions,omitempty"`
	Titles           *bool  `yaml:"titles,omitempty"`
	CommandSummaries *bool  `yaml:"command_summaries,omitempty"`
}

// settings validates the section: a provider that is neither one of the
// providers (ids) nor the Kleia toolkit is a problem, and the choice is
// then dropped; a model with no provider is a problem too. The switches are
// kept as they are. add records a problem.
func (lightModel *lightModelFile) settings(ids map[string]bool, add func(format string, arguments ...any)) ports.LightModelSettings {
	var out ports.LightModelSettings
	if lightModel == nil {
		return out
	}
	out.Suggestions, out.Titles, out.CommandSummaries = lightModel.Suggestions, lightModel.Titles, lightModel.CommandSummaries
	switch provider := lightModel.Provider; {
	case provider == "" && lightModel.Model != "":
		add("light_model.model: %q needs a provider", lightModel.Model)
	case provider == "":
	case provider != ports.KleiaToolkit && !ids[provider]:
		add("light_model.provider: unknown provider %q (a provider of the file or %s)", provider, ports.KleiaToolkit)
	default:
		out.CapabilityChoice = ports.CapabilityChoice{Provider: provider, Model: lightModel.Model}
	}
	return out
}

// lightModelToFile writes only what is set: no choice and no switch omit
// the section.
func lightModelToFile(settings ports.LightModelSettings) *lightModelFile {
	lightModel := lightModelFile{
		Provider: settings.Provider, Model: settings.Model,
		Suggestions: settings.Suggestions, Titles: settings.Titles, CommandSummaries: settings.CommandSummaries,
	}
	if lightModel == (lightModelFile{}) {
		return nil
	}
	return &lightModel
}
