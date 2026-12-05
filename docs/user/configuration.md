# Configuration

Kleia's settings live in a `config.yaml` file, in your system's configuration
folder:

| System | Folder |
| --- | --- |
| macOS | `~/Library/Application Support/Kleia` |
| Windows | `%AppData%\Kleia` |
| Linux | `~/.config/Kleia` |

Kleia detects changes to the file while it runs. If the file is invalid, it
starts in **safe mode**: no provider, no allowed folder, the cautious default
validation rules, and a message shows the error.

A setting that a newer version of Kleia no longer uses is not an error: Kleia
ignores it, removes it from the file, and a notification names what it
removed.

## Model providers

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

- `kind: anthropic` for Claude, `kind: openai` for OpenAI, OpenRouter,
  LM Studio and Ollama (with `base_url`).
- `api_key` is **not** the key: it is a reference to your system's vault
  (Keychain on macOS, Credential Manager on Windows, Secret Service on
  Linux). Kleia refuses a key written in plain text.
- Failing that, the key can come from an environment variable derived from
  the reference: `provider/anthropic` becomes
  `KLEIA_SECRET_PROVIDER_ANTHROPIC`.
- `default_model` is `provider/model` (or a model name). Without it, a new
  conversation uses the first model listed under `models`, in the order of
  the providers; the default Claude model is used only when no provider lists
  a model and Anthropic has a key. A conversation whose model is no longer
  offered (provider removed, model unticked) continues with the default model.

### Connection test and key removal

The connection test asks the provider's server which models it offers: no
model is asked anything, so no token is spent. In **Settings › Providers
and models**, a provider's card shows the result of its last test and when
it ran; a failed test names its cause:

- the provider refused the key, or no key is saved;
- the server could not be reached (stopped, unknown host, no network), or
  sent nothing in time;
- the server answered but does not know its address (a wrong path, such as
  a missing `/v1`), or a model you ticked is not offered by the server:
  check the address, or untick the model;
- anything else, with the provider's own message in the application log.

Saving a key tests it: a notification confirms the save with the result of
the test. A refused key is saved all the same, so you can check it and
replace it.

**Remove**, next to a saved key, deletes it from the system keychain after a
confirmation. The provider keeps its ticked models; until you save a key
again, a conversation on it reports that the key is refused. A key that
comes from a `KLEIA_SECRET_…` environment variable is not in the keychain:
it cannot be removed here.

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

## Validation rules

```yaml
permissions:
  - pattern: "files.*"
    level: auto
  - pattern: files.delete
    level: confirm
```

`level` is `auto`, `confirm` or `forbidden`. See
[Validating actions](validation.md).

### Constraints

A rule can bound what its tool may touch at its level, with `constraints`:

```yaml
permissions:
  - pattern: "files.*"
    level: auto
    constraints:
      folders: ["~/Projects"]
  - pattern: email.send
    level: confirm
    constraints:
      accounts: [work]
      recipients: ["@example.org", "bob@friends.net"]
      outside: forbidden
```

- `folders`: for the files tools, and for the attachments of `email.send`,
  every path of the action must be one of these folders or lie inside one (`~/Projects-old` is not inside
  `~/Projects`). Folders are absolute; `~` is your home folder and is saved
  expanded. They narrow the [allowed folders](#allowed-folders), never
  replace them.
- `accounts`: for the email tools, the ids of the accounts they may use.
- `recipients`: for `email.send`, every recipient (to, cc, bcc) must be one
  of these addresses, or belong to a `@domain` given (not its subdomains).
  Case does not matter.
- `domains`: for `artifact.fetch`, the data a [page](artifacts.md#a-page-that-reads-data)
  reads: the site must be one of these domains or a subdomain of one
  (`example.com` covers `api.example.com`); an IP address covers only
  itself. A domain shared by many sites, such as `com`, `co.uk` or
  `github.io`, is refused; `user.github.io` is fine, and does not cover
  `other.github.io`. The viewer's "don’t ask again" adds a domain here.
- `outside`: what happens to an action outside the constraints: `confirm`
  (the default) asks you, `forbidden` refuses it. An action outside the
  constraints never runs without your approval: either you approve it, or
  you approved that tool "For this session" in the conversation, or trust it
  even in contaminated conversations within these bounds.

A constraint applies only to the tools it concerns: `recipients` on
`email.*` does not change `email.list`. A forbidden rule takes no
constraints. Invalid constraints (a relative folder, an empty list, an
`outside` of `auto`) are refused when the file is read or the settings are
saved.

Constraints bound the files and email tools, not the
[semantic search](semantic-search.md) (`knowledge.search`): it returns
passages of files and emails that are already indexed, wherever they come
from. To keep a conversation's search to some folders or accounts, choose a
search scope for it.

In **Settings › Permissions**, **Constraints** on a rule's row opens its
constraints: **Choose a folder…** opens the folder picker of your system,
**Email accounts** lists your configured accounts to tick, **Recipients**
takes an address (`name@example.com`) or a domain (`@example.com`),
**Domains** takes a domain (`example.com`), and
**Outside these constraints** chooses **Ask** or **Forbidden** (a rule at
**Ask** already asks, so it offers **Forbidden** only). Only the kinds the
rule's installed tools can be bounded by are offered (folders for `files.*`,
accounts, recipients and folders for `email.send`, domains for
`artifact.fetch`); a rule whose tools have
none, or a forbidden rule, has no **Constraints**. For a rule over several
kinds of tools, such as `*`, the editor warns that a tool is bounded only by
the kinds it has: a folder constraint does not bound `email.list`, an
account constraint does not bound the files tools. Removing
the last entry removes the constraints.

### Dedicated permissions of contaminated conversations

```yaml
contaminated_grants:
  - tool: files.write
  - tool: email.send
    constraints:
      recipients: ["@example.org"]
```

The tools that run without asking even in a conversation with
[external content](validation.md#in-a-conversation-with-external-content),
in every conversation. `tool` is an exact tool name, never a pattern, given
once. `constraints` (optional) bound the actions covered, with `folders`,
`accounts` and `recipients` as above, and no `outside`: outside them, the
action asks as usual. A forbidden tool stays forbidden, and a tool that asks
every time keeps asking. "Yes, always, even in contaminated conversations"
saved to your defaults adds an entry here.

## Contamination

```yaml
contamination:
  ignored_sources: [web_search, knowledge]
  exceptions: ["notion.*"]
  session_approval: false
```

What marks a conversation as containing [external content](external-content.md).
Without this section, every source marks it, no tool is an exception, and
its dialogs offer "Yes, always, even in contaminated conversations".

- `ignored_sources`: the sources that no longer mark a conversation, among
  `web_search`, `web_page`, `mcp`, `email`, `calendar`, `contacts`, `knowledge`,
  `downloaded_file`, `imported_skill` and `cli` (what a program installed
  on the computer prints, see [Programs on your computer](programs.md)).
- `exceptions`: tool names or patterns, as in the
  [validation rules](#validation-rules), whose results never mark it.
- `session_approval: false`: a conversation with external content offers
  "Yes, this time" only; the [dedicated permissions](#dedicated-permissions-of-contaminated-conversations)
  you set still apply.

## Allowed folders

```yaml
allowed_folders: [~/Documents]
```

Kleia reads and writes only in these folders. Some sensitive areas of the
system stay off limits whatever the file says.

The assistant can search these folders, by file name or by content, read
text files in them, create files, move or rename files and folders, delete
files and empty folders, and send files from them as email attachments
(see [Approving actions](validation.md)). A change of the allowed folders applies at
once, even in a conversation already open. A path outside them, or in
Kleia's own folders (configuration, data, journal), is refused, also
through `..`, `~` or a shortcut (symbolic link) pointing elsewhere; the
assistant is told why. It cannot change, move or delete a folder that
contains Kleia's own folders, nor an allowed folder itself. With no allowed
folder, it can only read and change the files of the
[artifacts folder](#artifacts-folder).

The assistant never replaces an existing file unless it explicitly asks to
overwrite it, and a move never replaces anything. A file is either fully
written or left as it was. A deletion is permanent (the files do not go to
the trash), and a folder that is not empty is not deleted.

By default, creating and moving files run without asking you, and deleting
waits for your approval in the [validation dialog](validation.md#the-validation-dialog),
which lists every file and folder that would disappear. A
[rule](#validation-rules) of yours changes this: a rule on `files.delete`,
or on `files.*`, replaces the default (with `files.*` set to `auto`, deleting
no longer asks). In a conversation with external content, every change asks
for your approval.

## Artifacts folder

```yaml
artifacts_folder: ~/Work/Made by Kleia
```

Where the [files the assistant makes](artifacts.md) land. Without this
line, it is `Kleia` in your Documents folder (on Linux, the documents folder
of `XDG_DOCUMENTS_DIR` when set), created the first time a file is made. It
is allowed like the [allowed folders](#allowed-folders), for reading and
writing, without being listed among them. Change it in
**Settings › Allowed folders**, with **Change…**.

## Presentation template

```yaml
presentation_template: ~/Work/Brand/Brand.potx
```

The template the [presentations](artifacts.md#presentations) the assistant
makes start from, unless you name another in the conversation: a `.pptx` or
`.potx` file of yours. Without this line, presentations use the plain
default of `python-pptx`. Choose it in **Settings › Allowed folders**, beside
the artifacts folder, with **Choose…** (a file dialog that shows only
`.pptx` and `.potx` files), and remove it with **Clear**.

The file must be inside one of your [allowed folders](#allowed-folders) or
the artifacts folder: the settings refuse one outside them, or a file that
is not a `.pptx` or `.potx`, and keep the template you had. The template is
read like any other file the assistant reads: one you downloaded makes the
conversation treated as having read
[external content](external-content.md).

If you later remove the allowed folder that holds it, the template stays in
the settings, with a message saying it is outside your allowed folders, but
the assistant no longer uses it: it falls back to the default of
`python-pptx` until you allow the folder again or choose another template.
If the file is deleted, the assistant is told it is missing and uses the
default too.

## Budget

```yaml
budget:
  monthly_limit: 20
  currency: EUR
```

Kleia counts the tokens of every exchange with a model, per conversation,
provider and model, and works out its cost (see [Model prices](#model-prices)).
A notification warns you the first time the month's budget is exceeded; it
contains only the amounts.

Without a budget, or without a `currency`, amounts are in US dollars (`USD`),
the currency providers bill and publish their prices in.

## Sub-agents

```yaml
subagents:
  max_parallel: 5
  agents:
    review: {enabled: false}
```

`max_parallel` is how many [sub-agents](sub-agents.md) work at the same
moment in a conversation, from 1 to 8; 3 when absent. A new number applies
from the assistant's next delegation. A number outside 1 to 8 makes the file
invalid, and Kleia starts in safe mode.

`agents` holds the switches of the agents ([standard](sub-agents.md#turning-an-agent-off)
or [yours](sub-agents.md#your-own-agents)) you turned off: an agent absent from it is on. Kleia writes only the agents
you turned off, and leaves the section out when nothing differs from the
defaults. A name there that is not an agent of the catalog is kept as it is
and changes nothing; a name that is not a valid agent name (lowercase
letters, digits and dashes, at most 32 characters) makes the file invalid.
Renaming [one of your agents](sub-agents.md#your-own-agents) moves its
switch; deleting it removes its switch.

### Your agents' files

Your own agents are not in `config.yaml`: each one is a file,
`agents/<name>.md` in the same configuration folder (for example
`~/Library/Application Support/Kleia/agents/weekly-digest.md` on macOS),
readable by you alone. The file is in the format of a standard agent: a
front matter, then the instructions.

```markdown
---
name: weekly-digest
description: Writes the weekly digest of your notes.
tools: [notes.read, web.search]
model: openai/gpt-4o   # optional: the conversation's model when absent
---
You are the digest agent. List what changed in the notes this week.
```

The name in the file must be the file's name. A change made with a text
editor counts from your next message; a file Kleia cannot read is listed in
**Settings › Sub-agents** with its reason, never offered to the assistant.

## Model prices

Kleia takes the cost of each model call from the first source that has it:

1. **A local model** costs nothing: a provider reached through `localhost`
   is one automatically; for a server on your network, add `local: true` to
   the provider. Its tokens are still counted.
2. **The amount the provider reports**: OpenRouter sends what it charged
   with each answer, whatever the model. With a key of your own (BYOK), the
   upstream provider's bill is added to OpenRouter's fee.
3. **Your price grid**, `pricing` below.
4. **The built-in list prices** of Anthropic's and OpenAI's own APIs (taken
   from their pricing pages on 24 November 2026), when the provider is
   reached at its public address (`api.anthropic.com`, `api.openai.com`).
   A model is matched by its exact name or a dated snapshot of it
   (`claude-sonnet-4-5-20250929`): an unlisted variant keeps an unknown cost
   rather than a guessed one.

Otherwise the call is counted, but its cost is reported as unknown.

The reported amounts and the built-in prices are in US dollars. With a budget
in another currency, Kleia has no exchange rate: only your grid prices a
call, and it is expressed in the budget's currency.

### Price grid

Rates change, and the built-in prices are a snapshot: add a rule to correct
one, or to price a model the list does not cover. Prices are expressed in the
budget's currency, **per million tokens**.

```yaml
pricing:
  - {provider: anthropic, model: "claude-opus-*", input: 5, output: 25, cache_read: 0.5, cache_write: 6.25}
  - {provider: anthropic, model: "claude-*", input: 3, output: 15}
  - {provider: "*", model: "*", input: 1, output: 2}
```

- `model` is an exact name, a name prefix followed by `*`, or `*`; the most
  specific rule wins. A rule of the grid wins over the built-in prices.
- `cache_read` and `cache_write` price the input tokens read from and
  written to the provider's prompt cache; without them, those tokens are
  billed at the `input` rate.

## Email accounts

The email module reads and sends with several accounts at once. Add them in
**Settings › Modules › Emails**, under **Accounts**:

- **Add an account** opens a form. Its **Name** is the account's id, of
  your choice: lowercase letters, digits and `_`, at most 32 characters;
  what you type is converted as you go ("Greg Gmail" becomes `greg_gmail`).
  It appears in your conversations and **never changes**: to rename an account,
  remove it and add it again. The other fields are the account's username,
  password, email address, and its IMAP (reading) and SMTP (sending)
  servers, with the usual ports by default.
- **Sent folder** and **The server saves sent emails** decide where the
  copy of each email you send goes (see [Copy of sent emails](#copy-of-sent-emails)).
- The kind **Gmail** reads and sends through the Gmail API instead:
  **Sign in with Google** in your browser, nothing else to type. The
  address is the one Google reports, shown read-only, and the account can
  only be saved once signed in; **Sign in again** in its form renews the
  sign-in. The [Gmail](gmail.md) page explains it.
- The kind **Outlook** reads and sends through Microsoft Graph, for an
  Outlook.com or Microsoft 365 account: give the **Client ID** of your own
  Microsoft Entra app, and a **Tenant** only if your organisation requires
  one, then **Sign in with Microsoft**. There is no client secret. The
  [Outlook](outlook.md) page explains how to register the app.
- On a Mac where Apple Mail is installed, the kind **Apple Mail** reads and
  sends through Mail itself: **Connect to Mail**, allow Kleia to control
  Mail when macOS asks, then pick one of the accounts of Mail. There is
  nothing to type and no secret. On Windows where classic Outlook is
  installed, the kind **Outlook (classic, Windows)** does the same through
  Outlook: **Connect to Outlook**, then pick one of its accounts. The
  [Apple Mail and classic Outlook](mail-app.md) page explains both.
- **Test the connection** checks the account as typed, before you save it:
  one line for the reading side (IMAP), one for the sending side (SMTP).
  It stores nothing and never sends an email; saving does not require it.
- **Edit** changes an account. Its name stays as it is; its password is
  shown as stored in the keychain, and is kept unless you **Replace** it.
- **Remove** asks for a confirmation, then deletes the account and its
  password from the system keychain. Messages of that account cited in
  your conversations no longer open, even if you add an account with the
  same name again: it is a new account.

To let the assistant search the mail of an account by meaning, add it to
a scope of [Semantic search](semantic-search.md#index-emails) (IMAP, Gmail
and Outlook accounts; not the accounts of Apple Mail and classic Outlook).

Every change reaches the inbox and the assistant at once, without a
restart. Adding an account does not switch the module on: use the
**Enabled** switch of the page. Switching the module off removes its tools
from the assistant at once; switching it on brings them back.

The accounts are saved in the configuration file, which you can also edit
by hand:

```yaml
modules:
  email:
    enabled: true
    accounts:
      work:
        kind: imap_smtp
        config:
          username: alice@example.com
          address: alice@example.com   # the sender of the emails you send
          imap:
            host: imap.example.com
            port: 993
            security: tls   # or starttls
            sentMailbox: Sent   # where the copy goes when the server marks no Sent folder
          smtp:
            host: smtp.example.com
            port: 465
            security: tls   # or starttls (usually port 587)
            savesSentCopy: false   # true when the server keeps its own copy (Gmail)
```

- `address` and the `smtp` section are required: the address is the sender
  of every email sent from the account, and the SMTP server uses the same
  username and password as the IMAP server. The connection is always
  encrypted; there is no plaintext option.

- The password is never in the file (an account that has one there is
  ignored): it is in the system keychain under
  `module/email/accounts/work/password`. Failing that, it can come from the
  environment variable `KLEIA_SECRET_MODULE_EMAIL_ACCOUNTS_WORK_PASSWORD`.
- An account whose settings are invalid is ignored on its own; the other
  accounts keep working.
- An account added from the settings also has a `stamp`, written by Kleia:
  leave it as it is. An account written by hand has none.

### Copy of sent emails

After an email is sent, Kleia saves a copy of it, marked as read, in the
account's Sent folder on the IMAP server: the email as it left, plus its
Bcc recipients, which only you see.

- The Sent folder is the one your server marks as such. A server that marks
  none gets the folder named by `sentMailbox` (**Sent folder**; `Sent` by
  default), matched exactly, capitals and accents included. A missing folder
  is never created.
- Some servers already keep a copy of what they send. Gmail does: set
  `savesSentCopy: true` (**The server saves sent emails**), or each email
  appears twice in your Sent mail. An account of the kind **Gmail**,
  **Outlook**, **Apple Mail** or **Outlook (classic, Windows)** needs
  nothing: Kleia never saves a copy for it.

  ```yaml
  smtp:
    host: smtp.gmail.com
    port: 465
    security: tls
    savesSentCopy: true
  ```

- If the copy cannot be saved (folder missing, server full or unreachable),
  the email is still sent: the assistant tells you the copy failed, and why.

## The settings screen

**Settings**, at the bottom of the sidebar, opens the settings in the centre
of the window. It is the only place, besides this file, where the
permissions change; every change is saved to the file and applies at once,
except a loosened permission, which applies to new conversations only (see
[Conversation settings](conversation.md#permissions)).

- **General**: the interface language (system, English, French) and
  **Open the setup wizard** (see [Setup wizard](setup-wizard.md)).
- **Providers and models**: the default model, and one card per provider
  (Anthropic, OpenAI, OpenRouter, LM Studio, Ollama). An API key is saved to the
  system keychain; only its end is shown afterwards (`sk-ant-••••7f3a`). The
  address starts from the provider's usual one (`http://localhost:11434/v1`
  for Ollama); change it when the server is elsewhere. The models are read
  from the provider's server by its
  [connection test](#connection-test-and-key-removal) (after the key is
  saved, for a provider that needs one): tick the ones to offer in the
  selector. Embedding models are left out. A card with no result is tested
  when it opens, and **Test** tests it again; the card shows the result of
  the last test and when it ran (**Works**, **Failed** with the cause), not
  kept after you quit Kleia. A ticked model the server no longer offers is
  flagged "Not on the server" until you untick it. The first models you
  tick become the default model when none is set.
- **Permissions**: for each tool or pattern, Automatic, Ask or Forbidden.
  The most specific rule wins; in a conversation with external content,
  any action that changes something or leaves your machine asks for
  validation, whatever the rule (see [External content](external-content.md)).
  Below the rules, **Even when contaminated** lists the tools you trust even
  there, to add or revoke (see
  [Dedicated permissions](#dedicated-permissions-of-contaminated-conversations)).
- **Contamination**: which sources mark a conversation as containing
  external content, the tools that never do, and whether "Yes, always, even
  in contaminated conversations" is offered there; see [Contamination](#contamination).
- **Allowed folders**, **Notifications**, **Budget**: the same settings as
  in the file below.
- **Transcription**: who transcribes the recordings you attach and your
  dictation; see [Transcription](#transcription).
- **Sub-agents**: how many sub-agents work at once in a conversation, from 1
  to 8, the switch of each agent, and your own agents; see
  [Sub-agents](#sub-agents) and [Your own agents](sub-agents.md#your-own-agents).
- **MCP servers**: the MCP servers that give the assistant more tools,
  their status and their tools; see [MCP servers](mcp.md).
- **Documents**: whether the Kleia toolkit reads the text of your PDF,
  Office and image files; without it, Kleia reads a PDF or an image only
  through a model that takes it as an attachment. See
  [Documents](documents.md).
- **Kleia toolkit**: the address of the toolkit you run, whether it answers,
  and which capabilities use it; see [Kleia toolkit](#kleia-toolkit).
- **Light model**: the fast and cheap model of the small extras, and their
  switches; see [Light model](#light-model).
- **Modules**: one page per module, generated from
  what the module declares: a row per setting with its type ("number ·
  days", "secret · keychain"…). Mistakes are shown under the field as you
  type, and again if the save is refused. A secret is saved to the system
  keychain, never to the file; **Replace** changes it. A module with
  accounts lists them below its settings, to add, edit, test and remove
  (see [Email accounts](#email-accounts)). The **Memory** page also lists
  the memories Kleia saved, to delete them (see [Memory](memory.md)).
  The **GitHub CLI**, **pandoc** and **Bash** modules run programs
  installed on your computer, with your rights: their page says so, and
  whether each program is installed (see
  [Programs on your computer](programs.md)).
  Switching a module off removes its tools from the assistant at once.

## Interface language

Kleia is available in English and French. It follows the language of your
system; to choose another one, set it in the file:

```yaml
language: fr   # or en; remove the line to follow the system
```

## Light model

A fast and cheap model writes the small extras: the suggestion of your next
message, the titles of your conversations and the summary of a command to
confirm. They are never needed to finish a task: when the light model does
not answer in time or fails, they simply do not show, and Kleia never asks
another model in its place.

**Settings › Light model** chooses it. **Provider** offers the
[Kleia toolkit](#kleia-toolkit) when it serves a light model, and the
providers of **Model providers**, with a **Model** to type (a small one:
`qwen3-4b`, `gpt-4o-mini`…). When you choose nothing and a capability
already uses a toolkit that serves a light model, the toolkit's is used;
otherwise there is no light model, and the extras stay off until you choose
one.

Each extra has its switch, with what it sends to the light model:

- **Suggest my next message**: the last message and the last reply of the
  conversation;
- **Title my conversations**: the first message and the first reply of a
  conversation;
- **Summarize the commands to confirm**: the command to confirm (see
  [Validating actions](validation.md#the-summary-of-a-script)).

Turning an extra on is your consent to send that to the light model, even
when it is online and the conversation runs on a local model. A switch you
never touched follows the situation: on with the toolkit's light model, off
otherwise. A switch you set stays as you set it when the toolkit comes or
goes. Each call is short (about 2,000 tokens in, 150 out) and its cost is
counted with your other costs, outside any conversation.

The file holds only what you chose:

```yaml
light_model:
  provider: lmstudio    # kleia_toolkit, or a provider of the providers section
  model: qwen3-4b       # none for the Kleia toolkit
  suggestions: true     # a switch is written only when it differs from the situation
  titles: false
```

A `provider` that is neither the Kleia toolkit nor a provider of the file is
reported when Kleia reads the file.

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
  max_audio_minutes: 60 # length of one recording or video transcribed, in minutes (default 60); also limits a dictation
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
`max_sheet_rows` says: export the part you need to a smaller file. A
recording or a video longer than `max_audio_minutes` is refused when Kleia
transcribes it, with the limit; for a video, only its sound is transcribed,
and the size limit per file applies to it as to any file. The same limit
also limits a dictation: the recording stops by itself when it reaches it
(see [Writing to the assistant](interface.md#writing-to-the-assistant)). Kleia recognises a
file by its content, not by its name: renaming a file does not change how it
is read. Deleting a conversation deletes the copies of its files that no
other conversation uses.

## Transcription

Kleia does not transcribe speech by itself: the recordings you attach and
your dictation are transcribed by the provider you choose, the
[Kleia toolkit](toolkit.md) or a third party (an OpenAI-compatible
transcription model). Until you choose one, nothing is transcribed: an
attached recording and a dictation say "No transcription provider is
chosen" and point to **Settings › Transcription**, and no sound is sent
anywhere. The `transcription` section sets the choice:

```yaml
transcription:
  language: fr        # ISO 639-1 code of the speech; leave it out to detect it
  # No provider: nothing is transcribed (the default).
  provider: openai    # kleia_toolkit, or an OpenAI-compatible provider of the providers section
  model: whisper-1
  max_upload_mib: 25  # the provider's upload limit, in MiB (default 25)
  consented_at: 2026-11-26T09:00:00Z  # written by Kleia: when you accepted to send your recordings
  consented_to: https://api.openai.com/v1  # written by Kleia: the address you accepted
```

A `language` that is not a two-letter ISO 639-1 code is reported when Kleia
reads the file. A `model_size` key left by an earlier version is ignored,
and dropped the next time Kleia saves the file.

The **Transcription** section of the settings makes the same choice: one
choice for the recordings you attach and for the dictation. **Provider**
offers "None" and the OpenAI-compatible providers of **Model providers**;
with "None", the section says that nothing is transcribed. Pick a
provider, type its transcription model (`whisper-1`, `gpt-4o-transcribe`…)
and click **Save**. The change applies at once, with
no restart: the next recording and the next dictation go to the new choice.
**Language** sets the language of the speech, or detects it
(**Detect automatically**, the default); it is the `language` key above. A
chosen provider Kleia cannot transcribe with (removed from the providers,
no longer OpenAI-compatible, or needing your consent again) stays shown in
**Provider**, marked "(unavailable)", with a notice, and nothing is
transcribed until you choose again.

When the sound leaves this computer, Kleia asks first ("Send your recordings
to openai?") and keeps the date of your consent with the choice, and the
address it was given for (`consented_at`, `consented_to`). A consent holds
for that address only: a choice written by hand without one, or a provider
whose address changed since, is refused with "Kleia needs your consent
before sending recordings to openai" until you choose it again. It does not
ask for a provider whose address is on this computer (`localhost`,
`127.0.0.1`, `::1`) or that you marked `trusted: true` in the providers
section (a server of your own on your network); `local: true` only means the
provider costs nothing, and the consent is still asked.

The section also says whether Kleia found **ffmpeg** on your system (install
it with your package manager, for example `brew install ffmpeg`). With it,
Kleia sends only the sound: a video is reduced to its sound first, and a
long recording is cut into pieces sent one after another, so the picture of
a video never leaves your computer. Without it, a recording the provider
takes is sent as it is, a video included, and one over `max_upload_mib`
(25 MiB by default) is refused with the limit.

`provider: kleia_toolkit` sends the recordings to the Kleia toolkit you run,
at its address (`http://127.0.0.1:8765` by default, see
[Kleia toolkit](#kleia-toolkit)), on the model its server chooses (a
`model` given with it is ignored), with the toolkit's key when it has one. It needs no consent on this
computer, and receives long recordings whole, never cut, whatever
`max_upload_mib`; its own size limit applies instead (256 MiB by default,
set on the toolkit's side). With ffmpeg, only a video's sound is sent, as
FLAC (see [Self-hosted toolkit](toolkit.md#use-it-in-kleia)). In the
**Transcription** section, **Provider** offers it as **Kleia toolkit**,
with no **Model** field: the model is set on the toolkit's side (see
[Self-hosted toolkit](toolkit.md#transcription-model)). On another computer, not
trusted, Kleia asks the same consent as for any provider, held for the
toolkit's address (`consented_to` is that address,
`https://toolkit.example.com`).

## Kleia toolkit

The Kleia toolkit is the stack you run with Docker, on this computer or on
a server of yours (see [Self-hosted toolkit](toolkit.md)): it transcribes,
reads documents, computes the embeddings of the semantic search and can
host its index. The `toolkit` section is its address:

```yaml
toolkit:
  url: http://127.0.0.1:8765  # the default; leave the section out to keep it
  trusted: false              # true: a toolkit of your own network, no consent asked
  api_key: provider/kleia_toolkit/e32cfd30fa1f3adc # written by the settings, one per host: the key is in the system keychain
  api_key_for: https://toolkit.example.com         # the address the key was saved for
```

The **Kleia toolkit** section of the settings makes the same choice:
**Address** (empty is `http://127.0.0.1:8765`, the toolkit on this
computer) and **Trusted toolkit**, then **Save**. An address that is not
http or https is refused. The section says whether the toolkit answers
("The toolkit answers.", or "The toolkit does not answer"); it shows and
saves at once, whether the toolkit runs or not. It also names the
capabilities that use the toolkit: each one chooses it in its own section,
**Transcription**, **Documents** ("Use the Kleia toolkit", see
[Documents](documents.md)) and **Semantic search** (its embeddings and its
index, named once).

A toolkit may require an **API key** (the `KLEIA_TOOLKIT_API_KEY` it was
started with). Type it in **API key** and **Save**: Kleia keeps it in the
system keychain, never in the file, for this address only, and sends it
with every call to the toolkit. Once saved, the field stays empty and the
section says "A key is saved for this address"; **Clear the key** deletes
it. Saving another address deletes the key too, unless you type a new one
in the same save. A key goes over `https://`, or over `http://` to this
computer only (`127.0.0.1`, `::1`, `localhost`): with another `http://`
address, the save is refused with "Use https:// to send an API key" under
the address, even for a trusted toolkit. Without a key, `http://` works
anywhere.

The section's status tells one of four states, checked in this order: the
toolkit does not answer; it is out of date ("Your Kleia toolkit is out of
date: update it.", with the toolkit's version and the API
revision this version of Kleia needs, and a link to
[Update the toolkit](toolkit.md#update-the-toolkit)); it answers but
refused the key ("The toolkit answers but refused the key"): type the right
key and save; or it answers ("The toolkit answers."). A capability that
calls a toolkit refusing the key fails with "The provider refused the API
key."; one that calls a toolkit out of date fails with the same "out of
date" message, followed by links to **Settings › Kleia toolkit** and to
[Update the toolkit](toolkit.md#update-the-toolkit), and nothing is sent to
it.

An address on another computer, not marked trusted, means that what these
capabilities process leaves this computer: Kleia asks first, once for all
of them ("Send your content to toolkit.example.com?"), and keeps the date
of your consent with each choice. A new address withdraws the consents
given for the previous one; Kleia then sends nothing to a toolkit on
another computer until you consent again, even when the file was edited by
hand: indexing stops with "Kleia needs your consent before sending your
files to the Kleia toolkit".

## Semantic search

The `knowledge` section lists what Kleia indexes for the search by meaning,
in named **scopes**, and which engine computes the embeddings. Nothing is
indexed until you add a source.

```yaml
knowledge:
  default_scope: default  # the scope the assistant searches; it cannot be deleted
  scopes:
    - id: default  # written by Kleia, never changes
      name: Default  # yours
      sources:
        - kind: file
          ref: /Users/me/Notes  # an absolute path, file or folder
          exclude:
            - {dimension: path, value: /Users/me/Notes/private}  # a file or folder inside it
        - kind: file
          ref: /Users/me/plan.md
    - id: 3f9a1c2b7d4e
      name: Work
      sources:
        - {kind: file, ref: /Users/me/Projects}
  # No embedder (the default): semantic search is off until you choose one.
  embedder:
    provider: openai
    model: text-embedding-3-small
    dimensions: 1536
    consented_at: 2026-11-26T09:00:00Z  # written by Kleia: when you accepted to send your files to a remote provider
  # No store: the index on this computer (the default). The other store is
  # the Kleia toolkit's index, below.
  max_document_mib: 32  # the largest PDF or Office document indexed (default 32)
  max_extracted_text_mib: 4  # the most text read from one document (default 4)
```

What is indexed is the union of the sources of every scope, each file
once; a scope only limits what a search finds. A file excluded from one
scope and kept by another is indexed. A file written before scopes, with a
`sources: [...]` list, is read as the scope "Default" holding those paths,
with nothing indexed again; Kleia writes it back as scopes on the next
change.

An `idle_seconds` left by an earlier version of Kleia is ignored, and
removed the next time Kleia saves the file.

To compute the embeddings with the Kleia toolkit, name it as the provider
and leave the model out: Kleia asks the toolkit's gateway, at the address
of [Kleia toolkit](#kleia-toolkit) and with its key, for the vectors of
the toolkit's model; `dimensions` is the size of that model's vectors.

```yaml
knowledge:
  embedder:
    provider: kleia_toolkit
    dimensions: 768  # the size of the toolkit model's vectors
```

The index lives on this computer unless you move it to the toolkit, when
its gateway hosts one (the `qdrant` profile, see
[Kleia toolkit](toolkit.md#the-semantic-index)). The store then has no
address, collection or key: it uses the toolkit's, set in
[Kleia toolkit](#kleia-toolkit).

```yaml
knowledge:
  store:
    kind: kleia_toolkit
    consented_at: 2026-11-26T09:00:00Z  # written by Kleia, for a toolkit on another computer
```

The toolkit keeps one index per computer: each installation of Kleia sends
the id kept in its data folder (`installation-id`), and the index of one
computer is never searched from another. A toolkit on another computer, not
marked trusted, needs your consent, withdrawn when the toolkit's address
changes; until it is given again, indexing stops with "Kleia needs your
consent before sending your files to the Kleia toolkit". A toolkit whose
gateway hosts no index answers "This Kleia toolkit does not host a semantic
index", and nothing goes to the index of this computer instead.

On this computer the toolkit needs no consent; on another host Kleia asks
it, unless the toolkit is marked `trusted`. If the toolkit does not answer,
indexing stops with an error: your files are never sent to another engine.
In the **Semantic search** section, choose **With a provider**, then
**Kleia toolkit** as **Provider**: leave **Model** empty, and **Test**
fills the vector size. The address is set in [Kleia toolkit](#kleia-toolkit).

Plain-text files are indexed (text, Markdown, data, source code, up to
2 MB; the list is in [Semantic search](semantic-search.md)), and so are PDF
and Office documents (`.pdf`, `.docx`, `.xlsx`, `.pptx`, and the
OpenDocument `.odt`, `.ods`, `.odp`), read by the
Kleia toolkit (see [Documents](documents.md)) within `max_document_mib` and
`max_extracted_text_mib`: a document over a limit is not indexed at all.
Hidden folders and Kleia's own folders are skipped. A provider receives the content of the
indexed files. Changing the embedder indexes everything again, and so does
changing the store, into the new one; the previous store is left as it is.
The Kleia toolkit's index keeps one index per computer by itself.
