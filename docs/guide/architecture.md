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
    ports["internal/ports<br/>LLM · Approver · ConversationStore<br/>Journal · Secrets · Config · Notifier<br/>Questioner · Usage · WebSearch · Memory<br/>ToolRunHistory"]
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

## Error codes at the Wails boundary

The backend never sends human text to the interface. Every error that
crosses the Wails boundary is a stable code of the catalogue
`internal/errcode` with string parameters; the frontend maps it to the locale
key `errors.<code>` (`frontend/src/shared/errors`).

- A bound method returns its errors through `fail(err)`, and
  `Options.MarshalError` sends `{ "code": …, "params": { … } }` as the cause
  of the rejected call: the message itself is the code, never the Go text.
- Events carry the same payload (`AgentEvent.error`).
- `wails.Classify` gives known domain errors their code; any other error
  becomes `internal` and is logged on the Go side.
- The catalogue is exported to TypeScript as the `Code` enum of the
  generated bindings. `TestCatalogueIsTranslated` fails when a code has no
  `en` or `fr` translation; an unknown code shows a generic message with the
  code and is logged.

| Error reaching the interface | Code | Parameters |
| --- | --- | --- |
| user cancellation (`context.Canceled`) | `cancelled` | |
| agent turn limit (`agent.TurnLimitError`) | `agent.turn_limit` | `max` |
| model provider failure (`agent.ErrModel`) | `model.failed` | |
| unknown conversation (`ports.ErrConversationNotFound`) | `conversation.not_found` | `id` |
| unknown memory (`ports.ErrMemoryNotFound`) | `memory.not_found` | `id` |
| unsupported interface language | `settings.unsupported_language` | `language` |
| settings rejected on save (`yamlconfig.InvalidError`) | `settings.invalid` | |
| malformed month (costs screen) | `costs.invalid_month` | `month` |
| anything else | `internal` | |

A new code is added to `internal/errcode`, to `Catalogue()` and to both
locale files.

Notifications follow the same rule: `ports.Notification` carries a code
(`ports.NotificationCodes()`) and parameters, translated by the frontend
under `notifications.code.<code>`. The native notification is written by the
frontend in the user's language and handed to `NotificationCenter.ShowNative`.

## Generated forms

Module and plugin settings, and the arguments of a tool without a dedicated
view, are forms generated from JSON Schema
([ADR 0009](../adr/0009-generated-forms-json-schema.md)).

- `internal/schemaform` checks the supported subset (refused at module load
  and tool registration with `form.unsupported_schema`), compiles the schema
  (Draft 2020-12, formats asserted) and turns validation errors into
  per-field errors `{ instancePath, keyword, params }`, carried by an error
  code (`command.invalid_arguments`, `settings.invalid_config`).
- The frontend renders them with `SchemaForm` (`shared/ui/form`): RJSF with
  ajv (`Ajv2020`), the `@rjsf/shadcn` theme with our `shared/ui` widgets.
  ajv and backend errors share the locale keys `form.error.<keyword>`.
- A secret field (`"format": "password"`) is saved to the keychain under
  `module/<id>/<field>` and never written to `config.yaml`.
- Built-in module labels are locale keys `modules.<id>.fields.<field>`;
  plugin labels are shown as their manifest gives them.
- Built-in modules are listed by `internal/modules/builtin`: enabling or
  disabling one in the settings registers or unregisters its tools at once
  (`Catalog.Apply`), from the next message, without a restart.

## Tool result views

A tool may return structured data for its view besides the text the model
reads ([ADR 0011](../adr/0011-structured-tool-results.md)).

- The handler fills `command.Output.Data`; the agent copies it into
  `agent.ToolCallFinished.Data` and `ports.ToolResultPart.Data`, on success
  only.
- The interface receives it as `data` on `ToolCallEvent` (live) and on
  `ChatToolCall` (reopened conversation); SQLite keeps it in the parts JSON
  under the `raw` key. Older rows have none.
- It never reaches a model: providers and the summary read
  `ToolResultPart.Content` only. The journal never records it.
- The frontend chooses a view by tool name in `app/toolResults.tsx`, which
  passes it to `ChatView` as `renderToolResult`. Each view lives in its
  feature (`features/websearch` for `websearch.search`), validates the data
  first, and returns nothing when it does not understand it: the tool block
  then shows the text.
- The data is untrusted when the tool's output is: views render plain text,
  and only `http`/`https` links are clickable, opened in the system browser
  through the feature's `api/`.

| Tool | Data | View |
| --- | --- | --- |
| `websearch.search` | `{"results":[{"title","url","snippet"}]}` | `WebSearchResults` (`features/websearch`) |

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
