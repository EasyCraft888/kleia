package yamlconfig

import (
	"slices"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// documentsFile holds the routing of document analysis (E38-9): the
// ordered module ids of each document type, and the dated consents to the
// remote modules. Absent, Kleia uses its default table. The module ids are
// checked by the router, which knows the modules registered.
type documentsFile struct {
	Routes map[string][]string `yaml:"routes,omitempty"`
	// Consented is the date of the consent to each remote module, RFC 3339.
	Consented map[string]string `yaml:"consented,omitempty"`
}

// settings validates the section: an unknown document type, an empty or
// repeated module id, or a consent that is no date is a problem. add
// records a problem.
func (documents *documentsFile) settings(add func(format string, arguments ...any)) ports.DocumentAnalysisSettings {
	var out ports.DocumentAnalysisSettings
	if documents == nil {
		return out
	}
	if documents.Routes != nil {
		out.Routes = make(map[ports.DocumentType][]string, len(documents.Routes))
	}
	for kind, ids := range documents.Routes {
		documentType := ports.DocumentType(kind)
		if !slices.Contains(ports.DocumentTypes(), documentType) {
			add("documents.routes: %q is not a document type (pdf, image, office or other)", kind)
			continue
		}
		for i, id := range ids {
			switch {
			case id == "":
				add("documents.routes.%s[%d]: a module id is required", kind, i)
			case slices.Contains(ids[:i], id):
				add("documents.routes.%s: the module %q is listed twice", kind, id)
			}
		}
		out.Routes[documentType] = slices.Clone(ids)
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

// documentsToFile writes the section; the default table with no consent
// writes none. A table written lists every type, so that a table with no
// module at all is not read back as the default one.
func documentsToFile(settings ports.DocumentAnalysisSettings) *documentsFile {
	if settings.Routes == nil && len(settings.ConsentedAt) == 0 {
		return nil
	}
	documents := &documentsFile{}
	if settings.Routes != nil {
		documents.Routes = make(map[string][]string, len(ports.DocumentTypes()))
		for _, documentType := range ports.DocumentTypes() {
			documents.Routes[string(documentType)] = append([]string{}, settings.Routes[documentType]...)
		}
	}
	if len(settings.ConsentedAt) > 0 {
		documents.Consented = make(map[string]string, len(settings.ConsentedAt))
		for id, consentedAt := range settings.ConsentedAt {
			documents.Consented[id] = consentedAt.UTC().Format(time.RFC3339)
		}
	}
	return documents
}
