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

Between the policy and the approval, a handler that implements
`command.Preparer` completes its arguments (`email.send` fills in the only
enabled account), so the approval window shows what will really run; the
prepared arguments are revalidated against the schema. A forbidden tool is
never prepared. The preparation is read-only: settings and secrets, plus
at most one bounded lookup through a module's read port — a reply's
`email.send` reads the original's headers once, within
`email.ReplyLookupTimeout` (15 s), to write its threading
([ADR 0019](../adr/0019-reply-threading.md)). A tool may also restrict its
approvals to "once" (`Spec.OnceOnly`): no "for this session" grant ever
covers it ([ADR 0014](../adr/0014-tool-preparation.md)).

The preparation may also return details the window shows beside the
arguments (`Prepared.Details`, carried by `ApprovalRequest.Details`: the
sender address of an email draft, the original a reply answers); they are
neither run nor journaled. The user may edit the arguments before
approving: the edited ones are revalidated against the schema, and a tool
may declare top-level arguments the user cannot change (`Spec.Fixed`;
`email.send` fixes `account`, `inReplyTo` and `thread`) — an
approval that changes one is refused with `invalid_args` and nothing runs.
When the tool ran with arguments that differ in value from the proposal,
the Command marks the result `Edited` and the model is told, with the
arguments the tool ran with ([ADR 0016](../adr/0016-edited-arguments-reported-to-the-model.md)),
minus the fixed ones its call did not hold, which `Prepare` filled in
([ADR 0019](../adr/0019-reply-threading.md)).

The journal step records metadata only
([ADR 0018](../adr/0018-tool-warnings-in-the-journal.md)): `ArgsDigest` is
`sha256:` and the hex SHA-256 of the executed arguments in canonical JSON,
never their content, and a successful call keeps the warning codes its
handler returned (`command.Output.Warnings`, `<module>.<code>`; anything
else becomes `command.invalid_warning`). The core does not add the warnings
to the model's text: the handler's own result tells it.

The email module reads through `email.Mailbox` (`List`, `Search`, `Get`,
and `Headers`, what a reply needs of its original: sender, subject, date
and ids, never the body), which never changes the server, sends through
`email.Sender`, and saves the copy of what it sent
through `email.SentFolder`, the only port that writes to a mailbox
([ADR 0017](../adr/0017-sent-copy.md)). Every outgoing message is
rendered once by `email/compose` (`compose.Render`: the message as sent,
its copy with the `Bcc` header, and its `Message-ID`), shared by the
sending adapters; `email.Receipt.Copy` is that copy. SMTP submits the
message without `Bcc`, its recipients in the envelope; the Gmail and the
Outlook adapters submit the copy, because their API takes the recipients
from the headers and removes `Bcc` before delivery. `email.send` saves it
after a successful send, within `min(20 s, tool deadline − 2 s)`, unless
the account's `smtp.savesSentCopy` says the server keeps its own; a failed
copy keeps the call a success, tells the model `sentCopy: failed` with the
reason, and journals `email.sent_copy_failed`.

An account kind maps to its adapters in `email.Deps`, by kind:
`imap_smtp` reads with the IMAP adapter and sends with the SMTP one;
`gmail` does both through the Gmail REST API (`email/gmail`), with no copy
saved, since Gmail files what it sends. A Gmail account carries
`email.Account.OAuth` (its client ID and the keychain references of its
client secret and refresh token): `email/oauth` signs it in in the system
browser (loopback redirect, PKCE) and hands out its access tokens, cached
in memory by `cmd/assistant`'s one `oauth.Cache`, renewed with the refresh
token read from the keychain on every call, a replaced one written back
([ADR 0020](../adr/0020-oauth-sign-in-for-mail-providers.md)).
`outlook` does both through Microsoft Graph v1.0 (`email/outlook`), with no
copy saved either, since Exchange files what it sends in Sent Items: a
public client of the user's own Microsoft Entra app (a client ID and a
tenant, `common` by default, no client secret), signed in by the same
`email/oauth` on the Microsoft identity platform (`oauth.Microsoft`,
loopback redirect to `localhost`), which rotates the refresh token on
every renewal. Every Graph request asks for immutable ids; a message is
read as HTML, its text derived with `email.HTMLText`; a reply is given to
`sendMail` as MIME, the only form that keeps `In-Reply-To` and
`References`. Graph gives the 100 matches of a text search it ranks
first by relevance, sorted newest first by the adapter, and cannot search
by read state: an unread-only search keeps the unread messages among the
100 most recent matches. The adapter says whenever Graph gave all 100
through `email.LimitedSearch`;
`email.search` then lists the account in its result's `limits`
(`[{account, searchedRecent}]`).
`apple_mail` does both through Apple Mail (`email/mailapp`,
[ADR 0022](../adr/0022-mail-app-automation.md)), with no copy saved: Mail
files what it sends. An account carries `email.Account.App`, the id Mail
gives the account, and no secret. The adapter reaches the app through a
`mailapp.Bridge` that runs a closed set of scripts embedded in the binary,
given their arguments as one JSON document, never as script text:
`mailapp.OSAScript` runs the JXA scripts with `/usr/bin/osascript`, the
JSON as one argument of the command line. A kind is the set of its
scripts on one JSON contract and the form of its message ids.
`outlook_classic` does the same through classic Outlook on Windows, its
COM object model driven by PowerShell scripts (`scripts/outlook/*.ps1`):
`mailapp.PowerShell` runs `powershell.exe -NoProfile -NonInteractive
-ExecutionPolicy Bypass -File <private copy>` from the Windows directory
the system gives (never `PATH`), without a console window, the JSON on its
standard input. The account is stored by the StoreID of its delivery
store (hexadecimal, up to 4096 digits: that of a data file holds its
path), a message id is its EntryID (`{e}`), a search restricts the inbox
with a DASL filter whose values are quoted literals, a reply goes through
`MailItem.Reply()` to the original found by `PR_INTERNET_MESSAGE_ID`.
`mailapp.Detect` tells which kinds are available on this computer, from
the OS and where the app is installed (Mail.app), or its COM class
registered (`HKCR\Outlook.Application\CLSID`, read with
`golang.org/x/sys/windows/registry` in the package's only Windows file),
without asking the app; `cmd/assistant`
gives it to `email.Deps.Available`, the settings offer only the kinds
available for a new account (`AccountKindView.Available`), and an account
of a kind not available fails with `email.app_unavailable`. A search scans
the 500 most recent messages of the mailbox and says so through
`email.LimitedSearch` when the mailbox holds more; a reply goes through the
app's own reply to the original found by its Message-ID; a permission
refused by macOS or in Outlook's programmatic-access warning, the app gone
and the account removed from the app have their own codes (`email.automation_denied`, `email.app_unavailable`,
`email.app_account_missing`).

The security core governs the tool calls the model initiates. A module's
panel is the user's own act: it reads through the module's use case
(`email.Inbox` for the Emails panel, bound as `wails.EmailService`), outside
the security core — no policy, no journal, no contamination of a
conversation. The email HTML it shows is rendered sandboxed
([ADR 0015](../adr/0015-untrusted-email-html.md)).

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
- The email errors are mapped by `email.ErrorCode(account, err)`, shared by
  every email service; in the inbox, each failing account is reported by its
  payload beside the others' messages.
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
| unsupported interface language | `settings.unsupported_language` | `language` |
| settings rejected on save (`yamlconfig.InvalidError`) | `settings.invalid` | |
| malformed month (costs screen) | `costs.invalid_month` | `month` |
| no enabled email account (`email.ErrNoAccount`) | `email.no_account` | |
| email account not configured (`email.ErrUnknownAccount`) | `email.unknown_account` | `account` |
| mail server unreachable (`email.ErrUnreachable`) | `email.unreachable` | `account` |
| mail server refused the credentials (`email.ErrAuthFailed`) | `email.auth_failed` | `account` |
| secure connection to the mail server failed (`email.ErrTLS`) | `email.tls` | `account` |
| message gone from the server (`email.ErrMessageNotFound`) | `email.message_not_found` | |
| malformed message id or reference (`email.ErrInvalidMessageID`, `email.ErrInvalidRef`) | `email.invalid_message_id` | |
| account name outside lowercase letters, digits and `_` | `settings.account_id_invalid` | `id` |
| account name longer than 32 characters | `settings.account_id_too_long` | `id`, `max` |
| account name already taken | `settings.account_exists` | `id` |
| account edited but not configured | `settings.unknown_account` | `module`, `id` |
| account kind not declared by the module | `settings.unknown_account_kind` | `kind` |
| module whose accounts have no connection test | `settings.account_test_unsupported` | `module` |
| account of a connectable kind saved without a sign-in of its own | `settings.sign_in_required` | `id` |
| sign-in refused, or without the reading of the mail (`email.ErrSignInDenied`) | `email.sign_in_denied` | `account` |
| sign-in not completed in 5 minutes (`email.ErrSignInTimeout`) | `email.sign_in_timeout` | `account` |
| account not granted sending (`email.ErrSendNotGranted`) | `email.send_not_granted` | `account` |
| system keychain refused to store or delete a secret | `settings.keychain_unavailable` | |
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
  `module/<id>/<pointer>`, the `/` of a nested pointer written `.`
  (`/smtp/password` → `module/<id>/smtp.password`), and never written to
  `config.yaml`.
- A module may declare account kinds
  ([ADR 0012](../adr/0012-module-accounts.md)): each account of
  `modules.<id>.accounts.<accountId>` is validated against the schema of its
  kind, and its secret field, a top-level property named with lowercase letters and
  digits, lives under `module/<id>/accounts/<accountId>/<field>`. An invalid
  account disables only itself.
- `wails.SettingsService` adds, edits and removes accounts for any module
  with account kinds (`AddAccount`, `UpdateAccount`, `DeleteAccount`).
  Saving validates the account against its kind (`module.ValidateAccount`),
  writes the typed secrets to the keychain first, then the account, secrets
  removed, to `config.yaml`: a keychain that refuses leaves the file as it
  was. An empty secret keeps the stored one. Removing deletes the secrets of
  every kind first, then the account. `AddAccount` gives the account its
  stamp ([ADR 0012](../adr/0012-module-accounts.md)); it is kept on update.
- The connection test (`TestAccount`) checks the account as typed, before
  it is saved. The module's `module.AccountTester` comes from the catalogue
  (`ModuleCatalog.Tester`, nil for a module without one); it sees the typed
  secrets through an in-memory overlay of the keychain that never writes.
  It is the user's own act, not a tool call: neither approved nor
  journaled. The email module's tester checks the reading (IMAP: login,
  `EXAMINE INBOX`) and the sending side (SMTP: `AUTH`, never `MAIL`) in
  parallel, each within `email.CheckTimeout` (20 s).
- An account kind may have a connect step
  ([ADR 0021](../adr/0021-account-connection-in-settings.md)): its
  `module.Manifest.AccountUISchemas` gives its identity field the widget
  `connect` and its token fields the widget `hidden`
  (`module.AccountConnectFields`). `ConnectAccount` validates the form as
  typed, those fields aside, and calls the module's
  `module.AccountConnector` (`ConnectorCatalog.Connector`) with the typed
  secrets; the identities it reports (address, fields filled in, secrets)
  are kept in memory under the module, the account and the kind, replaced
  by a new sign-in, dropped on Save, on `DiscardConnection` and after 10
  minutes; their secrets never reach the interface. Saving a connectable
  kind requires its configuration, secrets removed, to be a pending
  identity's, whose secrets are then saved as typed, or an existing account
  unchanged with its token stored; anything else is
  `settings.sign_in_required` and nothing is written. The connection test
  sees the pending secrets. On the frontend, `SchemaForm` takes the
  feature's extra `widgets`; the settings' `ConnectWidget` shows the
  address read-only, the sign-in button and its error, and Save stays
  disabled until signed in. The sign-in is the user's own act in the
  settings, outside the security core like the connection test; the tool
  calls on the account still go through it.
- A change of the settings reaches the module at once: the email use cases
  reread the settings on every call, and `cmd/assistant` registers a
  module's tools when it is switched on and unregisters them
  (`registry.UnregisterPrefix`) when it is switched off.
- Built-in module labels are locale keys `modules.<id>.fields.<field>`;
  the fields of an account kind use `modules.<id>.kinds.<kind>.fields.<field>`
  and its name `modules.<id>.kinds.<kind>.label`. The help shown under a
  field, when it exists, is `<prefix>.help.<field>` beside its label
  (`modules.email.kinds.imap_smtp.fields.help.savesSentCopy`). Plugin labels
  are shown as their manifest gives them.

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
