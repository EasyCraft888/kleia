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
	s := store.Current()
	if change != nil {
		change(&s)
	}
	if err := store.Save(s); err != nil {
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
func usingTheToolkit(s *ports.Settings) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.Toolkit = ports.ToolkitSettings{URL: "https://old.example.com"}
	s.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
	s.Transcription.ConsentedAt, s.Transcription.ConsentedTo = at, "https://old.example.com/v1"
	s.Knowledge.Embedder = ports.KnowledgeEmbedder{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, Dimensions: 8, ConsentedAt: at,
	}
	s.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {ports.KleiaToolkit}}
	s.Documents.ConsentedAt = map[string]time.Time{ports.KleiaToolkit: at}
}

func TestToolkitViewDefaults(t *testing.T) {
	svc, _, _ := newToolkitService(t, nil)
	v := svc.View()
	if v.URL != "" || v.DefaultURL != ports.DefaultToolkitURL || v.Trusted || v.Remote || len(v.Capabilities) != 0 {
		t.Fatalf("view %+v", v)
	}
	svc, _, _ = newToolkitService(t, usingTheToolkit)
	v = svc.View()
	if !v.Remote || !slices.Equal(v.Capabilities, []string{"transcription", "document_analysis", "embedding"}) {
		t.Fatalf("view %+v", v)
	}
}

func TestToolkitHealth(t *testing.T) {
	svc, _, _ := newToolkitService(t, func(s *ports.Settings) { s.Toolkit.URL = "http://localhost:9000" })
	if got := svc.Health(context.Background()).State; got != wails.ToolkitUnreachable {
		t.Errorf("a toolkit without health check: %s", got)
	}
	var asked []string
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := store.Current()
	s.Toolkit.URL = "http://localhost:9000"
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	health := func(ctx context.Context, tk ports.ToolkitSettings) bool {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("the health check is not bounded")
		}
		asked = append(asked, tk.BaseURL())
		return true
	}
	svc = wails.NewToolkitService(wails.ToolkitDeps{Store: store, Health: health})
	if got := svc.Health(context.Background()).State; got != wails.ToolkitReady || !slices.Equal(asked, []string{"http://localhost:9000"}) {
		t.Errorf("answering toolkit: %s, asked %v", got, asked)
	}
	for err, want := range map[error]string{
		nil: wails.ToolkitReady,
		errcode.New(errcode.SettingsProviderUnauthorized, "id", ports.KleiaToolkit): wails.ToolkitUnauthorized,
		errcode.New(errcode.SettingsInsecureTransport, "id", ports.KleiaToolkit):    wails.ToolkitUnreachable,
		errors.New("down"): wails.ToolkitUnreachable,
	} {
		svc = wails.NewToolkitService(wails.ToolkitDeps{Store: store, Health: health,
			CheckKey: func(context.Context, ports.ToolkitSettings) error { return err }})
		if got := svc.Health(context.Background()).State; got != want {
			t.Errorf("check key %v: %s, want %s", err, got, want)
		}
	}
}

func TestToolkitSetValidatesTheURL(t *testing.T) {
	svc, store, applied := newToolkitService(t, nil)
	err := svc.Set(wails.ToolkitChoiceView{URL: "ftp://toolkit.example.com"})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInvalidURL {
		t.Fatalf("ftp: %v", err)
	}
	if err := svc.Set(wails.ToolkitChoiceView{URL: "http://localhost:9000/"}); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().Toolkit; got.URL != "http://localhost:9000" || *applied != 1 {
		t.Fatalf("saved %+v, applied %d", got, *applied)
	}
	// The same endpoint again saves nothing.
	if err := svc.Set(wails.ToolkitChoiceView{URL: "http://localhost:9000"}); err != nil || *applied != 1 {
		t.Fatalf("same endpoint: %v, applied %d", err, *applied)
	}
}

func TestToolkitSetNeedsAConsentOffLoopback(t *testing.T) {
	svc, store, applied := newToolkitService(t, usingTheToolkit)
	err := svc.Set(wails.ToolkitChoiceView{URL: "https://new.example.com"})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsConsentRequired || c.Params["id"] != ports.KleiaToolkit {
		t.Fatalf("no consent: %v", err)
	}
	if store.Current().Toolkit.URL != "https://old.example.com" || *applied != 0 {
		t.Fatal("saved without consent")
	}
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Fatal(err)
	}
	s := store.Current()
	want := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	if !s.Transcription.ConsentedAt.Equal(want) || s.Transcription.ConsentedTo != "https://new.example.com/v1" {
		t.Errorf("transcription %+v", s.Transcription)
	}
	if !s.Knowledge.Embedder.ConsentedAt.Equal(want) {
		t.Errorf("embedder %+v", s.Knowledge.Embedder)
	}
	if !s.Documents.ConsentedAt[ports.KleiaToolkit].Equal(want) {
		t.Errorf("documents %+v", s.Documents.ConsentedAt)
	}
}

func TestToolkitSetOnLoopbackWithdrawsTheConsents(t *testing.T) {
	svc, store, _ := newToolkitService(t, usingTheToolkit)
	if err := svc.Set(wails.ToolkitChoiceView{URL: ""}); err != nil {
		t.Fatal(err)
	}
	s := store.Current()
	if !s.Transcription.ConsentedAt.IsZero() || s.Transcription.ConsentedTo != "" || !s.Knowledge.Embedder.ConsentedAt.IsZero() {
		t.Errorf("consents kept: %+v %+v", s.Transcription, s.Knowledge.Embedder)
	}
	if _, kept := s.Documents.ConsentedAt[ports.KleiaToolkit]; kept {
		t.Errorf("documents consent kept: %+v", s.Documents.ConsentedAt)
	}
	// Trusted off loopback asks no consent either.
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://lan.example.com", Trusted: true}); err != nil {
		t.Fatal(err)
	}
}

func TestToolkitHealthOutdated(t *testing.T) {
	_, store, _ := newToolkitService(t, nil)
	outdated := errcode.New(errcode.SettingsToolkitOutdated, "id", ports.KleiaToolkit, "required", "1", "found", "0")
	refused := func(context.Context, ports.ToolkitSettings) error {
		return errcode.New(errcode.SettingsProviderUnauthorized, "id", ports.KleiaToolkit)
	}
	for _, c := range []struct {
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
		svc := wails.NewToolkitService(wails.ToolkitDeps{
			Store:    store,
			Health:   func(context.Context, ports.ToolkitSettings) bool { return c.health },
			Info:     func(context.Context, ports.ToolkitSettings) (string, error) { return "0.0.0-old", c.info },
			CheckKey: refused,
		})
		if got := svc.Health(context.Background()); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
