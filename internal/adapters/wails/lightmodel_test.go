package wails_test

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type advertisingToolkit bool

func (advertises advertisingToolkit) Advertises(ports.ToolkitSettings) bool { return bool(advertises) }

func newLightModelService(t *testing.T, offer wails.LightModelOffer, change func(*ports.Settings)) (*wails.LightModelService, *yamlconfig.Store) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	settings.Providers = []ports.ProviderConfig{{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1"}}
	if change != nil {
		change(&settings)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	return wails.NewLightModelService(wails.LightModelDeps{Store: store, Offer: offer}), store
}

func usingToolkit(settings *ports.Settings) {
	settings.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
}

func TestLightModelViewWithNoToolkitHasNoModel(t *testing.T) {
	service, _ := newLightModelService(t, nil, nil)
	view := service.View()
	if view.EffectiveProvider != "" || view.ToolkitOffers || view.ToolkitAdvertises || view.Switches.Suggestions.On ||
		len(view.Providers) != 1 || view.Providers[0] != "lmstudio" {
		t.Fatalf("%+v", view)
	}
}

func TestLightModelViewPreselectsTheToolkitThatOffersOne(t *testing.T) {
	service, _ := newLightModelService(t, advertisingToolkit(true), usingToolkit)
	view := service.View()
	if view.Provider != "" || view.EffectiveProvider != ports.KleiaToolkit || !view.ToolkitOffers ||
		!view.Switches.Suggestions.On || view.Switches.Suggestions.Explicit || !view.Switches.CommandSummaries.On {
		t.Fatalf("%+v", view)
	}
}

func TestLightModelSwitchesWriteOnlyWhatDiffersFromTheDefault(t *testing.T) {
	service, store := newLightModelService(t, advertisingToolkit(true), usingToolkit)
	if err := service.SetSwitch("suggestions", false); err != nil {
		t.Fatal(err)
	}
	if err := service.SetSwitch("titles", true); err != nil {
		t.Fatal(err)
	}
	lightModel := store.Current().LightModel
	if lightModel.Suggestions == nil || *lightModel.Suggestions || lightModel.Titles != nil {
		t.Fatalf("%+v", lightModel)
	}
	view := service.View()
	if view.Switches.Suggestions.On || !view.Switches.Suggestions.Explicit || !view.Switches.Titles.On || view.Switches.Titles.Explicit {
		t.Fatalf("%+v", view.Switches)
	}
	err := service.SetSwitch("weather", true)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalid {
		t.Fatalf("an unknown feature: %v", err)
	}
}

func TestLightModelChoiceIsValidatedAndLogged(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	service, store := newLightModelService(t, nil, nil)

	err := service.SetChoice(wails.LightModelChoiceView{Provider: "ghost", Model: "tiny"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsUnknownProvider {
		t.Fatalf("unknown provider: %v", err)
	}
	err = service.SetChoice(wails.LightModelChoiceView{Provider: "lmstudio"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalid {
		t.Fatalf("no model: %v", err)
	}
	if err := service.SetChoice(wails.LightModelChoiceView{Provider: "lmstudio", Model: " qwen3-4b "}); err != nil {
		t.Fatal(err)
	}
	if choice := store.Current().LightModel.CapabilityChoice; choice.Provider != "lmstudio" || choice.Model != "qwen3-4b" {
		t.Fatalf("%+v", choice)
	}
	if err := service.SetChoice(wails.LightModelChoiceView{Provider: ports.KleiaToolkit, Model: "ignored"}); err != nil {
		t.Fatal(err)
	}
	if choice := store.Current().LightModel.CapabilityChoice; choice.Provider != ports.KleiaToolkit || choice.Model != "" {
		t.Fatalf("%+v", choice)
	}
	if err := service.SetChoice(wails.LightModelChoiceView{}); err != nil {
		t.Fatal(err)
	}
	if store.Current().LightModel.Chosen() {
		t.Fatal("an empty provider clears the choice")
	}
	lines := strings.Count(logs.String(), "capability=light_model")
	if lines != 3 || !strings.Contains(logs.String(), "from=none to=lmstudio") || strings.Contains(logs.String(), "qwen") {
		t.Fatalf("log:\n%s", logs.String())
	}
}
