# Architecture

Kleia est une application de bureau Wails v3 : un backend Go et une interface
React en TypeScript strict, servie dans le WebView natif du système.

Cette page donne la vue d'ensemble. Le détail est dans les
[spécifications fonctionnelles](../conception/specifications.md) et les
raisons de chaque choix dans les [ADR](../adr/README.md).

## Backend hexagonal

Le domaine (boucle de l'agent, conversations, politique de validation,
résumés) ne connaît que les ports. Les adaptateurs et les modules implémentent
ces ports ; seul `cmd/assistant` les assemble.

```mermaid
flowchart LR
  subgraph racine["cmd/assistant (composition)"]
  end

  subgraph coeur["Cœur"]
    domain["internal/domain<br/>agent · conversation · policy · summary"]
    ports["internal/ports<br/>LLM · Approver · ConversationStore<br/>Journal · Secrets · Config · Notifier"]
    noyau["internal/command · internal/registry<br/>noyau de sécurité"]
  end

  subgraph impl["Implémentations"]
    adapters["internal/adapters<br/>wails · sqlite · keyring · yamlconfig<br/>wasmhost · nativehost · mcpclient"]
    modules["internal/modules<br/>todo · notes · files · email · websearch · memory<br/>providers (anthropic, openai)"]
    plugins["internal/plugins<br/>catalog · installer · signing · lifecycle"]
  end

  domain --> ports
  noyau --> ports
  adapters -. implémentent .-> ports
  modules -. implémentent .-> ports
  racine --> domain
  racine --> adapters
  racine --> modules
  racine --> plugins
```

Ces frontières sont imposées par depguard dans `.golangci.yml` :

| Paquets | Ne peuvent pas importer |
| --- | --- |
| `internal/domain` | adaptateurs, modules, plugins, Wails |
| `internal/ports`, `internal/command`, `internal/registry`, `internal/fsguard`, `internal/appdirs` | adaptateurs, modules, plugins, Wails |

Un import interdit fait échouer `task lint`, donc la CI.

## Outils locaux, modèle distant

Le modèle n'exécute rien : il reçoit la liste des outils et répond par une
demande d'appel. Chaque demande traverse le noyau de sécurité avant d'être
exécutée localement.

```mermaid
sequenceDiagram
  participant U as Utilisateur
  participant A as Boucle de l'agent
  participant L as Port LLM
  participant P as Politique
  participant C as Command
  U->>A: message
  loop jusqu'à une réponse texte ou la limite de tours
    A->>L: historique + outils disponibles
    L-->>A: demande d'appel d'outil
    A->>P: automatique, à confirmer ou interdit ?
    P-->>A: décision (Approver si à confirmer)
    A->>C: exécution validée contre le schéma
    C-->>A: résultat (journalisé)
  end
  A-->>U: réponse
```

Voir [Boucle de l'agent](../conception/specifications.md#boucle-de-l-agent)
et l'[ADR 0005 – Modèle Command](../adr/0005-modele-command.md).

## Frontend par features

`frontend/src` est découpé en `app/` (shell et composition), `features/<nom>/`
et `shared/`. La règle ESLint `kleia/feature-boundaries`
(`frontend/eslint-rules`) fait échouer le lint sur :

- un import entre deux features ;
- un import profond dans une feature au lieu de son `index.ts` ;
- un import de `features` ou `app` depuis `shared` ;
- un accès aux bindings ou au runtime Wails hors d'un dossier `api/`.

## Organisation du dépôt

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
| `docs` | ce site : guide, conception et ADR |
