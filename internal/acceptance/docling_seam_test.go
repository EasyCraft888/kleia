package acceptance_test

import (
	"net/http"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-8 seam: the only place the steps reach what E38-8 creates — the
// docling module (internal/adapters/docling) and ports.LeavesMachine.
// The bodies of both functions below are:
//
//	doclingRouter: the router of this table over the fake modules (each
//	  wrapped as newDocumentRouter wraps them) and
//	  docling.Module(docling.Options{
//		Config: func() docling.Config {
//			return docling.Config{URL: rig.url, APIKey: rig.apiKey}
//		},
//		Secrets: rig.secrets, HTTP: rig.client, MaxBytes: rig.maxBytes, Timeout: rig.timeout,
//	  }), built with docrouter.New.
//	endpointLeavesMachine: return ports.LeavesMachine(rawURL, trusted), nil.
//
// Nothing else in the steps names the docling package.

// doclingRig is what the docling module is given: docling.Options and
// docling.Config, field for field (Trusted only matters to the consent
// rule, checked through endpointLeavesMachine).
type doclingRig struct {
	url string // the address of docling-serve; empty: not configured
	// apiKey is the keychain reference of the key; empty: no key.
	apiKey  ports.SecretRef
	secrets ports.Secrets
	client  *http.Client
	// maxBytes is the size limit of a document; 0 is 100 MiB.
	maxBytes int64
	// timeout is how long a conversion may take; 0 is 300 s.
	timeout time.Duration
}

// doclingRouter is the router of this table (document type → module ids,
// in order) over the module "docling" built on rig and the other modules
// of the scenario.
func doclingRouter(table map[string][]string, rig doclingRig, modules []sceneModule) (ports.TextExtractor, error) {
	routes := make(docrouter.Table, len(table))
	for t, ids := range table {
		routes[ports.DocumentType(t)] = ids
	}
	wrapped := make([]docrouter.Module, 0, len(modules)+1)
	for _, m := range modules {
		wrapped = append(wrapped, docrouter.Module{
			ID:       m.moduleID(),
			Supports: func(t ports.DocumentType) bool { return m.supports(string(t)) },
			Extract:  m.extract,
		})
	}
	wrapped = append(wrapped, docling.Module(docling.Options{
		Config: func() docling.Config {
			return docling.Config{URL: rig.url, APIKey: rig.apiKey}
		},
		Secrets: rig.secrets, HTTP: rig.client, MaxBytes: rig.maxBytes, Timeout: rig.timeout,
	}))
	return docrouter.New(routes, wrapped...)
}

// endpointLeavesMachine says whether a document sent to rawURL, trusted or
// not, leaves the machine (ADR 0057's consent rule).
func endpointLeavesMachine(rawURL string, trusted bool) (bool, error) {
	return ports.LeavesMachine(rawURL, trusted), nil
}
