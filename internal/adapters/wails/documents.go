package wails

import (
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DocumentModuleState is the state of a module of document analysis, as the
// Documents section shows it.
type DocumentModuleState string

// The states of a module.
const (
	DocumentModuleReady DocumentModuleState = "ready"
	// DocumentModuleNotConfigured: its program, key or address is missing.
	DocumentModuleNotConfigured DocumentModuleState = "not_configured"
	// DocumentModuleNeedsAccount: its service needs the user's account.
	DocumentModuleNeedsAccount DocumentModuleState = "needs_account"
)

// DocumentModule is a module of document analysis registered at build
// time: its id in the routing table, whether the documents it reads leave
// this computer (ports.LeavesMachine of its address), and its state.
type DocumentModule struct {
	ID     string
	Remote bool
	State  DocumentModuleState
}

// DocumentsDeps are what the Documents section needs.
type DocumentsDeps struct {
	Store SettingsStore
	// Modules is the module registry: the modules that exist, in the order
	// the section offers them, with their current state.
	Modules func() []DocumentModule
	// Applied is called with the saved settings: Kleia rebuilds the router
	// of document analysis.
	Applied func(ports.Settings)
	// Now dates the consent to a remote module; nil is time.Now.
	Now func() time.Time
}

// DocumentsService is the "Documents" section of the settings (E38-9): the
// ordered modules that read each document type. Every change is saved to
// the configuration file and rebuilds the router.
type DocumentsService struct {
	dependencies DocumentsDeps
}

// NewDocumentsService creates the service.
func NewDocumentsService(dependencies DocumentsDeps) *DocumentsService {
	if dependencies.Modules == nil {
		dependencies.Modules = func() []DocumentModule { return nil }
	}
	if dependencies.Applied == nil {
		dependencies.Applied = func(ports.Settings) {}
	}
	if dependencies.Now == nil {
		dependencies.Now = time.Now
	}
	return &DocumentsService{dependencies: dependencies}
}

// DocumentTypeView is a document type and the ids of its modules, in the
// order they are tried.
type DocumentTypeView struct {
	Type    string   `json:"type"`
	Modules []string `json:"modules"`
}

// DocumentModuleView is a module as the section shows it. Consented: the
// user consented once to send documents to it.
type DocumentModuleView struct {
	ID        string              `json:"id"`
	Remote    bool                `json:"remote"`
	State     DocumentModuleState `json:"state"`
	Consented bool                `json:"consented"`
}

// DocumentsView is the section: every type, in order, and every module.
type DocumentsView struct {
	Types   []DocumentTypeView   `json:"types"`
	Modules []DocumentModuleView `json:"modules"`
}

// View returns the section: the effective table — the default one when the
// settings hold none, without the ids that are no registered module, as
// the router reads it — and the registered modules.
func (service *DocumentsService) View() DocumentsView {
	settings := service.dependencies.Store.Current().Documents
	table := settings.Table()
	modules := service.dependencies.Modules()
	registered := make(map[string]bool, len(modules))
	view := DocumentsView{Types: []DocumentTypeView{}, Modules: []DocumentModuleView{}}
	for _, documentModule := range modules {
		registered[documentModule.ID] = true
		_, consented := settings.ConsentedAt[documentModule.ID]
		view.Modules = append(view.Modules, DocumentModuleView{ID: documentModule.ID, Remote: documentModule.Remote, State: documentModule.State, Consented: consented})
	}
	for _, documentType := range ports.DocumentTypes() {
		ids := slices.DeleteFunc(slices.Clone(table[documentType]), func(id string) bool { return !registered[id] })
		view.Types = append(view.Types, DocumentTypeView{Type: string(documentType), Modules: append([]string{}, ids...)})
	}
	return view
}

// Consent records the user's consent to send documents to the remote
// module id, dated: the interface calls it only when the user confirms
// "Documents leave this computer". A consent given before keeps its date;
// a local module needs none. A module not registered is
// settings.unknown_module {id}. The router reads the module from then on.
func (service *DocumentsService) Consent(id string) error {
	modules := service.dependencies.Modules()
	i := slices.IndexFunc(modules, func(documentModule DocumentModule) bool { return documentModule.ID == id })
	if i < 0 {
		return fail(errcode.New(errcode.SettingsUnknownModule, "id", id))
	}
	settings := service.dependencies.Store.Current()
	if _, given := settings.Documents.ConsentedAt[id]; given || !modules[i].Remote {
		return nil
	}
	next := settings.Documents.Clone()
	if next.ConsentedAt == nil {
		next.ConsentedAt = map[string]time.Time{}
	}
	next.ConsentedAt[id] = service.dependencies.Now().UTC().Truncate(time.Second)
	return service.save(settings, next)
}

// SetRoutes saves the table: each document type and the ids of its
// modules, in order; a type absent has no module. An unknown type or a
// module listed twice is settings.invalid, a module not registered
// settings.unknown_module {id}. It never records a consent (Consent
// does): a remote module listed without one reads nothing. A change writes
// one line to the application log, module ids only.
func (service *DocumentsService) SetRoutes(routes map[string][]string) error {
	registered := map[string]bool{}
	for _, documentModule := range service.dependencies.Modules() {
		registered[documentModule.ID] = true
	}
	table := make(map[ports.DocumentType][]string, len(ports.DocumentTypes()))
	for _, documentType := range ports.DocumentTypes() {
		table[documentType] = []string{}
	}
	for kind, ids := range routes {
		documentType := ports.DocumentType(kind)
		if _, known := table[documentType]; !known {
			return fail(errcode.New(errcode.SettingsInvalid))
		}
		for i, id := range ids {
			if !registered[id] {
				return fail(errcode.New(errcode.SettingsUnknownModule, "id", id))
			}
			if slices.Contains(ids[:i], id) {
				return fail(errcode.New(errcode.SettingsInvalid))
			}
		}
		table[documentType] = slices.Clone(ids)
	}
	settings := service.dependencies.Store.Current()
	next := settings.Documents.Clone()
	next.Routes = table
	return service.save(settings, next)
}

// Reset restores the default table; the consents are kept.
func (service *DocumentsService) Reset() error {
	settings := service.dependencies.Store.Current()
	next := settings.Documents.Clone()
	next.Routes = nil
	return service.save(settings, next)
}

func (service *DocumentsService) save(settings ports.Settings, next ports.DocumentAnalysisSettings) error {
	from, to := loggedRoutes(settings.Documents), loggedRoutes(next)
	settings.Documents = next
	if err := service.dependencies.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	service.dependencies.Applied(settings)
	if !maps.EqualFunc(from, to, slices.Equal) {
		slog.Info("provider choice changed", "capability", string(ports.CapabilityDocumentAnalysis), "from", from, "to", to)
	}
	return nil
}

// loggedRoutes is the effective table as the application log writes it:
// type → module ids, the types with no module left out.
func loggedRoutes(analysis ports.DocumentAnalysisSettings) map[string][]string {
	out := map[string][]string{}
	for documentType, ids := range analysis.Table() {
		if len(ids) > 0 {
			out[string(documentType)] = ids
		}
	}
	return out
}
