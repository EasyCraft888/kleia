# Kleia

Assistant de bureau jouant le rôle d'assistante de direction : notes, tâches,
emails, fichiers, recherche web et interfaces générées à la volée. Kleia se
connecte à plusieurs modèles (Claude, OpenRouter, LM Studio en local) et
exécute les outils localement.

- Backend : Go, architecture hexagonale (ports et adaptateurs).
- Interface : Wails v3, React et TypeScript strict.

## Prérequis

- Go 1.26 ou plus récent
- [Task](https://taskfile.dev) (`brew install go-task`)

## Tâches

```sh
task --list   # liste des tâches
task build    # compile dans bin/
task test     # tests
task lint     # analyse statique
task check    # lint + tests + build, comme la CI
```

## Organisation

| Dossier | Rôle |
| --- | --- |
| `cmd/assistant` | racine de composition, seul endroit qui assemble les pièces |
| `internal/domain` | boucle de l'agent, conversations, politique, résumés |
| `internal/command`, `internal/registry` | noyau de sécurité : Command et registre des outils |
| `internal/ports` | interfaces des ports |
| `internal/adapters` | Wails, SQLite, keyring, YAML, Wasm, MCP… |
| `internal/modules` | modules (tâches, notes, fichiers, emails…) et fournisseurs LLM |
| `internal/plugins` | catalogue, installation, signature, cycle de vie |
| `pkg/sdk`, `sdk-ts` | SDK publics des auteurs de plugins |
| `frontend` | interface React |
| `docs` | spécifications, design brief, backlog et ADR (`docs/adr`) |

Règle centrale : le domaine n'importe que les ports, jamais les adaptateurs.

La conception détaillée est dans
[docs/Assistant de bureau – Spécifications fonctionnelles.md](docs/Assistant%20de%20bureau%20–%20Spécifications%20fonctionnelles.md).
