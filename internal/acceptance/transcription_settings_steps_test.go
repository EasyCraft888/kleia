package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Transcription settings steps (E38-3): the "Transcription" section and the
// transcriber Kleia builds from the settings, both reached through their
// seam (transcription_settings_seam_test.go), on a real configuration file
// written by the scenario. The provider, the recordings and the system
// ffmpeg are those of the remote transcription steps (remoteWorld): the
// Background fills rmw, so that their steps apply here.

type transcriptionSettingsWorld struct {
	dir       string
	providers []string          // the YAML of each provider entry
	section   map[string]string // the keys of the transcription section, in YAML
	toolkit   map[string]string // the keys of the toolkit section, in YAML (E38-13)
	store     *yamlconfig.Store
	now       time.Time

	following followingTranscriber
	sectionUI transcriptionSection
	applyErr  error

	view     transcriptionSectionView
	dictated string
	err      error
}

var tsw *transcriptionSettingsWorld

// write writes the configuration file and loads it, as Kleia does at start.
func (w *transcriptionSettingsWorld) write(ctx context.Context) error {
	var b strings.Builder
	b.WriteString("version: 1\nproviders:\n")
	for _, p := range w.providers {
		b.WriteString(p)
	}
	writeSection(&b, "transcription", w.section)
	writeSection(&b, "toolkit", w.toolkit)
	path := filepath.Join(w.dir, "config.yaml")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("configuration file: %w", err)
	}
	w.store = yamlconfig.New(path)
	if _, err := w.store.Load(ctx); err != nil {
		return fmt.Errorf("Kleia does not load the configuration file:\n%s\n%w", b.String(), err)
	}
	// A file written by hand is an external change waiting for the user's
	// confirmation (features/config/external-changes.feature): the scenario
	// stands for the user who confirms the file they wrote.
	if _, ok := w.store.Pending(); ok {
		if _, err := w.store.Approve(); err != nil {
			return fmt.Errorf("approving the configuration file: %w", err)
		}
	}
	return nil
}

// writeSection writes a section of the configuration file, its keys in
// order; nothing for no key.
func writeSection(b *strings.Builder, name string, keys map[string]string) {
	if len(keys) == 0 {
		return
	}
	fmt.Fprintf(b, "%s:\n", name)
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	slices.Sort(sorted)
	for _, k := range sorted {
		fmt.Fprintf(b, "  %s: %s\n", k, keys[k])
	}
}

// runtime is what the transcriber is given besides the settings.
func (w *transcriptionSettingsWorld) runtime() (transcriberRuntime, error) {
	if rmw == nil {
		return transcriberRuntime{}, errors.New("no provider: the Background declares it")
	}
	return transcriberRuntime{
		Secrets: rmw, HTTP: rmw.client, Locator: rmw.ffmpeg, Runner: rmw.ffmpeg, Toolkit: transcriptionToolkitSender,
	}, nil
}

// transcriber is the transcriber of the attachments and the dictation,
// built once from the settings, as at start: a choice it cannot build
// (none, since E38-16) is not an error of the start, every transcription
// fails with its code instead.
func (w *transcriptionSettingsWorld) transcriber() (followingTranscriber, error) {
	if w.following != nil {
		return w.following, nil
	}
	rt, err := w.runtime()
	if err != nil {
		return nil, err
	}
	w.following, _ = newFollowingTranscriber(w.store.Current(), rt)
	return w.following, nil
}

// ui is the section; a saved change is applied to the transcriber built
// before it, as the composition root does.
func (w *transcriptionSettingsWorld) ui() (transcriptionSection, error) {
	if w.sectionUI != nil {
		return w.sectionUI, nil
	}
	t, err := w.transcriber()
	if err != nil {
		return nil, err
	}
	s, err := newTranscriptionSection(transcriptionSectionDeps{
		Store:   w.store,
		Applied: func(s ports.Settings) { w.applyErr = t.Apply(s) },
		Now:     func() time.Time { return w.now },
		Locator: rmw.ffmpeg,
	})
	if err != nil {
		return nil, err
	}
	w.sectionUI = s
	return s, nil
}

// refusedWith checks err carries the code, with no parameter.
func refusedWith(err error, code string) error {
	c, ok := errcode.As(err)
	if !ok || string(c.Code) != code || len(c.Params) != 0 {
		return fmt.Errorf("refused with %w, want the code %s", err, code)
	}
	return nil
}

// fieldOf reads a field of v by name, promoted fields included.
func fieldOf(v any, name string) (reflect.Value, error) {
	f := reflect.ValueOf(v).FieldByName(name)
	if !f.IsValid() {
		return f, fmt.Errorf("%T has no %s", v, name)
	}
	return f, nil
}

func initTranscriptionChoice(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		tsw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if tsw != nil {
			_ = os.RemoveAll(tsw.dir)
		}
		return ctx, nil
	})
	world := func() (*transcriptionSettingsWorld, error) {
		if tsw == nil {
			return nil, errors.New("no configuration file: the Background declares it")
		}
		return tsw, nil
	}

	// The configuration file.
	step(sc, `^the configuration file declares the providers:$`, func(ctx context.Context, table *godog.Table) error {
		dir, err := os.MkdirTemp("", "kleia-transcription-settings-")
		if err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		w := &transcriptionSettingsWorld{
			dir: dir, section: map[string]string{}, toolkit: map[string]string{},
			now: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC),
		}
		tsw = w
		q := &answerQueue{arrived: make(chan struct{})}
		rmw = &remoteWorld{
			keychain: map[ports.SecretRef]string{},
			queue:    q,
			client:   &http.Client{Transport: q},
			ffmpeg:   &fakeFFmpeg{path: filepath.Join(os.TempDir(), "kleia-system", "bin", "ffmpeg")},
			files:    map[string][]byte{},
		}
		for _, row := range table.Rows[1:] {
			id, kind, address, key := row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value, row.Cells[3].Value
			entry := fmt.Sprintf("  - id: %s\n    kind: %s\n    base_url: %q\n", id, kind, address)
			if key != "" {
				ref := ports.SecretRef("provider/" + id)
				rmw.keychain[ref] = key
				entry += fmt.Sprintf("    api_key: %s\n", ref)
			}
			w.providers = append(w.providers, entry)
		}
		return w.write(ctx)
	})
	step(sc, `^the configuration file also declares the OpenAI-compatible provider "([^"]+)" at "([^"]+)", marked (nothing|trusted|local)$`, func(ctx context.Context, id, address, mark string) error {
		w, err := world()
		if err != nil {
			return err
		}
		entry := fmt.Sprintf("  - id: %s\n    kind: openai\n    base_url: %q\n", id, address)
		if mark != "nothing" {
			entry += fmt.Sprintf("    %s: true\n", mark)
		}
		w.providers = append(w.providers, entry)
		return w.write(ctx)
	})
	step(sc, `^the configuration file chooses the model "([^"]+)" of "([^"]+)" for transcription$`, func(ctx context.Context, model, provider string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.section["provider"], w.section["model"] = provider, model
		return w.write(ctx)
	})
	step(sc, `^the configuration file sets the transcription upload limit to (\d+) MiB$`, func(ctx context.Context, mib string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.section["max_upload_mib"] = mib
		return w.write(ctx)
	})

	step(sc, `^the configuration file still sets the size "([^"]+)" of the removed speech model$`, func(ctx context.Context, size string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.section["model_size"] = size
		return w.write(ctx)
	})
	step(sc, `^Kleia loaded the configuration file without a problem$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		if _, err := yamlconfig.New(filepath.Join(w.dir, "config.yaml")).Load(ctx); err != nil {
			return fmt.Errorf("the configuration file does not load: %w", err)
		}
		return nil
	})
	step(sc, `^the configuration file no longer holds "([^"]+)"$`, func(key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(w.dir, "config.yaml"))
		if err != nil {
			return fmt.Errorf("configuration file: %w", err)
		}
		if strings.Contains(string(data), key) {
			return fmt.Errorf("the configuration file still holds %q:\n%s", key, data)
		}
		return nil
	})

	// The section.
	step(sc, `^the user (?:chooses|chose) the model "([^"]+)" of "([^"]+)" for transcription$`, func(model, provider string) error {
		w, err := world()
		if err != nil {
			return err
		}
		s, err := w.ui()
		if err != nil {
			return err
		}
		if err := s.SetProvider(transcriptionChoiceView{Provider: provider, Model: model}); err != nil {
			return fmt.Errorf("the choice was refused: %s", described(err))
		}
		if w.applyErr != nil {
			return fmt.Errorf("the saved choice was not applied to the transcriber: %w", w.applyErr)
		}
		return nil
	})
	step(sc, `^the user opens the transcription section$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		s, err := w.ui()
		if err != nil {
			return err
		}
		w.view, err = s.View(ctx)
		return err
	})
	step(sc, `^the section offers the transcription providers:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		var want []transcriptionProviderView
		for _, row := range table.Rows[1:] {
			want = append(want, transcriptionProviderView{ID: row.Cells[0].Value, Remote: row.Cells[1].Value == "yes"})
		}
		if !slices.Equal(w.view.Providers, want) {
			return fmt.Errorf("the section offers %+v, want %+v (remote: the sound leaves the computer)", w.view.Providers, want)
		}
		return nil
	})
	step(sc, `^the section offers "([^"]+)" with the sound (leaving|staying on) the computer$`, func(id, leaves string) error {
		w, err := world()
		if err != nil {
			return err
		}
		i := slices.IndexFunc(w.view.Providers, func(p transcriptionProviderView) bool { return p.ID == id })
		if i < 0 {
			return fmt.Errorf("the section does not offer %q: %+v", id, w.view.Providers)
		}
		if want := leaves == "leaving"; w.view.Providers[i].Remote != want {
			return fmt.Errorf("the section offers %q as remote=%v, want remote=%v", id, w.view.Providers[i].Remote, want)
		}
		return nil
	})
	step(sc, `^the section says no system ffmpeg was found, recordings over (\d+) MiB being refused$`, func(mib int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.view.FFmpeg || w.view.MaxUploadMiB != mib {
			return fmt.Errorf("the section says ffmpeg found=%v, upload limit %d MiB; want not found, %d MiB", w.view.FFmpeg, w.view.MaxUploadMiB, mib)
		}
		return nil
	})
	step(sc, `^the section shows no transcription choice$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.view.Provider != "" || w.view.Model != "" {
			return fmt.Errorf("the section shows the choice %q / %q, want none", w.view.Provider, w.view.Model)
		}
		return nil
	})

	// What the configuration file keeps.
	step(sc, `^the configuration file chooses the model "([^"]+)" of "([^"]+)" for transcription, with the consent dated "([^"]+)"$`, func(ctx context.Context, model, provider, at string) error {
		w, err := world()
		if err != nil {
			return err
		}
		want, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("date: %w", err)
		}
		s, err := yamlconfig.New(filepath.Join(w.dir, "config.yaml")).Load(ctx)
		if err != nil {
			return fmt.Errorf("loading the file again: %w", err)
		}
		t := s.Transcription
		got := map[string]any{}
		for _, name := range []string{"Provider", "Model", "ConsentedAt"} {
			f, err := fieldOf(t, name)
			if err != nil {
				return err
			}
			got[name] = f.Interface()
		}
		consent, ok := got["ConsentedAt"].(time.Time)
		if !ok {
			return fmt.Errorf("ports.TranscriptionSettings.ConsentedAt is %T, want time.Time", got["ConsentedAt"])
		}
		if got["Provider"] != provider || got["Model"] != model || !consent.Equal(want) {
			return fmt.Errorf("the file chooses %v / %v, consent %v; want %s / %s, consent %v", got["Provider"], got["Model"], consent, provider, model, want)
		}
		return nil
	})

	// The attachments and the dictation.
	step(sc, `^the recording "([^"]+)" attached next is transcribed by "([^"]+)", the transcript naming it$`, func(ctx context.Context, name, provider string) error {
		w, err := world()
		if err != nil {
			return err
		}
		t, err := w.transcriber()
		if err != nil {
			return err
		}
		data, ok := rmw.files[name]
		if !ok {
			return fmt.Errorf("no recording %q", name)
		}
		limits := attachment.EffectiveLimits(w.store.Current().Attachments)
		tr, err := t.Transcribe(ctx, ports.TranscribeRequest{Data: data, MaxDuration: limits.MaxAudioDuration}, nil)
		if err != nil {
			return fmt.Errorf("the transcription failed: %s", described(err))
		}
		f, err := fieldOf(tr, "Provider")
		if err != nil {
			return err
		}
		if f.Interface() != provider {
			return fmt.Errorf("the transcript names the provider %v, want %q", f.Interface(), provider)
		}
		return nil
	})
	step(sc, `^the recording "([^"]+)" attached next is refused with the code "([^"]+)"$`, func(ctx context.Context, name, code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		t, err := w.transcriber()
		if err != nil {
			return err
		}
		data, ok := rmw.files[name]
		if !ok {
			return fmt.Errorf("no recording %q", name)
		}
		_, err = t.Transcribe(ctx, ports.TranscribeRequest{Data: data}, nil)
		return refusedWith(err, code)
	})
	step(sc, `^the dictation is refused with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.dictated != "" {
			return fmt.Errorf("the dictation typed %q", w.dictated)
		}
		return refusedWith(w.err, code)
	})
	step(sc, `^the user dictates "([^"]+)"$`, func(ctx context.Context, name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		t, err := w.transcriber()
		if err != nil {
			return err
		}
		data, ok := rmw.files[name]
		if !ok {
			return fmt.Errorf("no recording %q", name)
		}
		w.dictated, w.err = wails.NewDictationService(t, w.store.Current).Transcribe(ctx, data)
		return nil
	})
	step(sc, `^the dictation types "([^"]*)"$`, func(text string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("the dictation failed: %s", described(w.err))
		}
		if w.dictated != text {
			return fmt.Errorf("the dictation types %q, want %q", w.dictated, text)
		}
		return nil
	})

	// Building the transcriber.
	step(sc, `^Kleia builds the transcriber from the configuration file$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		rt, err := w.runtime()
		if err != nil {
			return err
		}
		w.following, w.err = newFollowingTranscriber(w.store.Current(), rt)
		return nil
	})
	step(sc, `^the transcriber is refused with the code "([^"]+)" and the parameters "([^"]*)"$`, func(code, params string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err == nil {
			return errors.New("the transcriber was built")
		}
		coded, ok := errcode.As(w.err)
		if !ok {
			return fmt.Errorf("an error without a code, want %s: %w", code, w.err)
		}
		if string(coded.Code) != code || fmt.Sprint(coded.Params) != fmt.Sprint(parameters(params)) {
			return fmt.Errorf("code %s %v, want %s %v", coded.Code, coded.Params, code, parameters(params))
		}
		return nil
	})
}
