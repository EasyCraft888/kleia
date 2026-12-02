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
		Store: store,
		Modules: func() []wails.DocumentModule {
			return []wails.DocumentModule{
				{ID: "reader", State: wails.DocumentModuleReady},
				{ID: "cloud", Remote: true, State: wails.DocumentModuleNeedsAccount},
			}
		},
		Applied: func(ports.Settings) { applied++ },
		Now:     func() time.Time { return time.Date(2026, 11, 26, 9, 0, 0, 500, time.UTC) },
	}), store, &applied
}

func TestDocumentsViewListsEveryTypeAndModule(t *testing.T) {
	service, _, _ := newDocumentsService(t)
	view := service.View()
	var types []string
	for _, documentType := range view.Types {
		types = append(types, documentType.Type)
		if documentType.Modules == nil {
			t.Errorf("type %s has nil modules: the interface reads a list", documentType.Type)
		}
	}
	if !slices.Equal(types, []string{"pdf", "image", "office", "ebook", "other"}) || len(view.Modules) != 2 ||
		view.Modules[1] != (wails.DocumentModuleView{ID: "cloud", Remote: true, State: wails.DocumentModuleNeedsAccount}) {
		t.Errorf("view %+v", view)
	}
}

// The consent comes from Consent alone, the user's answer to the dialog:
// saving a table, even one that lists a remote module, records none.
func TestDocumentsConsentOnlyThroughConsent(t *testing.T) {
	service, store, applied := newDocumentsService(t)
	if err := service.SetRoutes(map[string][]string{"pdf": {"cloud", "reader"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.SetRoutes(map[string][]string{"pdf": {"cloud", "reader"}, "office": {"reader"}}); err != nil {
		t.Fatal(err)
	}
	analysis := store.Current().Documents
	if !slices.Equal(analysis.Routes[ports.DocumentPDF], []string{"cloud", "reader"}) || len(analysis.ConsentedAt) != 0 || *applied != 2 {
		t.Fatalf("documents %+v, applied %d: want the table saved and no consent", analysis, *applied)
	}
	if service.View().Modules[1].Consented {
		t.Error("the section shows a consent never given")
	}
	// The gate still holds: the router of the saved settings does not run
	// the remote module.
	var asked int
	cloud := docrouter.Module{ID: "cloud", Remote: true, Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
		asked++
		return ports.ExtractedText{Text: "sent away"}, nil
	}}
	router, _, err := docrouter.FromSettings(analysis, cloud, docrouter.Module{ID: "reader", Extract: cloud.Extract})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := router.Extract(context.Background(), nil, "application/pdf"); err != nil || got.Module != "reader" || asked != 1 {
		t.Errorf("Extract = %+v, %v: want the local module, the remote one skipped", got, err)
	}
	if err := service.Consent("cloud"); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	if err := service.Consent("reader"); err != nil {
		t.Fatal(err)
	}
	analysis = store.Current().Documents
	if !analysis.ConsentedAt["cloud"].Equal(want) || len(analysis.ConsentedAt) != 1 || *applied != 3 {
		t.Fatalf("documents %+v, applied %d: want the consent to cloud alone", analysis, *applied)
	}
	if coded, ok := errcode.As(service.Consent("gone")); !ok || coded.Code != errcode.SettingsUnknownModule {
		t.Errorf("Consent(gone) = %v, want settings.unknown_module", coded)
	}
	if err := service.Reset(); err != nil {
		t.Fatal(err)
	}
	analysis = store.Current().Documents
	if analysis.Routes != nil || !analysis.ConsentedAt["cloud"].Equal(want) || !service.View().Modules[1].Consented {
		t.Errorf("after reset %+v", analysis)
	}
}

// The section shows the table the router reads: an id that is no
// registered module is left out.
func TestDocumentsViewLeavesOutAnUnknownModule(t *testing.T) {
	service, store, _ := newDocumentsService(t)
	settings := store.Current()
	settings.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {"gone", "reader"}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	if got := service.View().Types[0]; got.Type != "pdf" || !slices.Equal(got.Modules, []string{"reader"}) {
		t.Errorf("pdf lists %+v, want the reader alone", got)
	}
}

func TestDocumentsSetRoutesRefusesABadTable(t *testing.T) {
	service, store, applied := newDocumentsService(t)
	for name, testCase := range map[string]struct {
		routes map[string][]string
		code   errcode.Code
	}{
		"unknown type":   {map[string][]string{"scans": {"reader"}}, errcode.SettingsInvalid},
		"unknown module": {map[string][]string{"pdf": {"gone"}}, errcode.SettingsUnknownModule},
		"listed twice":   {map[string][]string{"pdf": {"reader", "reader"}}, errcode.SettingsInvalid},
	} {
		err := service.SetRoutes(testCase.routes)
		if coded, ok := errcode.As(err); !ok || coded.Code != testCase.code {
			t.Errorf("%s: %v, want %s", name, err, testCase.code)
		}
	}
	if store.Current().Documents.Routes != nil || *applied != 0 {
		t.Error("a refused table was saved")
	}
}
