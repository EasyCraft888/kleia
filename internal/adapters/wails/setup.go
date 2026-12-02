package wails

import (
	"log/slog"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
)

// SetupLLM names, among the missing pieces of the setup, the conversation
// model: no provider gives Kleia a model to chat with.
const SetupLLM = "llm"

// SetupDeps are what the setup wizard needs.
type SetupDeps struct {
	Store SettingsStore
	// Now dates the completion; nil is time.Now.
	Now func() time.Time
}

// SetupService tells the interface whether the setup wizard of the first
// launch opens (E38-15, ADR 0057) and records that the user went through
// it. The wizard saves each choice through the services of the settings
// sections: this service saves nothing else.
type SetupService struct {
	dependencies SetupDeps
}

// NewSetupService creates the service.
func NewSetupService(dependencies SetupDeps) *SetupService {
	if dependencies.Now == nil {
		dependencies.Now = time.Now
	}
	return &SetupService{dependencies: dependencies}
}

// SetupView is what the setup lacks: "llm" when no model is configured to
// chat with (as the model selector decides it, catalog.EffectiveDefault),
// then the capabilities with no provider (ports.UnconfiguredCapabilities).
// Needed: something lacks and the user never finished the wizard.
type SetupView struct {
	Needed    bool     `json:"needed"`
	Completed bool     `json:"completed"`
	Missing   []string `json:"missing"`
}

// Status returns the setup's state; it sends nothing anywhere.
func (service *SetupService) Status() SetupView {
	settings := service.dependencies.Store.Current()
	view := SetupView{Completed: settings.Setup.Completed(), Missing: missing(settings)}
	view.Needed = len(view.Missing) > 0 && !view.Completed
	return view
}

// Complete records, dated, that the user went through the wizard, whatever
// they chose or skipped: it no longer opens on its own. It writes one line
// to the application log with what the setup still lacks.
func (service *SetupService) Complete() error {
	settings := service.dependencies.Store.Current()
	settings.Setup.CompletedAt = service.dependencies.Now().UTC().Truncate(time.Second)
	if err := service.dependencies.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	slog.Info("setup wizard completed", "missing", missing(settings))
	return nil
}

func missing(settings ports.Settings) []string {
	out := []string{}
	if _, ok := catalog.EffectiveDefault(settings); !ok {
		out = append(out, SetupLLM)
	}
	for _, capability := range ports.UnconfiguredCapabilities(settings) {
		out = append(out, string(capability))
	}
	return out
}
