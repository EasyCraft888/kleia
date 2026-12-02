package wails_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func newDocumentsService(t *testing.T) (*wails.DocumentsService, *yamlconfig.Store, *int) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	applied := 0
	return wails.NewDocumentsService(wails.DocumentsDeps{
		Store:   store,
		Types:   func() []ports.DocumentType { return []ports.DocumentType{ports.DocumentPDF, ports.DocumentOffice} },
		Applied: func(ports.Settings) { applied++ },
		Now:     func() time.Time { return time.Date(2026, 11, 26, 9, 0, 0, 500, time.UTC) },
	}), store, &applied
}

// moveToolkit saves the toolkit's address in the settings.
func moveToolkit(t *testing.T, store *yamlconfig.Store, toolkit ports.ToolkitSettings) {
	t.Helper()
	settings := store.Current()
	settings.Toolkit = toolkit
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
}

// With no choice, the section shows no reader, the toolkit on this
// computer, and the types it would read.
func TestDocumentsViewWithNoReader(t *testing.T) {
	service, _, _ := newDocumentsService(t)
	view := service.View()
	if view.Provider != "" || view.Remote || view.Consented || !slices.Equal(view.Types, []string{"pdf", "office"}) {
		t.Errorf("view %+v", view)
	}
	// A service given no types shows a list, never null.
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	bare := wails.NewDocumentsService(wails.DocumentsDeps{Store: store})
	if types := bare.View().Types; types == nil || len(types) != 0 {
		t.Errorf("types %v, want an empty list", types)
	}
}

// Choosing the toolkit on this computer needs no consent and records
// none; choosing no one turns document analysis off.
func TestDocumentsSetProvider(t *testing.T) {
	service, store, applied := newDocumentsService(t)
	if err := service.SetProvider(ports.KleiaToolkit); err != nil {
		t.Fatal(err)
	}
	analysis := store.Current().Documents
	if analysis.Provider != ports.KleiaToolkit || len(analysis.ConsentedAt) != 0 || *applied != 1 || service.View().Provider != ports.KleiaToolkit {
		t.Fatalf("documents %+v, applied %d: want the toolkit chosen and no consent", analysis, *applied)
	}
	if !slices.Contains(ports.ToolkitUsers(store.Current()), ports.CapabilityDocumentAnalysis) {
		t.Error("document analysis is not among the capabilities that use the toolkit")
	}
	// On this computer the consent is not needed, and not recorded.
	if err := service.Consent(); err != nil || len(store.Current().Documents.ConsentedAt) != 0 || *applied != 1 {
		t.Errorf("Consent on this computer = %v, documents %+v, applied %d", err, store.Current().Documents, *applied)
	}
	if err := service.SetProvider(""); err != nil {
		t.Fatal(err)
	}
	if store.Current().Documents.Chosen() || *applied != 2 {
		t.Errorf("after choosing no one %+v, applied %d", store.Current().Documents, *applied)
	}
	if coded, ok := errcode.As(service.SetProvider("cloud_ocr")); !ok || coded.Code != errcode.SettingsUnknownProvider || coded.Params["id"] != "cloud_ocr" {
		t.Errorf("SetProvider(cloud_ocr) = %v, want settings.unknown_provider", coded)
	}
	if store.Current().Documents.Chosen() || *applied != 2 {
		t.Error("a refused provider was saved")
	}
}

// The consent comes from Consent alone, the user's answer to the dialog:
// choosing a toolkit off this computer records none, and the gate of the
// saved settings then sends it nothing.
func TestDocumentsConsentOnlyThroughConsent(t *testing.T) {
	service, store, applied := newDocumentsService(t)
	moveToolkit(t, store, ports.ToolkitSettings{URL: "http://toolkit.team.example:8765"})
	if err := service.SetProvider(ports.KleiaToolkit); err != nil {
		t.Fatal(err)
	}
	view := service.View()
	if !view.Remote || view.Consented || len(store.Current().Documents.ConsentedAt) != 0 {
		t.Fatalf("view %+v, documents %+v: want a remote toolkit chosen with no consent", view, store.Current().Documents)
	}
	var asked int
	toolkit := docrouter.Module{ID: ports.KleiaToolkit, Remote: true, Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
		asked++
		return ports.ExtractedText{Text: "sent away"}, nil
	}}
	read := func() error {
		router, err := docrouter.FromSettings(store.Current().Documents, toolkit)
		if err != nil {
			t.Fatal(err)
		}
		_, err = router.Extract(context.Background(), nil, "application/pdf")
		return err
	}
	if coded, ok := errcode.As(read()); !ok || coded.Code != errcode.DocumentAnalysisNotConfigured || asked != 0 {
		t.Errorf("without consent: %v (asked %d), want document_analysis.not_configured and nothing sent", coded, asked)
	}
	if err := service.Consent(); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	analysis := store.Current().Documents
	if !analysis.ConsentedAt[ports.KleiaToolkit].Equal(want) || len(analysis.ConsentedAt) != 1 || *applied != 2 || !service.View().Consented {
		t.Fatalf("documents %+v, applied %d: want the consent to the toolkit, dated", analysis, *applied)
	}
	if err := read(); err != nil || asked != 1 {
		t.Errorf("once consented: %v (asked %d), want the toolkit asked", err, asked)
	}
	// A consent given before keeps its date, and saves nothing.
	if err := service.Consent(); err != nil || *applied != 2 {
		t.Errorf("Consent again = %v, applied %d", err, *applied)
	}
	// Choosing no one keeps the consent.
	if err := service.SetProvider(""); err != nil || !store.Current().Documents.ConsentedAt[ports.KleiaToolkit].Equal(want) {
		t.Errorf("after choosing no one: %v, documents %+v", err, store.Current().Documents)
	}
}

// A trusted toolkit off loopback does not leave this computer for the
// consent rule.
func TestDocumentsViewRemoteFollowsTheToolkit(t *testing.T) {
	service, store, _ := newDocumentsService(t)
	moveToolkit(t, store, ports.ToolkitSettings{URL: "http://toolkit.team.example:8765", Trusted: true})
	if service.View().Remote {
		t.Error("a trusted toolkit is shown as leaving this computer")
	}
}
