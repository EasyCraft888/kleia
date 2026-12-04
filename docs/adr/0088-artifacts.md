# 0088 – Artifacts: files the assistant makes, a viewer for web pages

- Status: accepted
- Date: 2026-12-03
- Cites: [0005](0005-command-model.md), [0012](0012-handler-raises-untrusted-mark.md),
  [0023](0023-edited-arguments-reported-to-the-model.md), [0036](0036-incognito-mode.md),
  [0048](0048-configurable-contamination.md), [0070](0070-summary-of-commands-to-confirm.md),
  [0079](0079-permission-constraints-and-requests.md), [0086](0086-refocus.md),
  [0087](0087-code-execution.md)

## Context

The assistant answers in text. Users also ask it for an object they can
open, keep and share: a small web page that shows or computes something, a
spreadsheet, a Word document, a presentation (epic F7, #586). Nothing in
Kleia produces one today. `files.create` writes text files; `.docx`,
`.xlsx` and `.pptx` are only read, through the toolkit
([ADR 0086](0086-refocus.md)). The only isolated frame of the interface is
the email body view, which neutralises content instead of running it, and
the hidden frame of the code engine ([ADR 0087](0087-code-execution.md)).

Two facts frame the design. A web page written by the model is code that
Kleia runs: in a conversation that read untrusted content, an attacker can
steer what that code does. And a file loses its origin once on disk: a
later conversation reads attacker-shaped text as the user's own file
(audit K-7).

The decisions below come from the design session of 2026-12-02, recorded in
the epic.

## Decision

### What an artifact is

An artifact is **a file on the user's disk plus a light record**:

| Field | Meaning |
| --- | --- |
| id | Kleia's identifier of the artifact |
| path | absolute path of the file |
| kind | `page` (`.html`), `spreadsheet` (`.xlsx`), `document` (`.docx`), `presentation` (`.pptx`) |
| conversation | the conversation that wrote it |
| hash | SHA-256 of the content Kleia last wrote |
| contaminated | the file was written or changed in a contaminated conversation; once set, it stays |

There is **no history of versions**: the file is the artifact, and its
previous content is gone once Kleia changes it. The record tolerates a
file that is missing, moved or edited: the card says the file is no longer
there, and a hash that no longer matches means the user (or another
program) changed the file.

**Where files land.** A dedicated folder Kleia creates on first use,
`Kleia` in the user's Documents folder, allowed by default (it joins the
allowed folders of `fsguard` for reading and writing), and changeable in
the settings. The model may write to another allowed folder when the user
asks for it; the permission rules' `folders` constraints bound it as they
bound any write ([ADR 0079](0079-permission-constraints-and-requests.md)).
**A new artifact never overwrites an existing name**: it takes a suffix
(`report (2).html`).

**Incognito** ([ADR 0036](0036-incognito-mode.md)) writes the file and
keeps no record: the file is the user's, the trace of the conversation is
not kept. **Deleting a conversation** removes its records and keeps the
files.

### The tools

A module `artifact` adds:

- **`artifact.create`**: a new artifact, from text (`content`, a web page)
  or from a file staged by `code.run` (`from`, a handle `run:<id>/<name>`,
  [ADR 0087](0087-code-execution.md)) for the Office kinds. The kind
  follows the extension. Never overwrites.
- **`artifact.update`**: changes an existing artifact, named by its id or
  path. For a page: a passage given exactly, which must occur once, and
  its replacement; or the whole new content. For an Office kind: a file
  staged by a `code.run` that loaded the artifact and modified it.

Both are `SideEffect` commands with a `Trusted` output, `Targeter`s of
`folders`, and automatic by default like `files.create`. They go through
policy, confirmation and the journal ([ADR 0005](0005-command-model.md)),
and write through a temporary file renamed into place, as the files tools
do. The journal keeps the path, the kind, the size and the hash, never the
content.

**A page that references an external resource is refused at write time**:
a script, style sheet, font, image or frame loaded from `http`, `https` or
a protocol-relative address, in an attribute or in CSS, ends the call with
`artifact.external_reference`, which names the first one. The viewer would
not load it; the model inlines the resource instead. Links the user clicks
(`<a href>`) are not resources and are allowed.

### The card and the viewer

In the thread, an artifact is **a card**: name, kind, size, and the actions
*open in the default application* and *show in the folder*. A page has a
third action, *view*, and is the only kind with a viewer: an Office file
opens in the user's application, with **no in-app preview**.

**The viewer runs the page** in a frame of Kleia's window:

- `sandbox="allow-scripts"` without `allow-same-origin`: an opaque origin,
  with no access to the surrounding page, its storage or the Wails
  bindings;
- the page is served by Kleia's asset handler, in process, on a route of
  its own (`/artifact-view/<token>`, a token the viewer obtains for a path
  inside the allowed folders), **with the policy in the response
  header**, not in the page:
  `sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'
  'unsafe-eval' blob: data:; style-src 'unsafe-inline' data:; img-src data:
  blob:; font-src data:; media-src data: blob:; connect-src 'none';
  frame-src 'none'; form-action 'none'; base-uri 'none'`.

The policy is the barrier ([ADR 0087](0087-code-execution.md): without
`connect-src 'none'`, a sandboxed frame can still post to `/wails/runtime`
and call a bound method). The model writes the page, so the page cannot
carry its own policy: a header Kleia sets is imposed from outside it, and a
page can only add restrictions to it. Serving from a route, rather than as
`srcdoc`, also keeps the frame out of the main document's own policy
(#445), which a `srcdoc` frame would inherit.

**Nothing is injected into the file, and nothing restricts it on disk.**
The file is the page the model wrote. Opened in a browser, it runs with
the browser's network.

**How isolation is obtained, per platform.** By the sandbox attribute and
the frame's policy, on the three platforms. Wails 3.1.0 adds its own
treatment of child frames: on macOS, messages from a frame that is not the
main frame are dropped at the native channel; on Linux, the runtime script
is injected into the main frame only; on Windows, no such gate was found
(code read, not tested). **No dedicated isolation test exists**: the
frame's isolation is reviewed at each audit.

### Contamination at write time

In a contaminated conversation, **writing or changing a page that contains
script** (a `script` element, an inline event handler, a `javascript:`
address, found by parsing the HTML, not by searching text) is a confirmed
command, whatever the user's rule for the tool, short of forbidden:

- the dialog states, in Kleia's own words (codes the interface translates),
  that the page contains script and that the conversation has read
  untrusted content, and names the script it found;
- **no approval covers it**: no "for this session", and no "always, even in
  contaminated conversations"; each such write asks again;
- refused, nothing is written and the model receives an error code.

The core gains the means for a handler to require this: an optional
`Escalator` interface, read after the preparation and the targets, that
returns the reasons a call must be confirmed one by one. The core asks the
user, offers "once" only, consults no grant, and passes the reasons to the
dialog. The reasons are Kleia's, not the model-written summary of
[ADR 0070](0070-summary-of-commands-to-confirm.md): a summary written by a
model over attacker-shaped content could be steered, and a fixed statement
cannot.

A page without script, written from a contaminated conversation, follows
the ordinary policy of the tool. In a clean conversation nothing changes.

### Changing an artifact

A change is **a targeted modification of the existing file**: a text
replacement for a page, code that loads and modifies the file for the
Office kinds. The same file is overwritten, the record's hash is updated,
and the thread keeps one artifact, not one per change. An open viewer
reloads the new content.

**A file the user edited is never overwritten without a confirmation that
says so.** When the file on disk no longer matches the record's hash, the
update escalates (as above, through `Escalator`): the dialog says the file
was changed outside Kleia and offers to write a new artifact beside it
instead, as an edited argument the user chooses
([ADR 0023](0023-edited-arguments-reported-to-the-model.md)). A change to an
artifact whose file is missing fails with an error code.

**A file saved while the confirmation waits is not overwritten either.**
The escalation carries a `State`, what the decision rests on, compared and
journalled but never shown: for `artifact.update`, the fingerprint of the
file as read, filled even when nothing escalates; for `artifact.create` in
a contaminated conversation, the fingerprint of the page it would write
(a `from` file can change too). Just before `Run`, the core reads the
escalation again on the arguments that will run and compares it with the
one decided ([ADR 0005](0005-command-model.md)): if the reasons or the
state differ, nothing is written, the call fails with
`command.changed_while_waiting`, and the model reads the file again and
calls again. The few milliseconds between this check and the write are an
accepted window: no file lock.

### A page reads data through a brokered request

The viewer has no network. A page that shows live data asks Kleia:

- **One message type.** The page posts `{kleia: "fetch", id, url}` to its
  parent window and receives `{kleia: "fetch-result", id, …}`. The viewer
  accepts that one type, from its own frame only (`event.source`), and
  drops any other message. The page writes the few lines that post and
  listen; the tool's description teaches them. Nothing is injected.
- **One operation.** `GET` over `http` or `https`. The page sets no method,
  header or body. Kleia attaches **no stored key, cookie or token**.
- **As a Command.** The request runs as a tool call of the artifact module
  (policy, journal), in the page's conversation, never offered to the
  model.
- **Domains approved like Claude Code's tools.** The first request to a
  domain asks the user, in the viewer, naming the page and the host, with
  three answers: **Allow this time** (this opening of the page, until the
  viewer closes), **Allow `<domain>`, don't ask again**, and **Refuse**
  (nothing remembered). The domain is the host's **registrable domain**
  (eTLD+1, from the Public Suffix List, its private suffixes included):
  `data.example.com` is approved as `example.com`, `user.github.io` stays
  `user.github.io`, and an IP address is its own domain. Hosts and domains
  are compared, saved and shown in ASCII: an internationalised name is
  converted to punycode (IDNA lookup) before the list is read, so
  `evil.公司.cn` is `evil.xn--55qx5d.cn` and a lookalike shows as `xn--…`;
  a host the conversion refuses is refused.
- **"Don't ask again" is a permission rule of the user.** It saves an allow
  rule on `artifact.fetch` bounded by the `domains` kind of
  [ADR 0079](0079-permission-constraints-and-requests.md), in the user's
  settings, the defaults Settings › Permissions shows and edits. A domain
  covers its subdomains; a public suffix (`com`, `co.uk`, `github.io`) is
  never one (`permissions.domain_public_suffix`), and a host that is one is
  not offered "don't ask again". The rule holds for every page of clean
  origin, now and later, changed or not. Revoking a domain above the page
  removes it from the rule, as Settings › Permissions does. **It never
  loosens a rule**: it only adds the domain to the user's automatic rule on
  `artifact.fetch`, its Outside kept, or creates one at automatic. When the
  rule `artifact.fetch` resolves under is not automatic (confirm or
  forbidden, the conversation's or a catch-all such as `*` included), it is
  not offered, and refused (`artifact.fetch_refused`) if asked anyway. Its
  read-modify-write holds the settings' lock, as every save does.
- **Decided on the user's rules, deny first.** Before asking, the viewer
  resolves `artifact.fetch` with the request's host as target through the
  policy the core resolves the call under (`command.Core.PolicyFor`): the
  user's rules within those of the page's conversation. A rule that forbids it (forbidden, or
  outside its domains with Outside forbidden) refuses at once with
  `artifact.fetch_forbidden`, a "this time" approval included. An allow rule
  bounded by domains that covers the host reads without asking, for a page
  of clean origin. Anything else asks: `artifact.fetch`'s built-in level
  (automatic) is never an approval of a domain.
- **A page of any other origin** (contaminated, or whose hash no longer
  matches its record, or with no record) is offered "Allow this time" and
  "Refuse" only, never reads by an allow rule, and the question states its
  origin; a rule that forbids still refuses it.
- **One question.** The viewer's answer is the user's approval of the
  request: the call reaches the core marked as approved by the user
  (`command.Invocation.UserApproved`). Where the rules would confirm it,
  from whatever rule (the tool's own or a catch-all such as `*: confirm`),
  inside or outside its constraints, it runs instead of asking a second
  question in the thread. A rule that forbids still refuses it.
- **Private addresses refused**: loopback, private and link-local
  addresses, including through a redirect or a name that resolves to one
  (checked on the address actually dialled).
- **Caps**: a response of 5 MiB at most (`artifact.fetch_too_large`), 20
  seconds per request (`artifact.fetch_timeout`), and 50 requests per
  opening of the page (`artifact.fetch_limit`).

A page that fetches data works only inside Kleia.

### Reading an artifact back

**Reading an artifact written in a contaminated conversation contaminates
the reader**, through any tool: the files tools, an attachment, the inputs
of `code.run`. A file whose content no longer matches its record counts as
**unknown origin and contaminates** too. An artifact written in a clean
conversation, with a matching hash, does not. The mark is raised through
`Output.Sources` ([ADR 0012](0012-handler-raises-untrusted-mark.md)) with a
dedicated source, `artifact`, that always contaminates: no ignored source
and no tool exception spares it, and it is not offered among the sources
the user can configure ([ADR 0048](0048-configurable-contamination.md)).
`Output.External` would not do: it carries the reading tool's declared
source (`files.read` declares downloaded files), which the user can switch
off. **There is no action to
mark an artifact as trusted**, for the user or the assistant.

### The Office kinds

A spreadsheet, a Word document and a presentation are **produced and
modified by model-written Python** in the code engine of
[ADR 0087](0087-code-execution.md) (`openpyxl`, `python-docx`,
`python-pptx`), staged by `code.run`, and written by `artifact.create` or
`artifact.update`, which apply the overwrite guard and record the origin.
A change runs code that loads the artifact (an input of `code.run`) and
saves the modified file.

**A presentation is built from a template's layouts.** The user may give
one of their own templates (`.pptx` or `.potx`) as an input of `code.run`,
read like any input, with the same contamination; without one, the code
uses python-pptx's default template, until a designed Kleia template
replaces it. Every slide uses a layout of the template and every shape sits
in a placeholder of that layout, at its place: nothing is positioned
freely. Charts are native charts inserted into a placeholder. Text is never
shrunk: no autofit that shrinks, no font size below the template's.
`artifact.create` and `artifact.update` check the presentation before
writing it and refuse a slide that breaks these rules or whose text would
overflow its placeholder, with an error naming the slide and the
placeholder, so that the model splits the slide; nothing is written. A
slide unchanged from the current file is not checked again.

## Rejected alternatives

- **An object stored by Kleia** (in its database or data folder) instead of
  a file. The user could not open, move or share it with their own tools,
  and Kleia would have to manage its life.
- **A policy injected into the file** (a `meta` element written into the
  page). The file would no longer be the page, and a page opened from disk
  would be restricted for no reason inside Kleia's absence; the header does
  the same job inside Kleia without touching the file.
- **Hosts declared by the page for a direct fetch** (a `connect-src` built
  from a list in the page). The model would write its own exceptions to
  the barrier, from a possibly contaminated conversation, and the request
  would carry whatever the page chose.
- **A prompt at run time for scripted pages** (asking when the page is
  opened rather than when it is written). Only the write knows the
  conversation's state; at opening, the origin is a record that can be
  stale.
- **Go libraries fed with structured content** for the Office kinds. A
  structured format the model fills cannot follow what the model already
  writes in Python ([ADR 0087](0087-code-execution.md)).
- **An HTML deck** instead of a `.pptx`. People present and edit decks in
  PowerPoint and Keynote.
- **An in-app Office preview.** Rendering Office files faithfully is a
  product of its own; the user's application already does it.
- **Contaminating on every read-back** of any artifact. Most artifacts come
  from clean conversations; the record knows which do not.

## Consequences

- A new module, a table of records, a route of the asset handler, and one
  optional interface of the core (`Escalator`), which `artifact.update`
  and `artifact.create` use and any later tool may.
- `files.read`, attachments and the inputs of `code.run` consult the
  records to raise the mark.
- [ADR 0005](0005-command-model.md), [ADR 0070](0070-summary-of-commands-to-confirm.md)
  and [ADR 0086](0086-refocus.md) are not rewritten: the command model
  gains an optional escalation, the model-written summary stays for
  commands, and the toolkit keeps reading Office files.
- **Accepted risks.**
  - **The frame ships on Windows with neither a framework gate nor a test
    of ours.** If a sandboxed frame can reach the native channel or
    `/wails/runtime` there, model-written script can call bound services
    (audit K-4). The F11 spike (#604) checks it once by hand.
  - **No regression test on isolation.** A later change that loosens the
    policy fails silently.
  - **A page opened in a browser can send out what it contains**, a
    consequence of placing no restriction on the file.
  - **Cleartext `http` for brokered requests** (audit K-17): the address and
    the response are readable on the network. No credential travels with
    them.
  - **A user who fixes a typo in their application** finds the file
    contaminating when read back.
