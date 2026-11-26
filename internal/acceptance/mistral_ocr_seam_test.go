package acceptance_test

import (
	"net/http"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/mistralocr"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-7 seam: the only place the steps reach what E38-7 creates, the Mistral
// OCR module of internal/adapters/mistralocr. Until it exists,
// mistralOCRRouter returns errNoMistralOCR and every Mistral OCR scenario
// fails on what it reads. The implementation replaces the body below, and
// only it, with:
//
//	routes := make(docrouter.Table, len(table))
//	for t, ids := range table {
//		routes[ports.DocumentType(t)] = ids
//	}
//	modules := []docrouter.Module{mistralocr.Module(mistralocr.Options{
//		Config:   func() mistralocr.Config { return mistralocr.Config{CapabilityChoice: rig.choice} },
//		Provider: rig.provider, Secrets: rig.secrets, HTTP: rig.client,
//		Ledger: rig.ledger, Now: rig.now,
//		MaxBytes: rig.maxBytes, MaxPages: rig.maxPages,
//	})}
//	for _, m := range others {
//		modules = append(modules, docrouter.Module{
//			ID:       m.moduleID(),
//			Supports: func(t ports.DocumentType) bool { return m.supports(string(t)) },
//			Extract:  m.extract,
//		})
//	}
//	return docrouter.New(routes, modules...)
//
// (if Provider ends up outside Options, the seam passes rig.provider where
// the implementation takes it, and only here). Nothing else in the steps
// names the package.

// mistralOCRModuleID is the id of the module in the routing table.
const mistralOCRModuleID = "mistral_ocr"

// mistralOCRRig is what the module is given: mistralocr.Options and Config,
// field for field.
type mistralOCRRig struct {
	// choice is the provider and model the user chose; zero: none.
	choice ports.CapabilityChoice
	// provider resolves an id against the providers of the settings.
	provider func(id string) (ports.ProviderConfig, bool)
	secrets  ports.Secrets
	client   *http.Client
	ledger   ports.UsageLedger
	now      func() time.Time
	// maxBytes and maxPages are the module's limits; 0 is 50 MiB and 1000.
	maxBytes int64
	maxPages int
}

// mistralOCRRouter is the router of this table (document type → the ids of
// its modules, in order) over the Mistral OCR module, "mistral_ocr", and
// these other modules.
func mistralOCRRouter(table map[string][]string, rig mistralOCRRig, others []sceneModule) (ports.TextExtractor, error) {
	routes := make(docrouter.Table, len(table))
	for t, ids := range table {
		routes[ports.DocumentType(t)] = ids
	}
	modules := []docrouter.Module{mistralocr.Module(mistralocr.Options{
		Config:   func() mistralocr.Config { return mistralocr.Config{CapabilityChoice: rig.choice} },
		Provider: rig.provider, Secrets: rig.secrets, HTTP: rig.client,
		Ledger: rig.ledger, Now: rig.now,
		MaxBytes: rig.maxBytes, MaxPages: rig.maxPages,
	})}
	for _, m := range others {
		modules = append(modules, docrouter.Module{
			ID:       m.moduleID(),
			Supports: func(t ports.DocumentType) bool { return m.supports(string(t)) },
			Extract:  m.extract,
		})
	}
	return docrouter.New(routes, modules...)
}
