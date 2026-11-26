package acceptance_test

import (
	"context"
	"net/http"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/ports"
)

// E25-9 seam: the only place the steps reach the toolkit's document module
// for a book — docling.Toolkit, the module cmd/assistant registers as
// "kleia_toolkit" (documentToolkit), over the scenario's HTTP client. Its
// EPUB path (pandoc-server behind <toolkit>/v1/convert/epub) is E25-9's.

// ebookType is the document type of an EPUB book in the routing table.
const ebookType = ports.DocumentEbook

// toolkitBookModule is the module "kleia_toolkit" of the endpoint t, its
// requests sent through client.
func toolkitBookModule(t ports.ToolkitSettings, client *http.Client) indexReaderModule {
	return routerModule{docling.Toolkit(t, docling.Options{HTTP: client})}
}

// routerModule is a module of Kleia as the scenarios' router takes it.
type routerModule struct{ m docrouter.Module }

func (r routerModule) moduleID() string { return r.m.ID }

func (r routerModule) remote() bool { return r.m.Remote }

func (r routerModule) extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	if r.m.Supports != nil && !r.m.Supports(docrouter.TypeOf(mediaType)) {
		return ports.ExtractedText{}, ports.ErrModuleNotConfigured
	}
	return r.m.Extract(ctx, data, mediaType)
}
