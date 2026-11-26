package acceptance_test

import (
	"net/http"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-5 seam: the only place the steps reach what E38-5 creates — the
// docling module registered as the Kleia toolkit's document module
// (docling.Toolkit). The bodies below are:
//
//	toolkitRouter: the router of the settings s — its routing table and
//	  its consents — over the fake modules (each wrapped as
//	  newDocumentRouter wraps them) and
//	  docling.Toolkit(s.Toolkit, docling.Options{HTTP: rig.client, Timeout: rig.timeout}),
//	  built with docrouter.FromSettings, as cmd/assistant builds it at
//	  start and on every change of the settings.
//	toolkitRemote: docling.Toolkit(t, docling.Options{}).Remote, the flag
//	  the router gates on and the Documents section shows (cmd/assistant
//	  copies it into the module registry).
//
// Nothing else in the steps names the docling package for the toolkit.

// toolkitRig is what the toolkit module is given besides the settings:
// docling.Options, field for field.
type toolkitRig struct {
	client *http.Client
	// timeout is how long a conversion may take; 0 is 300 s.
	timeout time.Duration
}

// toolkitRouter is the router Kleia builds from the settings s, over the
// module "kleia_toolkit" and the other modules of the scenario.
func toolkitRouter(s ports.Settings, rig toolkitRig, modules []sceneModule) (ports.TextExtractor, error) {
	wrapped := make([]docrouter.Module, 0, len(modules)+1)
	for _, m := range modules {
		wrapped = append(wrapped, docrouter.Module{
			ID:       m.moduleID(),
			Supports: func(t ports.DocumentType) bool { return m.supports(string(t)) },
			Extract:  m.extract,
		})
	}
	wrapped = append(wrapped, docling.Toolkit(s.Toolkit, docling.Options{HTTP: rig.client, Timeout: rig.timeout}))
	r, _, err := docrouter.FromSettings(s.Documents, wrapped...)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// toolkitRemote tells whether the module "kleia_toolkit" of the endpoint t
// is remote: run only once the user consented to it.
func toolkitRemote(t ports.ToolkitSettings) bool {
	return docling.Toolkit(t, docling.Options{}).Remote
}
