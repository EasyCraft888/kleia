# Kleia

Assistant de bureau jouant le rôle d'assistante de direction : notes, tâches,
emails, fichiers, recherche web et interfaces générées à la volée. Kleia se
connecte à plusieurs modèles (Claude, OpenAI, OpenRouter, LM Studio et Ollama en local) et
exécute les outils localement.

- Backend : Go, architecture hexagonale (ports et adaptateurs).
- Interface : Wails v3, React et TypeScript strict.

## Prérequis

- Go 1.26 ou plus récent
- [Task](https://taskfile.dev) (`brew install go-task`)
- [golangci-lint](https://golangci-lint.run) v2 (`brew install golangci-lint`)
- CLI Wails v3 : `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`
- Node.js 24 et pnpm 10
- Linux : `libgtk-4-dev` et `libwebkitgtk-6.0-dev` (voir `wails3 doctor`)

## Tâches

```sh
task --list   # liste des tâches
task dev      # lance l'application avec rechargement à chaud
task build    # compile dans bin/
task test     # tests (unitaires et scénarios Gherkin)
task test:acceptance  # scénarios Gherkin Go seuls (features/)
task lint     # analyse statique
task check    # lint + tests + build, comme la CI
```

## Intégration continue

`.github/workflows/ci.yml` lance `task lint`, `task test` et `task build` sur
Linux, macOS et Windows pour chaque pull request. Le statut `ci-ok` agrège les
trois systèmes : `.github/setup-branch-protection.sh <propriétaire/dépôt>` le
rend obligatoire sur `main`, si bien qu'une PR en échec ne peut pas être
fusionnée.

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
| `landing` | static product landing page, no build step (open `landing/index.html`) |
| `docs` | site VitePress : guide, spécifications, design brief et ADR (`docs/adr`) |

Règle centrale : le domaine n'importe que les ports, jamais les adaptateurs.
Elle est vérifiée par depguard (`.golangci.yml`) : `internal/domain` ne peut
importer ni adaptateurs, ni modules, ni plugins, ni Wails ; `internal/ports`,
`internal/command` et `internal/registry` n'importent aucune implémentation.

### Frontend

`frontend/src` est organisé par features : `app/` (shell et composition),
`features/<nom>/` (`components/`, `hooks/`, `api/`, `model/`, `index.ts`),
`shared/` (`ui/`, `lib/`, `types/`) et `bindings/` (généré par Wails).
La règle ESLint `kleia/feature-boundaries` (`frontend/eslint-rules`) fait
échouer le lint sur :

- un import entre deux features ;
- un import profond dans une feature au lieu de son `index.ts` ;
- un import de `features` ou `app` depuis `shared` ;
- un accès aux bindings ou au runtime Wails hors d'un dossier `api/`.

La conception détaillée est dans
[docs/conception/specifications.md](docs/conception/specifications.md).

## Documentation

`docs/` est un site [VitePress](https://vitepress.dev) : `task docs:dev` le
sert en local, `task docs:build` le construit (et échoue sur un lien mort).
