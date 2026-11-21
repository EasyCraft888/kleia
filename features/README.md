# Scénarios d'acceptation

Scénarios Gherkin, en français (`# language: fr`), qui décrivent les critères
d'acceptation des tickets. Ils sont joués par `internal/acceptance` avec
godog : voir l'[ADR 0007](../docs/adr/0007-strategie-de-tests.md) et le
[guide de contribution](../docs/guide/contribuer.md#ecrire-des-tests).

| Dossier | Domaine |
| --- | --- |
| `securite/` | Command, validation des arguments, politique, contamination, registre |
| `agent/` | boucle de l'agent, flux d'événements, résumé |
| `fournisseurs/` | adaptateurs LLM, rejoués depuis `testdata/` |
| `config/` | configuration, secrets, zones interdites |
| `persistance/` | conversations, recherche, journal, consommation (SQLite) |

Chaque scénario porte le tag du ticket qu'il vérifie (`@E2-5`). Tags exclus
par défaut : `@wip`, `@coffre-systeme`, `@reseau`.
