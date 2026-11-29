package acceptance_test

import (
	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-5 seam, moved to the gateway by E45-3: the only place the steps reach
// the Kleia toolkit's document module — toolkitgrpc.Client.DocumentModule,
// which cmd/assistant registers as "kleia_toolkit" (documentToolkit). The
// bodies below are:
//
//	toolkitRouter: the router of the settings s — its routing table and
//	  its consents — over the fake modules (each wrapped as
//	  newDocumentRouter wraps them) and client.DocumentModule(s.Toolkit),
//	  built with docrouter.FromSettings, as cmd/assistant builds it at
//	  start and on every change of the settings.
//	toolkitRemote: client.DocumentModule(t).Remote, the flag the router
//	  gates on and the Documents section shows (cmd/assistant copies it
//	  into the module registry).
//
// Nothing else in the steps names the toolkit's document module.

// toolkitRouter is the router Kleia builds from the settings s, over the
// module "kleia_toolkit" of client and the other modules of the scenario.
func toolkitRouter(s ports.Settings, client *toolkitgrpc.Client, modules []sceneModule) (ports.TextExtractor, error) {
	wrapped := make([]docrouter.Module, 0, len(modules)+1)
	for _, m := range modules {
		wrapped = append(wrapped, docrouter.Module{
			ID:       m.moduleID(),
			Supports: func(t ports.DocumentType) bool { return m.supports(string(t)) },
			Extract:  m.extract,
		})
	}
	wrapped = append(wrapped, client.DocumentModule(s.Toolkit))
	r, _, err := docrouter.FromSettings(s.Documents, wrapped...)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// toolkitRemote tells whether the module "kleia_toolkit" of the endpoint t
// is remote: run only once the user consented to it.
func toolkitRemote(t ports.ToolkitSettings) bool {
	return newToolkitClient().DocumentModule(t).Remote
}
