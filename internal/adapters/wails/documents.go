package wails

import (
	"log/slog"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DocumentsDeps are what the Documents section needs.
type DocumentsDeps struct {
	Store SettingsStore
	// Types are the document types the Kleia toolkit reads, in the order
	// the section names them.
	Types func() []ports.DocumentType
	// Applied is called with the saved settings: Kleia rebuilds the gate
	// of document analysis.
	Applied func(ports.Settings)
	// Now dates the consent; nil is time.Now.
	Now func() time.Time
}

// DocumentsService is the "Documents" section of the settings: whether
// the Kleia toolkit, the only reader of documents (ADR 0086), reads them.
// Every change is saved to the configuration file and rebuilds the gate.
type DocumentsService struct {
	dependencies DocumentsDeps
}

// NewDocumentsService creates the service.
func NewDocumentsService(dependencies DocumentsDeps) *DocumentsService {
	if dependencies.Types == nil {
		dependencies.Types = func() []ports.DocumentType { return nil }
	}
	if dependencies.Applied == nil {
		dependencies.Applied = func(ports.Settings) {}
	}
	if dependencies.Now == nil {
		dependencies.Now = time.Now
	}
	return &DocumentsService{dependencies: dependencies}
}

// DocumentsView is the section. Provider is who reads documents:
// "kleia_toolkit", or "" for no one. Remote: the documents leave this
// computer for the toolkit's address (ports.ToolkitSettings.LeavesMachine);
// the toolkit then reads them only once Consented. Types are the document
// types the toolkit reads.
type DocumentsView struct {
	Provider  string   `json:"provider"`
	Remote    bool     `json:"remote"`
	Consented bool     `json:"consented"`
	Types     []string `json:"types"`
}

// View returns the section; it sends nothing to the toolkit.
func (service *DocumentsService) View() DocumentsView {
	settings := service.dependencies.Store.Current()
	_, consented := settings.Documents.ConsentedAt[ports.KleiaToolkit]
	view := DocumentsView{
		Provider:  settings.Documents.Provider,
		Remote:    settings.Toolkit.LeavesMachine(),
		Consented: consented,
		Types:     []string{},
	}
	for _, documentType := range service.dependencies.Types() {
		view.Types = append(view.Types, string(documentType))
	}
	return view
}

// Consent records the user's consent to send documents to the Kleia
// toolkit off this computer, dated: the interface calls it only when the
// user confirms "Documents leave this computer". A consent given before
// keeps its date; a toolkit on this computer needs none.
func (service *DocumentsService) Consent() error {
	settings := service.dependencies.Store.Current()
	if _, given := settings.Documents.ConsentedAt[ports.KleiaToolkit]; given || !settings.Toolkit.LeavesMachine() {
		return nil
	}
	next := settings.Documents.Clone()
	if next.ConsentedAt == nil {
		next.ConsentedAt = map[string]time.Time{}
	}
	next.ConsentedAt[ports.KleiaToolkit] = service.dependencies.Now().UTC().Truncate(time.Second)
	return service.save(settings, next)
}

// SetProvider saves who reads documents: "kleia_toolkit", or "" for no
// one. Any other id is settings.unknown_provider {id}. It never records a
// consent (Consent does): a toolkit off this computer chosen without one
// reads nothing. A change writes one line to the application log, with the
// provider ids only.
func (service *DocumentsService) SetProvider(id string) error {
	if id != "" && id != ports.KleiaToolkit {
		return fail(errcode.New(errcode.SettingsUnknownProvider, "id", id))
	}
	settings := service.dependencies.Store.Current()
	next := settings.Documents.Clone()
	next.Provider = id
	return service.save(settings, next)
}

func (service *DocumentsService) save(settings ports.Settings, next ports.DocumentAnalysisSettings) error {
	from := settings.Documents.Provider
	settings.Documents = next
	if err := service.dependencies.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	service.dependencies.Applied(settings)
	if from != next.Provider {
		slog.Info("provider choice changed", "capability", string(ports.CapabilityDocumentAnalysis), "from", from, "to", next.Provider)
	}
	return nil
}
