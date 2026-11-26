package acceptance_test

import (
	"context"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-9 seam: the only place the steps reach what E38-9 creates — the
// document analysis settings (ports.DocumentAnalysisSettings, under
// Settings.Documents), the Wails DocumentsService and the router built from
// the settings. The bodies below wire them:
//
//	newDocumentsSettings: wails.NewDocumentsService(wails.DocumentsDeps{
//	  Store: d.Store, Modules: <d.Modules as the module registry>,
//	  Applied: d.Applied, Now: d.Now}), its View/SetRoutes/Consent/Reset adapted to
//	  documentsSettings (the views converted field for field).
//	documentRoutes: the effective table of s.Documents — the zero value is
//	  the default table (no module for any type, E38-18) — keyed by
//	  string(ports.DocumentType); a type with no module may be absent.
//	documentConsents: s.Documents.ConsentedAt.
//	documentRouterFor, documentRouterDropping: the router of the table of
//	  s over these modules (and the ids it left out),
//	  built by the same exported function cmd/assistant calls at start and
//	  on every settings change, each sceneModule wrapped as
//	  docrouter_seam_test.go wraps it.
//
// Nothing else in the steps names these declarations.

// documentsModuleSpec is a module of the module registry, as the settings
// section shows it.
type documentsModuleSpec struct {
	ID     string
	Remote bool
	// State is "ready", "not_configured" or "needs_account".
	State string
}

// documentsSettingsDeps are what the Documents section is given.
type documentsSettingsDeps struct {
	Store wails.SettingsStore
	// Modules are the modules registered at build time.
	Modules []documentsModuleSpec
	// Applied is called with the saved settings: Kleia rebuilds the router.
	Applied func(ports.Settings)
	// Now dates the consent to a remote module.
	Now func() time.Time
}

// documentsTypeView is a document type and the ids of its modules, in
// order.
type documentsTypeView struct {
	Type    string
	Modules []string
}

// documentsModuleView is a module as the section shows it.
type documentsModuleView struct {
	ID        string
	Remote    bool
	State     string // ready, not_configured, needs_account
	Consented bool   // the user consented to it once
}

// documentsView is the Documents section.
type documentsView struct {
	Types   []documentsTypeView
	Modules []documentsModuleView
}

// documentsSettings is wails.DocumentsService as the steps call it.
type documentsSettings interface {
	View(ctx context.Context) (documentsView, error)
	// SetRoutes saves the table (type → module ids, in order).
	SetRoutes(ctx context.Context, routes map[string][]string) error
	// Consent records the consent to a remote module: the interface calls
	// it when the user confirms the dialog, before saving the table.
	Consent(ctx context.Context, id string) error
	Reset(ctx context.Context) error
}

// newDocumentsSettings builds the Documents section's service.
func newDocumentsSettings(d documentsSettingsDeps) (documentsSettings, error) {
	modules := make([]wails.DocumentModule, 0, len(d.Modules))
	for _, m := range d.Modules {
		modules = append(modules, wails.DocumentModule{ID: m.ID, Remote: m.Remote, State: wails.DocumentModuleState(m.State)})
	}
	return documentsService{wails.NewDocumentsService(wails.DocumentsDeps{
		Store: d.Store, Modules: func() []wails.DocumentModule { return modules }, Applied: d.Applied, Now: d.Now,
	})}, nil
}

// documentsService is wails.DocumentsService as documentsSettings.
type documentsService struct{ s *wails.DocumentsService }

func (d documentsService) View(context.Context) (documentsView, error) {
	v := d.s.View()
	var out documentsView
	for _, t := range v.Types {
		out.Types = append(out.Types, documentsTypeView{Type: t.Type, Modules: t.Modules})
	}
	for _, m := range v.Modules {
		out.Modules = append(out.Modules, documentsModuleView{ID: m.ID, Remote: m.Remote, State: string(m.State), Consented: m.Consented})
	}
	return out, nil
}

func (d documentsService) SetRoutes(_ context.Context, routes map[string][]string) error {
	return d.s.SetRoutes(routes) //nolint:wrapcheck // the coded error of the service, as the interface gets it
}

func (d documentsService) Consent(_ context.Context, id string) error {
	return d.s.Consent(id) //nolint:wrapcheck // the coded error of the service, as the interface gets it
}

func (d documentsService) Reset(context.Context) error {
	return d.s.Reset() //nolint:wrapcheck // the coded error of the service, as the interface gets it
}

// documentRoutes is the effective routing table of the settings.
func documentRoutes(s ports.Settings) (map[string][]string, error) {
	out := map[string][]string{}
	for t, ids := range s.Documents.Table() {
		out[string(t)] = ids
	}
	return out, nil
}

// documentConsents are the dated consents of the settings, by module id.
func documentConsents(s ports.Settings) (map[string]time.Time, error) {
	return s.Documents.ConsentedAt, nil
}

// documentRouterFor is the router Kleia builds from the settings over
// these modules.
func documentRouterFor(s ports.Settings, modules []sceneModule) (ports.TextExtractor, error) {
	r, _, err := documentRouterDropping(s, modules)
	return r, err
}

// documentRouterDropping is documentRouterFor with the ids of the table
// left out, as "type/id": the modules the router does not know (E38-18).
func documentRouterDropping(s ports.Settings, modules []sceneModule) (ports.TextExtractor, []string, error) {
	r, dropped, err := docrouter.FromSettings(s.Documents, wrapModules(modules)...)
	if err != nil {
		return nil, nil, err
	}
	return r, dropped, nil
}
