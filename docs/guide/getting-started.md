# Démarrage

## Prérequis

- Go 1.26 ou plus récent
- [Task](https://taskfile.dev) (`brew install go-task`)
- [golangci-lint](https://golangci-lint.run) v2 (`brew install golangci-lint`)
- CLI Wails v3 : `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`
- Node.js 24 et pnpm 10
- Linux : `libgtk-4-dev` et `libwebkitgtk-6.0-dev` (voir `wails3 doctor`)

## Tâches

Toutes les commandes passent par Task, depuis la racine du dépôt.

```sh
task --list   # liste des tâches
task dev      # lance l'application avec rechargement à chaud
task build    # compile dans bin/
task test     # tests Go (avec -race) et tests du frontend
task lint     # golangci-lint, tsc et ESLint
task check    # lint + tests + build, comme la CI
```

### Réponses LLM enregistrées

Les tests des fournisseurs rejouent des réponses enregistrées dans `testdata/`.
Pour les réenregistrer contre les vraies API (requêtes facturées) :

```sh
ANTHROPIC_API_KEY=… OPENROUTER_API_KEY=… task record:llm
```

## Documentation

Ce site est construit avec [VitePress](https://vitepress.dev) à partir du
dossier `docs/`.

```sh
task docs:dev      # serveur local avec rechargement à chaud
task docs:build    # site statique dans docs/.vitepress/dist
task docs:preview  # sert le site construit
```

Le build échoue sur un lien mort : un lien cassé entre deux pages est détecté
par la CI, comme une erreur de lint.
