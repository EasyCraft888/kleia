package main

import (
	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/mistralocr"
	"github.com/easycraft/kleia/internal/ports"
)

// documentModules are the modules of document analysis registered next to
// the embedded reader, with no route: the routing table names them once
// the user chooses them. Mistral OCR (E38-7) and docling (E38-8) have no
// choice until their settings exist (E38-9).
func documentModules(settings func() ports.Settings, secrets ports.Secrets, ledger ports.UsageLedger) []docrouter.Module {
	return []docrouter.Module{mistralocr.Module(mistralocr.Options{
		Config: func() mistralocr.Config { return mistralocr.Config{} },
		Provider: func(id string) (ports.ProviderConfig, bool) {
			for _, p := range settings().Providers {
				if p.ID == id {
					return p, true
				}
			}
			return ports.ProviderConfig{}, false
		},
		Secrets: secrets,
		Ledger:  ledger,
	}), docling.Module(docling.Options{
		Config:  func() docling.Config { return docling.Config{} },
		Secrets: secrets,
	})}
}
