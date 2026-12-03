package catalog

import (
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/modelhttp"
	"github.com/easycraft/kleia/internal/ports"
)

// Every adapter of the catalog shares the model client, which gives up on a
// provider that sends nothing in time (F1-3).
func TestTheCatalogUsesTheModelClient(t *testing.T) {
	models := New(func() ports.Settings { return ports.Settings{} }, nil)
	if models.httpClient == nil || models.httpClient.Timeout != 0 {
		t.Fatalf("client %#v, expected the model client without overall limit", models.httpClient)
	}
	transport, ok := models.httpClient.Transport.(*modelhttp.Transport)
	if !ok || transport.Inactivity != modelhttp.InactivityTimeout {
		t.Fatalf("transport %#v, expected the model client's watchdog", models.httpClient.Transport)
	}
}
