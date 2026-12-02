package yamlconfig

import (
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// documentsFile holds document analysis (ADR 0086): who reads documents,
// the Kleia toolkit or no one, and the dated consents to send them off
// this computer. Absent, Kleia reads no document.
type documentsFile struct {
	// Provider is "kleia_toolkit", or absent for no one.
	Provider string `yaml:"provider,omitempty"`
	// Consented is the date of the consent to each remote module, RFC 3339.
	Consented map[string]string `yaml:"consented,omitempty"`
}

// settings validates the section: a provider other than the Kleia toolkit,
// or a consent that is no date, is a problem. add records a problem.
func (documents *documentsFile) settings(add func(format string, arguments ...any)) ports.DocumentAnalysisSettings {
	var out ports.DocumentAnalysisSettings
	if documents == nil {
		return out
	}
	switch documents.Provider {
	case "", ports.KleiaToolkit:
		out.Provider = documents.Provider
	default:
		add("documents.provider: %q does not read documents (only %s does)", documents.Provider, ports.KleiaToolkit)
	}
	for id, consentedAt := range documents.Consented {
		when, err := time.Parse(time.RFC3339, consentedAt)
		if err != nil {
			add("documents.consented.%s: an RFC 3339 date is required", id)
			continue
		}
		if out.ConsentedAt == nil {
			out.ConsentedAt = map[string]time.Time{}
		}
		out.ConsentedAt[id] = when
	}
	return out
}

// documentsToFile writes the section; settings with no reader and no
// consent write none.
func documentsToFile(settings ports.DocumentAnalysisSettings) *documentsFile {
	if settings.Provider == "" && len(settings.ConsentedAt) == 0 {
		return nil
	}
	documents := &documentsFile{Provider: settings.Provider}
	if len(settings.ConsentedAt) > 0 {
		documents.Consented = make(map[string]string, len(settings.ConsentedAt))
		for id, consentedAt := range settings.ConsentedAt {
			documents.Consented[id] = consentedAt.UTC().Format(time.RFC3339)
		}
	}
	return documents
}
