package acceptance_test

import (
	"context"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// Document analysis settings seam (E38-9, E47-10): the only place the
// steps reach the document analysis settings
// (ports.DocumentAnalysisSettings, under Settings.Documents) and the Wails
// DocumentsService. The bodies below wire them:
//
//	newDocumentsSettings: wails.NewDocumentsService(wails.DocumentsDeps{
//	  Store: d.Store, Types: <d.Types as ports.DocumentType>,
//	  Applied: d.Applied, Now: d.Now}), its View/SetProvider/Consent adapted
//	  to documentsSettings (the view converted field for field).
//	documentReader: s.Documents.Provider, who reads documents ("": no one).
//	documentConsents: s.Documents.ConsentedAt.
//	toolkitLeaves: s.Toolkit.LeavesMachine(), what makes the toolkit's
//	  module remote.
//
// Nothing else in the steps names these declarations.

// documentsSettingsDeps are what the Documents section is given.
type documentsSettingsDeps struct {
	Store wails.SettingsStore
	// Types are the document types the toolkit reads.
	Types []string
	// Applied is called with the saved settings: Kleia rebuilds the gate.
	Applied func(ports.Settings)
	// Now dates the consent to the toolkit.
	Now func() time.Time
}

// documentsView is the Documents section.
type documentsView struct {
	Provider  string // who reads documents; "": no one
	Remote    bool   // the documents leave this computer for the toolkit
	Consented bool   // the user consented to it once
	Types     []string
}

// documentsSettings is wails.DocumentsService as the steps call it.
type documentsSettings interface {
	View(ctx context.Context) (documentsView, error)
	// SetProvider saves who reads documents ("": no one).
	SetProvider(ctx context.Context, id string) error
	// Consent records the consent to the toolkit off this computer: the
	// interface calls it when the user confirms the dialog, before saving
	// the choice.
	Consent(ctx context.Context) error
}

// newDocumentsSettings builds the Documents section's service.
func newDocumentsSettings(d documentsSettingsDeps) (documentsSettings, error) {
	types := make([]ports.DocumentType, 0, len(d.Types))
	for _, documentType := range d.Types {
		types = append(types, ports.DocumentType(documentType))
	}
	return documentsService{wails.NewDocumentsService(wails.DocumentsDeps{
		Store: d.Store, Types: func() []ports.DocumentType { return types }, Applied: d.Applied, Now: d.Now,
	})}, nil
}

// documentsService is wails.DocumentsService as documentsSettings.
type documentsService struct{ s *wails.DocumentsService }

func (d documentsService) View(context.Context) (documentsView, error) {
	v := d.s.View()
	return documentsView{Provider: v.Provider, Remote: v.Remote, Consented: v.Consented, Types: v.Types}, nil
}

func (d documentsService) SetProvider(_ context.Context, id string) error {
	return d.s.SetProvider(id) //nolint:wrapcheck // the coded error of the service, as the interface gets it
}

func (d documentsService) Consent(context.Context) error {
	return d.s.Consent() //nolint:wrapcheck // the coded error of the service, as the interface gets it
}

// documentReader is who reads documents in the settings; "": no one.
func documentReader(s ports.Settings) string {
	return s.Documents.Provider
}

// documentConsents are the dated consents of the settings, by module id.
func documentConsents(s ports.Settings) map[string]time.Time {
	return s.Documents.ConsentedAt
}

// toolkitLeaves tells whether documents sent to the toolkit of the
// settings leave this computer.
func toolkitLeaves(s ports.Settings) bool {
	return s.Toolkit.LeavesMachine()
}
