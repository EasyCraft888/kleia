package wails_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func newToolkitService(t *testing.T, change func(*ports.Settings)) (*wails.ToolkitService, *yamlconfig.Store, *int) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	if change != nil {
		change(&settings)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	applied := 0
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	return wails.NewToolkitService(wails.ToolkitDeps{
		Store: store, Applied: func(ports.Settings) { applied++ }, Now: func() time.Time { return now },
	}), store, &applied
}

// usingTheToolkit makes every capability choose the toolkit, each with a
// consent for the previous endpoint.
func usingTheToolkit(settings *ports.Settings) {
	date := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	settings.Toolkit = ports.ToolkitSettings{URL: "https://old.example.com"}
	settings.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
	settings.Transcription.ConsentedAt, settings.Transcription.ConsentedTo = date, "https://old.example.com/v1"
	settings.Knowledge.Embedder = ports.KnowledgeEmbedder{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, Dimensions: 8, ConsentedAt: date,
	}
	settings.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {ports.KleiaToolkit}}
	settings.Documents.ConsentedAt = map[string]time.Time{ports.KleiaToolkit: date}
}

func TestToolkitViewDefaults(t *testing.T) {
	service, _, _ := newToolkitService(t, nil)
	view := service.View()
	if view.URL != "" || view.DefaultURL != ports.DefaultToolkitURL || view.Trusted || view.Remote || len(view.Capabilities) != 0 {
		t.Fatalf("view %+v", view)
	}
	service, _, _ = newToolkitService(t, usingTheToolkit)
	view = service.View()
	if !view.Remote || !slices.Equal(view.Capabilities, []string{"transcription", "document_analysis", "embedding"}) {
		t.Fatalf("view %+v", view)
	}
}

func TestToolkitHealth(t *testing.T) {
	service, _, _ := newToolkitService(t, func(settings *ports.Settings) { settings.Toolkit.URL = "http://localhost:9000" })
	if got := service.Health(context.Background()).State; got != wails.ToolkitUnreachable {
		t.Errorf("a toolkit without health check: %s", got)
	}
	var asked []string
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	settings.Toolkit.URL = "http://localhost:9000"
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	health := func(ctx context.Context, toolkit ports.ToolkitSettings) bool {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("the health check is not bounded")
		}
		asked = append(asked, toolkit.BaseURL())
		return true
	}
	service = wails.NewToolkitService(wails.ToolkitDeps{Store: store, Health: health})
	if got := service.Health(context.Background()).State; got != wails.ToolkitReady || !slices.Equal(asked, []string{"http://localhost:9000"}) {
		t.Errorf("answering toolkit: %s, asked %v", got, asked)
	}
	for err, want := range map[error]string{
		nil: wails.ToolkitReady,
		errcode.New(errcode.SettingsProviderUnauthorized, "id", ports.KleiaToolkit): wails.ToolkitUnauthorized,
		errcode.New(errcode.SettingsInsecureTransport, "id", ports.KleiaToolkit):    wails.ToolkitUnreachable,
		errors.New("down"): wails.ToolkitUnreachable,
	} {
		service = wails.NewToolkitService(wails.ToolkitDeps{Store: store, Health: health,
			CheckKey: func(context.Context, ports.ToolkitSettings) error { return err }})
		if got := service.Health(context.Background()).State; got != want {
			t.Errorf("check key %v: %s, want %s", err, got, want)
		}
	}
}

func TestToolkitSetValidatesTheURL(t *testing.T) {
	service, store, applied := newToolkitService(t, nil)
	err := service.Set(wails.ToolkitChoiceView{URL: "ftp://toolkit.example.com"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidURL {
		t.Fatalf("ftp: %v", err)
	}
	if err := service.Set(wails.ToolkitChoiceView{URL: "http://localhost:9000/"}); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Toolkit; got.URL != "http://localhost:9000" || *applied != 1 {
		t.Fatalf("saved %+v, applied %d", got, *applied)
	}
	// The same endpoint again saves nothing.
	if err := service.Set(wails.ToolkitChoiceView{URL: "http://localhost:9000"}); err != nil || *applied != 1 {
		t.Fatalf("same endpoint: %v, applied %d", err, *applied)
	}
}

func TestToolkitSetNeedsAConsentOffLoopback(t *testing.T) {
	service, store, applied := newToolkitService(t, usingTheToolkit)
	err := service.Set(wails.ToolkitChoiceView{URL: "https://new.example.com"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsConsentRequired || coded.Params["id"] != ports.KleiaToolkit {
		t.Fatalf("no consent: %v", err)
	}
	if store.Current().Toolkit.URL != "https://old.example.com" || *applied != 0 {
		t.Fatal("saved without consent")
	}
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	want := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	if !settings.Transcription.ConsentedAt.Equal(want) || settings.Transcription.ConsentedTo != "https://new.example.com" {
		t.Errorf("transcription %+v", settings.Transcription)
	}
	if !settings.Knowledge.Embedder.ConsentedAt.Equal(want) {
		t.Errorf("embedder %+v", settings.Knowledge.Embedder)
	}
	if !settings.Documents.ConsentedAt[ports.KleiaToolkit].Equal(want) {
		t.Errorf("documents %+v", settings.Documents.ConsentedAt)
	}
}

func TestToolkitSetOnLoopbackWithdrawsTheConsents(t *testing.T) {
	service, store, _ := newToolkitService(t, usingTheToolkit)
	if err := service.Set(wails.ToolkitChoiceView{URL: ""}); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	if !settings.Transcription.ConsentedAt.IsZero() || settings.Transcription.ConsentedTo != "" || !settings.Knowledge.Embedder.ConsentedAt.IsZero() {
		t.Errorf("consents kept: %+v %+v", settings.Transcription, settings.Knowledge.Embedder)
	}
	if _, kept := settings.Documents.ConsentedAt[ports.KleiaToolkit]; kept {
		t.Errorf("documents consent kept: %+v", settings.Documents.ConsentedAt)
	}
	// Trusted off loopback asks no consent either.
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://lan.example.com", Trusted: true}); err != nil {
		t.Fatal(err)
	}
}

func TestToolkitHealthOutdated(t *testing.T) {
	_, store, _ := newToolkitService(t, nil)
	outdated := errcode.New(errcode.SettingsToolkitOutdated, "id", ports.KleiaToolkit, "required", "1", "found", "0")
	refused := func(context.Context, ports.ToolkitSettings) error {
		return errcode.New(errcode.SettingsProviderUnauthorized, "id", ports.KleiaToolkit)
	}
	for _, testCase := range []struct {
		name   string
		health bool
		info   error
		want   wails.ToolkitHealthView
	}{
		{"unreachable first", false, outdated, wails.ToolkitHealthView{State: wails.ToolkitUnreachable}},
		{"outdated before the key", true, outdated, wails.ToolkitHealthView{State: wails.ToolkitOutdated, ServerVersion: "0.0.0-old", RequiredRevision: 1}},
		{"an Info failure does not decide", true, errors.New("down"), wails.ToolkitHealthView{State: wails.ToolkitUnauthorized}},
		{"current", true, nil, wails.ToolkitHealthView{State: wails.ToolkitUnauthorized}},
	} {
		service := wails.NewToolkitService(wails.ToolkitDeps{
			Store:    store,
			Health:   func(context.Context, ports.ToolkitSettings) bool { return testCase.health },
			Info:     func(context.Context, ports.ToolkitSettings) (string, error) { return "0.0.0-old", testCase.info },
			CheckKey: refused,
		})
		if got := service.Health(context.Background()); got != testCase.want {
			t.Errorf("%s: %+v, want %+v", testCase.name, got, testCase.want)
		}
	}
}
