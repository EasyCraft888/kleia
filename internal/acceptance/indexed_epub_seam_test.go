package acceptance_test

import (
	"context"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/ports"
)

// E25-9 seam: the only place the steps reach the toolkit's document module
// for a book — toolkitgrpc.Client.DocumentModule, the module cmd/assistant
// registers as "kleia_toolkit" (documentToolkit), reaching the scenario's
// gateway, whose Books upstream is pandoc-server (E45-3).

// toolkitBookModule is the module "kleia_toolkit" of the endpoint t.
func toolkitBookModule(t ports.ToolkitSettings) indexReaderModule {
	return routerModule{newToolkitClient().DocumentModule(t)}
}

// routerModule is a module of Kleia as the scenarios' router takes it.
type routerModule struct{ m docrouter.Module }

func (r routerModule) moduleID() string { return r.m.ID }

func (r routerModule) remote() bool { return r.m.Remote }

func (r routerModule) readsType(documentType ports.DocumentType) bool {
	return r.m.Supports == nil || r.m.Supports(documentType)
}

func (r routerModule) extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	return r.m.Extract(ctx, data, mediaType)
}
