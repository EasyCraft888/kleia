package wails

import (
	"log/slog"
	"strings"

	"github.com/easycraft/kleia/internal/domain/lightmodel"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// LightModelOffer is what the section knows of the toolkit's light model
// (lightmodel.Helper): it never asks the toolkit itself.
type LightModelOffer interface {
	// Advertises tells whether the toolkit at that address advertised a
	// light model in its last answer.
	Advertises(toolkit ports.ToolkitSettings) bool
}

// LightModelDeps are what the light model section needs.
type LightModelDeps struct {
	Store SettingsStore
	// Offer is the toolkit's last answer; nil: it never offers one.
	Offer LightModelOffer
}

// LightModelService is the "Light model" section of the settings (ADR
// 0098): the model of the core's micro-features, and one switch per
// micro-feature.
type LightModelService struct {
	dependencies LightModelDeps
}

// NewLightModelService creates the service.
func NewLightModelService(dependencies LightModelDeps) *LightModelService {
	return &LightModelService{dependencies: dependencies}
}

// LightModelSwitchView is the switch of a micro-feature: whether it is on,
// and whether that is the user's explicit choice (otherwise it follows the
// situation's default).
type LightModelSwitchView struct {
	On       bool `json:"on"`
	Explicit bool `json:"explicit"`
}

// LightModelSwitchesView are the switches, one per micro-feature.
type LightModelSwitchesView struct {
	Suggestions      LightModelSwitchView `json:"suggestions"`
	Titles           LightModelSwitchView `json:"titles"`
	CommandSummaries LightModelSwitchView `json:"commandSummaries"`
}

// LightModelView is the section: the saved choice ("" is none: it follows
// the situation), the providers of the settings, whether the toolkit
// advertises a light model and offers it (it is in use), the light model in
// force ("" for none) and the switches.
type LightModelView struct {
	Provider          string                 `json:"provider"`
	Model             string                 `json:"model"`
	Providers         []string               `json:"providers"`
	ToolkitAdvertises bool                   `json:"toolkitAdvertises"`
	ToolkitOffers     bool                   `json:"toolkitOffers"`
	EffectiveProvider string                 `json:"effectiveProvider"`
	EffectiveModel    string                 `json:"effectiveModel"`
	Switches          LightModelSwitchesView `json:"switches"`
}

// LightModelChoiceView is the choice the section saves; an empty provider
// clears it.
type LightModelChoiceView struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// View returns the section; it sends nothing to the toolkit.
func (service *LightModelService) View() LightModelView {
	settings := service.dependencies.Store.Current()
	advertises := service.advertises(settings)
	offers := lightmodel.ToolkitOffers(settings, advertises)
	effective := lightmodel.Effective(settings, offers)
	view := LightModelView{
		Provider: settings.LightModel.Provider, Model: settings.LightModel.Model, Providers: []string{},
		ToolkitAdvertises: advertises, ToolkitOffers: offers,
		EffectiveProvider: effective.Provider, EffectiveModel: effective.Model,
	}
	for _, provider := range settings.Providers {
		view.Providers = append(view.Providers, provider.ID)
	}
	switchOf := func(feature lightmodel.Feature) LightModelSwitchView {
		return LightModelSwitchView{
			On:       lightmodel.Enabled(settings, offers, feature),
			Explicit: lightmodel.Stored(settings.LightModel, feature) != nil,
		}
	}
	view.Switches = LightModelSwitchesView{
		Suggestions: switchOf(lightmodel.Suggestions), Titles: switchOf(lightmodel.Titles),
		CommandSummaries: switchOf(lightmodel.CommandSummaries),
	}
	return view
}

// SetChoice chooses the light model: no provider clears the choice (it then
// follows the situation: the toolkit when it offers one, none otherwise);
// the Kleia toolkit takes no model (its gateway serves its own); a provider
// of the settings needs a model (settings.invalid on /model). Another id is
// settings.unknown_provider. A change of provider writes one line to the
// application log, with ids only. Nothing is sent to the provider.
func (service *LightModelService) SetChoice(choice LightModelChoiceView) error {
	settings := service.dependencies.Store.Current()
	previous := settings.LightModel.CapabilityChoice
	next := ports.CapabilityChoice{}
	if provider := strings.TrimSpace(choice.Provider); provider != "" {
		model := strings.TrimSpace(choice.Model)
		switch _, known := ports.ResolveProvider(settings, provider); {
		case provider == ports.KleiaToolkit:
			model = ""
		case !known:
			return fail(errcode.New(errcode.SettingsUnknownProvider, "id", provider))
		case model == "":
			return fail(errcode.New(errcode.SettingsInvalid).WithFields(
				[]errcode.FieldError{{InstancePath: "/model", Keyword: "required"}}))
		}
		next = ports.CapabilityChoice{Provider: provider, Model: model}
	}
	settings.LightModel = settings.LightModel.Clone()
	settings.LightModel.CapabilityChoice = next
	if err := service.save(settings); err != nil {
		return err
	}
	if previous.Provider != next.Provider {
		slog.Info("provider choice changed", "capability", string(ports.CapabilityLightModel),
			"from", transcriptionChoiceID(previous), "to", transcriptionChoiceID(next))
	}
	return nil
}

// SetSwitch turns a micro-feature on or off ("suggestions", "titles",
// "command_summaries"; settings.invalid on /feature otherwise). Only a value
// that differs from the situation's default at the time of the save is
// written; one equal to it is removed, and the switch then follows the
// situation.
func (service *LightModelService) SetSwitch(feature string, enabled bool) error {
	named := lightmodel.Feature(feature)
	if !named.Valid() {
		return fail(errcode.New(errcode.SettingsInvalid).WithFields(
			[]errcode.FieldError{{InstancePath: "/feature", Keyword: "enum"}}))
	}
	settings := service.dependencies.Store.Current()
	offers := lightmodel.ToolkitOffers(settings, service.advertises(settings))
	settings.LightModel = lightmodel.WithSwitch(settings.LightModel, named, enabled, lightmodel.Default(settings, offers))
	return service.save(settings)
}

func (service *LightModelService) advertises(settings ports.Settings) bool {
	return service.dependencies.Offer != nil && service.dependencies.Offer.Advertises(settings.Toolkit)
}

func (service *LightModelService) save(settings ports.Settings) error {
	if err := service.dependencies.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	return nil
}
