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
//	toolkitRouter: the gate of the settings s — the user's consent — over
//	  client.DocumentModule(s.Toolkit), built with docrouter.FromSettings,
//	  as cmd/assistant builds it at start and on every change of the
//	  settings.
//	toolkitRemote: client.DocumentModule(t).Remote, whether the documents
//	  leave this computer for the toolkit.
//
// Nothing else in the steps names the toolkit's document module.

// toolkitRouter is the gate Kleia builds from the settings s, over the
// module "kleia_toolkit" of client.
func toolkitRouter(s ports.Settings, client *toolkitgrpc.Client) (ports.TextExtractor, error) {
	r, err := docrouter.FromSettings(s.Documents, client.DocumentModule(s.Toolkit))
	if err != nil {
		return nil, err
	}
	return r, nil
}

// toolkitRemote tells whether the module "kleia_toolkit" of the endpoint t
// is remote: its documents leave this computer.
func toolkitRemote(t ports.ToolkitSettings) bool {
	return newToolkitClient().DocumentModule(t).Remote
}
