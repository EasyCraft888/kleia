package wails_test

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type ffmpegAt string

func (fake ffmpegAt) Locate(string) (string, error) {
	if fake == "" {
		return "", ports.ErrBinaryMissing
	}
	return string(fake), nil
}

func newTranscriptionService(t *testing.T, locator ports.BinaryLocator) (*wails.TranscriptionService, *yamlconfig.Store, *time.Time, *[]ports.Settings) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	settings.Providers = []ports.ProviderConfig{
		{ID: "anthropic", Kind: "anthropic"},
		{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"},
		{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1"},
		{ID: "lan", Kind: "openai", BaseURL: "http://192.168.1.20:8000/v1", Trusted: true},
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	var applied []ports.Settings
	return wails.NewTranscriptionService(wails.TranscriptionDeps{
		Store:   store,
		Applied: func(settings ports.Settings) { applied = append(applied, settings) },
		Now:     func() time.Time { return now },
		Locator: locator,
	}), store, &now, &applied
}

func TestTranscriptionViewOffersTheOpenAICompatibleProviders(t *testing.T) {
	service, _, _, _ := newTranscriptionService(t, ffmpegAt("/usr/bin/ffmpeg"))
	view, err := service.View(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.TranscriptionProviderView{{ID: "openai", Remote: true}, {ID: "lmstudio"}, {ID: "lan"}}
	if !slices.Equal(view.Providers, want) || !view.FFmpeg || view.MaxUploadMiB != 25 || view.Provider != "" {
		t.Errorf("%+v", view)
	}
	service, _, _, _ = newTranscriptionService(t, ffmpegAt(""))
	if view, _ := service.View(context.Background()); view.FFmpeg {
		t.Error("ffmpeg found without one")
	}
	if view, _ := wails.NewTranscriptionService(wails.TranscriptionDeps{Store: yamlconfig.New(filepath.Join(t.TempDir(), "c.yaml"))}).View(context.Background()); view.FFmpeg || view.Providers == nil {
		t.Errorf("no locator: %+v", view)
	}
}

// Saving the same choice again keeps the consent; another model asks it
// again; a provider on this computer or trusted has none.
func TestTranscriptionConsentIsKeptForTheSameChoice(t *testing.T) {
	service, store, now, applied := newTranscriptionService(t, nil)
	if err := service.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: " whisper-1 "}); err != nil {
		t.Fatal(err)
	}
	first := store.Current().Transcription
	if first.Provider != "openai" || first.Model != "whisper-1" || !first.ConsentedAt.Equal(*now) || len(*applied) != 1 {
		t.Fatalf("%+v, applied %d", first, len(*applied))
	}
	*now = now.Add(time.Hour)
	if err := service.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: "whisper-1"}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Transcription.ConsentedAt; !at.Equal(first.ConsentedAt) {
		t.Errorf("the same choice moved the consent to %v", at)
	}
	if err := service.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: "gpt-4o-transcribe"}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Transcription.ConsentedAt; !at.Equal(*now) {
		t.Errorf("another model kept the consent %v", at)
	}
	for _, id := range []string{"lmstudio", "lan"} {
		if err := service.SetProvider(wails.TranscriptionChoiceView{Provider: id, Model: "whisper"}); err != nil {
			t.Fatal(err)
		}
		if at := store.Current().Transcription.ConsentedAt; !at.IsZero() {
			t.Errorf("%s: consent %v", id, at)
		}
	}
	if err := service.SetProvider(wails.TranscriptionChoiceView{Model: "ignored"}); err != nil {
		t.Fatal(err)
	}
	if transcription := store.Current().Transcription; transcription.Chosen() || transcription.Model != "" {
		t.Errorf("no choice: %+v", transcription)
	}
}

func TestTranscriptionChoiceIsRefused(t *testing.T) {
	service, store, _, applied := newTranscriptionService(t, nil)
	for name, testCase := range map[string]struct {
		choice wails.TranscriptionChoiceView
		code   errcode.Code
	}{
		"unknown":    {wails.TranscriptionChoiceView{Provider: "gone", Model: "m"}, errcode.SettingsUnknownProvider},
		"not openai": {wails.TranscriptionChoiceView{Provider: "anthropic", Model: "m"}, errcode.SettingsUnknownProvider},
		"no model":   {wails.TranscriptionChoiceView{Provider: "openai", Model: " "}, errcode.SettingsInvalid},
	} {
		err := service.SetProvider(testCase.choice)
		if coded, ok := errcode.As(err); !ok || coded.Code != testCase.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	if store.Current().Transcription.Chosen() || len(*applied) != 0 {
		t.Error("a refused choice was saved")
	}
}

// One log line per change of provider, provider ids only.
func TestTranscriptionSwitchIsLoggedOnce(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	service, _, _, _ := newTranscriptionService(t, nil)
	for _, model := range []string{"whisper-1", "gpt-4o-transcribe"} {
		if err := service.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: model}); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.SetProvider(wails.TranscriptionChoiceView{}); err != nil {
		t.Fatal(err)
	}
	out := logs.String()
	if strings.Count(out, "provider choice changed") != 2 ||
		!strings.Contains(out, "capability=transcription from=none to=openai") ||
		!strings.Contains(out, "capability=transcription from=openai to=none") {
		t.Errorf("log:\n%s", out)
	}
}

func TestTranscriptionLanguage(t *testing.T) {
	service, store, _, applied := newTranscriptionService(t, nil)
	if err := service.SetLanguage(" fr "); err != nil {
		t.Fatal(err)
	}
	if view, _ := service.View(context.Background()); view.Language != "fr" || len(*applied) != 1 {
		t.Errorf("%+v", view)
	}
	for _, bad := range []string{"french", "FR"} {
		if coded, ok := errcode.As(service.SetLanguage(bad)); !ok || coded.Code != errcode.SettingsInvalid {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := service.SetLanguage(""); err != nil || store.Current().Transcription.Language != "" {
		t.Errorf("automatic: %v", err)
	}
}

// The consent is given for the provider's address: once the provider has
// moved, saving the same choice asks it again.
func TestTranscriptionConsentFollowsTheAddress(t *testing.T) {
	service, store, now, _ := newTranscriptionService(t, nil)
	if err := service.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: "whisper-1"}); err != nil {
		t.Fatal(err)
	}
	if transcription := store.Current().Transcription; transcription.ConsentedTo != "https://api.openai.com/v1" {
		t.Fatalf("%+v", transcription)
	}
	settings := store.Current()
	settings.Providers[1].BaseURL = "https://proxy.invalid/v1"
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	if view, _ := service.View(context.Background()); view.Unavailable != string(errcode.SettingsConsentRequired) {
		t.Errorf("moved provider: %+v", view)
	}
	*now = now.Add(time.Hour)
	if err := service.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: "whisper-1"}); err != nil {
		t.Fatal(err)
	}
	transcription := store.Current().Transcription
	if transcription.ConsentedTo != "https://proxy.invalid/v1" || !transcription.ConsentedAt.Equal(*now) {
		t.Errorf("%+v", transcription)
	}
	if view, _ := service.View(context.Background()); view.Unavailable != "" {
		t.Errorf("consented again: %+v", view)
	}
}

// A choice the transcriber cannot be built from is shown with its code.
func TestTranscriptionViewSaysTheChoiceIsUnavailable(t *testing.T) {
	service, store, _, _ := newTranscriptionService(t, nil)
	for provider, code := range map[string]errcode.Code{
		"gone":      errcode.SettingsUnknownProvider,
		"anthropic": errcode.SettingsProviderUnsupported,
		"openai":    errcode.SettingsConsentRequired,
		"lmstudio":  "",
	} {
		settings := store.Current()
		settings.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: provider, Model: "m"}
		if err := store.Save(settings); err != nil {
			t.Fatal(err)
		}
		if view, _ := service.View(context.Background()); view.Unavailable != string(code) || view.Provider != provider {
			t.Errorf("%s: %+v", provider, view)
		}
	}
}

// The Kleia toolkit's model is its server's alone (ADR 0084): a model
// given with it is not saved.
func TestTranscriptionOnTheToolkitSavesNoModel(t *testing.T) {
	service, store, _, _ := newTranscriptionService(t, nil)
	if err := service.SetProvider(wails.TranscriptionChoiceView{Provider: ports.KleiaToolkit, Model: "Systran/faster-whisper-small"}); err != nil {
		t.Fatal(err)
	}
	if choice := store.Current().Transcription.CapabilityChoice; choice != (ports.CapabilityChoice{Provider: ports.KleiaToolkit}) {
		t.Errorf("saved %+v", choice)
	}
}
