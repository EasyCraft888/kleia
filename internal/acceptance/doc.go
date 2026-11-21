// Package acceptance lance les scénarios d'acceptation Gherkin de features/
// avec godog (voir l'ADR 0007). Les étapes, dans les fichiers _test.go, pilotent
// le cœur par les ports et réutilisent les doublures des packages de test
// (commandtest, llmtest…).
//
//	go test ./internal/acceptance/                       # tous les scénarios
//	go test ./internal/acceptance/ -godog.tags=@E2-5     # un ticket
//	go test ./internal/acceptance/ -v                    # sortie détaillée
package acceptance
