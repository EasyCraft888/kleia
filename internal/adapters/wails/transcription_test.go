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

func (f ffmpegAt) Locate(string) (string, error) {
	if f == "" {
		return "", ports.ErrBinaryMissing
	}
	return string(f), nil
}

func newTranscriptionService(t *testing.T, locator ports.BinaryLocator) (*wails.TranscriptionService, *yamlconfig.Store, *time.Time, *[]ports.Settings) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := store.Current()
	s.Providers = []ports.ProviderConfig{
		{ID: "anthropic", Kind: "anthropic"},
		{ID: "openai", Kind: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "provider/openai"},
		{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1"},
		{ID: "lan", Kind: "openai", BaseURL: "http://192.168.1.20:8000/v1", Trusted: true},
	}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	var applied []ports.Settings
	return wails.NewTranscriptionService(wails.TranscriptionDeps{
		Store:   store,
		Applied: func(s ports.Settings) { applied = append(applied, s) },
		Now:     func() time.Time { return now },
		Locator: locator,
	}), store, &now, &applied
}

func TestTranscriptionViewOffersTheOpenAICompatibleProviders(t *testing.T) {
	svc, _, _, _ := newTranscriptionService(t, ffmpegAt("/usr/bin/ffmpeg"))
	v, err := svc.View(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.TranscriptionProviderView{{ID: "openai", Remote: true}, {ID: "lmstudio"}, {ID: "lan"}}
	if !slices.Equal(v.Providers, want) || !v.FFmpeg || v.MaxUploadMiB != 25 || v.Provider != "" {
		t.Errorf("%+v", v)
	}
	svc, _, _, _ = newTranscriptionService(t, ffmpegAt(""))
	if v, _ := svc.View(context.Background()); v.FFmpeg {
		t.Error("ffmpeg found without one")
	}
	if v, _ := wails.NewTranscriptionService(wails.TranscriptionDeps{Store: yamlconfig.New(filepath.Join(t.TempDir(), "c.yaml"))}).View(context.Background()); v.FFmpeg || v.Providers == nil {
		t.Errorf("no locator: %+v", v)
	}
}

// Saving the same choice again keeps the consent; another model asks it
// again; a provider on this computer or trusted has none.
func TestTranscriptionConsentIsKeptForTheSameChoice(t *testing.T) {
	svc, store, now, applied := newTranscriptionService(t, nil)
	if err := svc.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: " whisper-1 "}); err != nil {
		t.Fatal(err)
	}
	first := store.Current().Transcription
	if first.Provider != "openai" || first.Model != "whisper-1" || !first.ConsentedAt.Equal(*now) || len(*applied) != 1 {
		t.Fatalf("%+v, applied %d", first, len(*applied))
	}
	*now = now.Add(time.Hour)
	if err := svc.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: "whisper-1"}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Transcription.ConsentedAt; !at.Equal(first.ConsentedAt) {
		t.Errorf("the same choice moved the consent to %v", at)
	}
	if err := svc.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: "gpt-4o-transcribe"}); err != nil {
		t.Fatal(err)
	}
	if at := store.Current().Transcription.ConsentedAt; !at.Equal(*now) {
		t.Errorf("another model kept the consent %v", at)
	}
	for _, id := range []string{"lmstudio", "lan"} {
		if err := svc.SetProvider(wails.TranscriptionChoiceView{Provider: id, Model: "whisper"}); err != nil {
			t.Fatal(err)
		}
		if at := store.Current().Transcription.ConsentedAt; !at.IsZero() {
			t.Errorf("%s: consent %v", id, at)
		}
	}
	if err := svc.SetProvider(wails.TranscriptionChoiceView{Model: "ignored"}); err != nil {
		t.Fatal(err)
	}
	if c := store.Current().Transcription; c.Chosen() || c.Model != "" {
		t.Errorf("no choice: %+v", c)
	}
}

func TestTranscriptionChoiceIsRefused(t *testing.T) {
	svc, store, _, applied := newTranscriptionService(t, nil)
	for name, c := range map[string]struct {
		choice wails.TranscriptionChoiceView
		code   errcode.Code
	}{
		"unknown":    {wails.TranscriptionChoiceView{Provider: "gone", Model: "m"}, errcode.SettingsUnknownProvider},
		"not openai": {wails.TranscriptionChoiceView{Provider: "anthropic", Model: "m"}, errcode.SettingsUnknownProvider},
		"no model":   {wails.TranscriptionChoiceView{Provider: "openai", Model: " "}, errcode.SettingsInvalid},
	} {
		err := svc.SetProvider(c.choice)
		if coded, ok := errcode.As(err); !ok || coded.Code != c.code {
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
	svc, _, _, _ := newTranscriptionService(t, nil)
	for _, model := range []string{"whisper-1", "gpt-4o-transcribe"} {
		if err := svc.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: model}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.SetProvider(wails.TranscriptionChoiceView{}); err != nil {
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
	svc, store, _, applied := newTranscriptionService(t, nil)
	if err := svc.SetLanguage(" fr "); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.View(context.Background()); v.Language != "fr" || len(*applied) != 1 {
		t.Errorf("%+v", v)
	}
	for _, bad := range []string{"french", "FR"} {
		if coded, ok := errcode.As(svc.SetLanguage(bad)); !ok || coded.Code != errcode.SettingsInvalid {
			t.Errorf("%q accepted", bad)
		}
	}
	if err := svc.SetLanguage(""); err != nil || store.Current().Transcription.Language != "" {
		t.Errorf("automatic: %v", err)
	}
}

// The consent is given for the provider's address: once the provider has
// moved, saving the same choice asks it again.
func TestTranscriptionConsentFollowsTheAddress(t *testing.T) {
	svc, store, now, _ := newTranscriptionService(t, nil)
	if err := svc.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: "whisper-1"}); err != nil {
		t.Fatal(err)
	}
	if c := store.Current().Transcription; c.ConsentedTo != "https://api.openai.com/v1" {
		t.Fatalf("%+v", c)
	}
	s := store.Current()
	s.Providers[1].BaseURL = "https://proxy.invalid/v1"
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.View(context.Background()); v.Unavailable != string(errcode.SettingsConsentRequired) {
		t.Errorf("moved provider: %+v", v)
	}
	*now = now.Add(time.Hour)
	if err := svc.SetProvider(wails.TranscriptionChoiceView{Provider: "openai", Model: "whisper-1"}); err != nil {
		t.Fatal(err)
	}
	c := store.Current().Transcription
	if c.ConsentedTo != "https://proxy.invalid/v1" || !c.ConsentedAt.Equal(*now) {
		t.Errorf("%+v", c)
	}
	if v, _ := svc.View(context.Background()); v.Unavailable != "" {
		t.Errorf("consented again: %+v", v)
	}
}

// A choice the transcriber cannot be built from is shown with its code.
func TestTranscriptionViewSaysTheChoiceIsUnavailable(t *testing.T) {
	svc, store, _, _ := newTranscriptionService(t, nil)
	for provider, code := range map[string]errcode.Code{
		"gone":      errcode.SettingsUnknownProvider,
		"anthropic": errcode.SettingsProviderUnsupported,
		"openai":    errcode.SettingsConsentRequired,
		"lmstudio":  "",
	} {
		s := store.Current()
		s.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: provider, Model: "m"}
		if err := store.Save(s); err != nil {
			t.Fatal(err)
		}
		if v, _ := svc.View(context.Background()); v.Unavailable != string(code) || v.Provider != provider {
			t.Errorf("%s: %+v", provider, v)
		}
	}
}

// The Kleia toolkit's model is its server's alone (ADR 0084): a model
// given with it is not saved.
func TestTranscriptionOnTheToolkitSavesNoModel(t *testing.T) {
	svc, store, _, _ := newTranscriptionService(t, nil)
	if err := svc.SetProvider(wails.TranscriptionChoiceView{Provider: ports.KleiaToolkit, Model: "Systran/faster-whisper-small"}); err != nil {
		t.Fatal(err)
	}
	if c := store.Current().Transcription.CapabilityChoice; c != (ports.CapabilityChoice{Provider: ports.KleiaToolkit}) {
		t.Errorf("saved %+v", c)
	}
}
