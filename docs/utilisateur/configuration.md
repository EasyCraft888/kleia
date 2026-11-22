# Configuration

Les réglages de Kleia sont dans un fichier `config.yaml`, dans le dossier de
configuration de votre système :

| Système | Dossier |
| --- | --- |
| macOS | `~/Library/Application Support/Kleia` |
| Windows | `%AppData%\Kleia` |
| Linux | `~/.config/Kleia` |

Kleia détecte les modifications du fichier pendant qu'elle tourne. Si le
fichier est invalide, elle démarre en **mode sûr** : aucun fournisseur, aucun
dossier autorisé, les règles de validation prudentes par défaut, et un message
indique l'erreur.

## Fournisseurs de modèles

```yaml
default_model: claude-opus-5-5
providers:
  - id: anthropic
    kind: anthropic
    api_key: provider/anthropic
    models: [claude-opus-5-5]
  - id: openai
    kind: openai
    base_url: https://api.openai.com/v1
    api_key: provider/openai
    models: [gpt-4o]
  - id: lmstudio
    kind: openai
    base_url: http://localhost:1234/v1
  - id: ollama
    kind: openai
    base_url: http://localhost:11434/v1
    local: true
```

- `kind: anthropic` pour Claude, `kind: openai` pour OpenAI, OpenRouter,
  LM Studio et Ollama (avec `base_url`).
- `api_key` n'est **pas** la clé : c'est une référence vers le coffre-fort de
  votre système (Trousseau sur macOS, Gestionnaire d'identifiants sur Windows,
  Secret Service sur Linux). Kleia refuse une clé écrite en clair.
- À défaut, la clé peut venir d'une variable d'environnement dérivée de la
  référence : `provider/anthropic` devient `KLEIA_SECRET_PROVIDER_ANTHROPIC`.

### Images and PDF documents a model reads

Kleia knows which models read images and PDF documents themselves: Claude
models do, and LM Studio, Ollama and OpenRouter tell Kleia for each of their
models. Some servers say nothing (the OpenAI API, for one): Kleia then
assumes the model reads neither. Declare what the models of such a provider
read with `native_attachments`:

```yaml
  - id: openai
    kind: openai
    base_url: https://api.openai.com/v1
    api_key: provider/openai
    models: [gpt-4o]
    native_attachments: [image, pdf]   # or [] for none
```

The setting applies to every model of the provider and replaces what the
server reports. An image sent to a model that cannot read images is refused,
and nothing is sent. If you switch a conversation that holds images to such a
model, Kleia tells you once: the model then gets the names of the earlier
images, not the images themselves.

## Règles de validation

```yaml
permissions:
  - pattern: "files.*"
    level: auto
  - pattern: files.delete
    level: confirm
```

`level` vaut `auto`, `confirm` ou `forbidden`. Voir
[Valider les actions](validation.md).

## Dossiers autorisés

```yaml
allowed_folders: [~/Documents]
```

Kleia ne lit et n'écrit que dans ces dossiers. Certaines zones sensibles du
système restent interdites quoi que dise le fichier.

The assistant can search these folders, by file name or by content, read
text files in them, create files, move or rename files and folders, and
delete files and empty folders. A change of the allowed folders applies at
once, even in a conversation already open. A path outside them, or in
Kleia's own folders (configuration, data, plugins, journal), is refused, also
through `..`, `~` or a shortcut (symbolic link) pointing elsewhere; the
assistant is told why. It cannot change, move or delete a folder that
contains Kleia's own folders, nor an allowed folder itself. With no allowed
folder, it cannot read or change any file.

The assistant never replaces an existing file unless it explicitly asks to
overwrite it, and a move never replaces anything. A file is either fully
written or left as it was. A deletion is permanent (the files do not go to
the trash), and a folder that is not empty is not deleted.

By default, creating and moving files run without asking you, and deleting
waits for your approval in the [validation dialog](validation.md#the-validation-dialog),
which lists every file and folder that would disappear. A
[rule](#regles-de-validation) of yours changes this: a rule on `files.delete`,
or on `files.*`, replaces the default (with `files.*` set to `auto`, deleting
no longer asks). In a conversation with external content, every change asks
for your approval.

## Budget

```yaml
budget:
  monthly_limit: 20
  currency: EUR
```

Kleia compte les tokens de chaque échange avec un modèle, par conversation,
fournisseur et modèle. Le coût est calculé depuis la grille de prix
ci-dessous. Une notification vous alerte la première fois que le budget du mois
est dépassé ; elle ne contient que les montants.

## Prix des modèles

Les tarifs changent : la grille est à vous de la tenir à jour. Les prix sont
exprimés dans la devise du budget, **par million de tokens**.

```yaml
pricing:
  - {provider: anthropic, model: "claude-opus-*", input: 5, output: 25}
  - {provider: anthropic, model: "claude-*", input: 3, output: 15}
  - {provider: "*", model: "*", input: 1, output: 2}
```

- `model` est un nom exact, un début de nom suivi de `*`, ou `*` ; la règle la
  plus précise l'emporte.
- Un modèle absent de la grille est compté, mais son coût est signalé comme
  inconnu.
- Les modèles locaux ne coûtent rien : un fournisseur joint par `localhost`
  l'est automatiquement ; pour un serveur de votre réseau, ajoutez
  `local: true` au fournisseur. Leurs tokens restent comptés.

## The settings screen

**Settings**, at the bottom of the sidebar, opens the settings in the centre
of the window. It is the only place, besides this file, where the
permissions change; every change is saved to the file and applies at once.

- **General**: the interface language (system, English, French).
- **Providers and models**: the default model, and one card per provider
  (Anthropic, OpenAI, OpenRouter, LM Studio, Ollama). An API key is saved to the
  system keychain; only its end is shown afterwards (`sk-ant-••••7f3a`). The
  address starts from the provider's usual one (`http://localhost:11434/v1`
  for Ollama); change it when the server is elsewhere. List the models you
  want to use, one per line.
- **Permissions**: for each tool or pattern, Automatic, Ask or Forbidden.
  The most specific rule wins; in a conversation with external content,
  everything asks for validation whatever the rule.
- **Allowed folders**, **Notifications**, **Budget**: the same settings as
  in the file below.
- **MCP servers**: the MCP servers that give the assistant more tools,
  their status and their tools; see [MCP servers](mcp.md).
- **Modules and plugins**: one page per module or plugin, generated from
  what the module declares: a row per setting with its type ("number ·
  days", "secret · keychain"…). Mistakes are shown under the field as you
  type, and again if the save is refused. A secret is saved to the system
  keychain, never to the file; **Replace** changes it. The **Memory** page
  also lists the memories Kleia saved, to delete them (see [Memory](memory.md)).

## Interface language

Kleia is available in English and French. It follows the language of your
system; to choose another one, set it in the file:

```yaml
language: fr   # or en; remove the line to follow the system
```

## Attachment limits

The files you attach to a message are copied into Kleia's data folder, so the
conversation keeps them even if you move or change the original. These
limits apply, each with a default:

```yaml
attachments:
  max_file_mb: 32      # size of one file, in MB (default 32)
  max_files: 10        # files per message (default 10)
  max_message_mb: 64   # all the files of one message together, in MB (default 64)
  max_text_kb: 200     # text of one file sent to the model, in KB (default 200)
  paste_text_chars: 5000  # a longer pasted text is attached as a file (default 5000)
  max_pdf_pages: 500   # pages of one PDF (default 500)
  max_sheet_rows: 1000 # rows of one spreadsheet sheet sent to the model (default 1000)
```

A MB here is 1,048,576 bytes (1024 × 1024), and Kleia shows the limits in
the same unit. Leave a line out to keep its default. A file or a message over a limit is
refused, and Kleia tells you which limit it went over. The text limit
(`max_text_kb`, a KB being 1,024 bytes) is the most text of one file
Kleia sends the model, counted once the file is read as text; it is lowered
for a model that cannot read that much at once (half of what it reads in
one request). A text file over it is not refused: you choose to send it
truncated or summarized, or to remove it (see
[Writing to the assistant](interface.md#writing-to-the-assistant)). A text you paste into the field that is longer than
`paste_text_chars` characters is attached as a text file instead of filling
the field (see
[Writing to the assistant](interface.md#writing-to-the-assistant)). A PDF of
more pages than `max_pdf_pages` is refused when you attach it; the text
limit applies to the text Kleia extracts from a PDF for a model that does
not read PDFs itself, and to the text of an office document. A sheet of a
spreadsheet with more rows than `max_sheet_rows` is not refused: the model
reads its header row and its first rows, and is told the rest is missing;
the chip and the card of the file say which sheets were cut. A sheet too
large for Kleia to read at all, over about half a million cells (for
example 40,000 rows of 15 columns), is refused when you attach it, whatever
`max_sheet_rows` says: export the part you need to a smaller file. Kleia recognises a
file by its content, not by its name: renaming a file does not change how it
is read. Deleting a conversation deletes the copies of its files that no
other conversation uses.
