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
				{ID: "embedded", State: wails.DocumentModuleReady},
				{ID: "cloud", Remote: true, State: wails.DocumentModuleNeedsAccount},
			}
		},
		Applied: func(ports.Settings) { applied++ },
		Now:     func() time.Time { return time.Date(2026, 11, 26, 9, 0, 0, 500, time.UTC) },
	}), store, &applied
}

func TestDocumentsViewListsEveryTypeAndModule(t *testing.T) {
	svc, _, _ := newDocumentsService(t)
	v := svc.View()
	var types []string
	for _, ty := range v.Types {
		types = append(types, ty.Type)
		if ty.Modules == nil {
			t.Errorf("type %s has nil modules: the interface reads a list", ty.Type)
		}
	}
	if !slices.Equal(types, []string{"pdf", "image", "office", "other"}) || len(v.Modules) != 2 ||
		v.Modules[1] != (wails.DocumentModuleView{ID: "cloud", Remote: true, State: wails.DocumentModuleNeedsAccount}) {
		t.Errorf("view %+v", v)
	}
}

// The consent comes from Consent alone, the user's answer to the dialog:
// saving a table, even one that lists a remote module, records none.
func TestDocumentsConsentOnlyThroughConsent(t *testing.T) {
	svc, store, applied := newDocumentsService(t)
	if err := svc.SetRoutes(map[string][]string{"pdf": {"cloud", "embedded"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetRoutes(map[string][]string{"pdf": {"cloud", "embedded"}, "office": {"embedded"}}); err != nil {
		t.Fatal(err)
	}
	d := store.Current().Documents
	if !slices.Equal(d.Routes[ports.DocumentPDF], []string{"cloud", "embedded"}) || len(d.ConsentedAt) != 0 || *applied != 2 {
		t.Fatalf("documents %+v, applied %d: want the table saved and no consent", d, *applied)
	}
	if svc.View().Modules[1].Consented {
		t.Error("the section shows a consent never given")
	}
	// The gate still holds: the router of the saved settings does not run
	// the remote module.
	var asked int
	cloud := docrouter.Module{ID: "cloud", Remote: true, Extract: func(context.Context, []byte, string) (ports.ExtractedText, error) {
		asked++
		return ports.ExtractedText{Text: "sent away"}, nil
	}}
	r, _, err := docrouter.FromSettings(d, cloud, docrouter.Module{ID: "embedded", Extract: cloud.Extract})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.Extract(context.Background(), nil, "application/pdf"); err != nil || got.Module != "embedded" || asked != 1 {
		t.Errorf("Extract = %+v, %v: want the local module, the remote one skipped", got, err)
	}
	if err := svc.Consent("cloud"); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	if err := svc.Consent("embedded"); err != nil {
		t.Fatal(err)
	}
	d = store.Current().Documents
	if !d.ConsentedAt["cloud"].Equal(want) || len(d.ConsentedAt) != 1 || *applied != 3 {
		t.Fatalf("documents %+v, applied %d: want the consent to cloud alone", d, *applied)
	}
	if coded, ok := errcode.As(svc.Consent("gone")); !ok || coded.Code != errcode.SettingsUnknownModule {
		t.Errorf("Consent(gone) = %v, want settings.unknown_module", coded)
	}
	if err := svc.Reset(); err != nil {
		t.Fatal(err)
	}
	d = store.Current().Documents
	if d.Routes != nil || !d.ConsentedAt["cloud"].Equal(want) || !svc.View().Modules[1].Consented {
		t.Errorf("after reset %+v", d)
	}
}

// The section shows the table the router reads: an id that is no
// registered module is left out.
func TestDocumentsViewLeavesOutAnUnknownModule(t *testing.T) {
	svc, store, _ := newDocumentsService(t)
	s := store.Current()
	s.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {"gone", "embedded"}}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	if got := svc.View().Types[0]; got.Type != "pdf" || !slices.Equal(got.Modules, []string{"embedded"}) {
		t.Errorf("pdf lists %+v, want the embedded reader alone", got)
	}
}

func TestDocumentsSetRoutesRefusesABadTable(t *testing.T) {
	svc, store, applied := newDocumentsService(t)
	for name, c := range map[string]struct {
		routes map[string][]string
		code   errcode.Code
	}{
		"unknown type":   {map[string][]string{"scans": {"embedded"}}, errcode.SettingsInvalid},
		"unknown module": {map[string][]string{"pdf": {"gone"}}, errcode.SettingsUnknownModule},
		"listed twice":   {map[string][]string{"pdf": {"embedded", "embedded"}}, errcode.SettingsInvalid},
	} {
		err := svc.SetRoutes(c.routes)
		if coded, ok := errcode.As(err); !ok || coded.Code != c.code {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	if store.Current().Documents.Routes != nil || *applied != 0 {
		t.Error("a refused table was saved")
	}
}
