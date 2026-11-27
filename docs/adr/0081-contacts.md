# 0081 – Contacts

- Status: accepted
- Date: 2026-11-27

## Context

Epic E28 gives Kleia the user's contacts: list, search and read them, then
create and update them, and use them as a semantic search source and as a
scope rule (a contact or a group stands for all of its addresses). The
sources are the connected Google and Microsoft accounts, macOS
Contacts.app and classic Outlook on Windows, CardDAV servers and local
`.vcf` files.

The calendar ([ADR 0080](0080-calendar.md)) already settled the shape of
such a module: an account of its own next to the email account, its own
OAuth token, a module-level port with per-kind factories, the shared
`internal/oauth` package and `internal/appscript` bridge, one bounded read
before approval ([ADR 0026](0026-reply-threading.md)) and a taint family
([ADR 0048](0048-configurable-contamination.md)). This record applies that
shape to contacts and decides what is specific to them: groups, vCard,
which sources are writable, and how a contact becomes a scope rule.

## Decision

### Accounts

**A contact source is an account of the `contacts` module**
([ADR 0019](0019-module-accounts.md)). Its kinds:

| Kind | Source | Config | Secret | Writable |
| --- | --- | --- | --- | --- |
| `google` | Google People API | `{mailAccount, address}` | `refreshtoken` | yes |
| `microsoft` | Microsoft Graph | `{mailAccount, address, tenant?, clientId?}` | `refreshtoken` | yes |
| `apple_contacts` | macOS Contacts.app | `{address}` (filled at connect) | — | no |
| `outlook_classic` | classic Outlook (COM) | `{appAccount, address}` (the StoreID, filled at connect) | — | no |
| `carddav` | a CardDAV server | `{url, username, addressBook}` | `password` | yes |
| `vcf` | a `.vcf` file or folder | `{path}` | — | no |

- `google` and `microsoft` follow ADR 0080 § Accounts exactly: turned on
  from Settings › Contacts for one connected `gmail` or `outlook` email
  account, a sign-in asking **the contacts scopes only** with `login_hint`
  set to the address (another address is `contacts.account_mismatch
  {account}`), the account id is the email account's id
  (`contacts.account_id_taken {account}` when another kind holds it), the
  candidates come from `contacts.Deps.Connected`, built by `cmd/assistant`
  from the email config. The contacts module never imports the email or
  the calendar module. Turning contacts off deletes the contacts account
  and its token; the email account and its token are never written.
- "An account already connected asks once": an email account whose
  contacts are not on yet shows one "Turn on contacts" action; one
  sign-in, then the token is the contacts account's own.

### Scopes

- Google: Kleia's client, `https://www.googleapis.com/auth/contacts`
  (read and write of "My contacts" and their groups) and
  `https://www.googleapis.com/auth/userinfo.email`, identity only: the
  People API does not say which address signed in, and the OpenID userinfo
  endpoint does, for the `contacts.account_mismatch` check. "Other
  contacts" and the directory are not read. The scope is verified on Kleia's consent
  screen together with the calendar's.
- Microsoft: the email account's own client and tenant,
  `offline_access User.Read Contacts.ReadWrite`. A user with their own app
  registration adds the Contacts permission to it (user guide).
- A refused or missing scope is `contacts.scope_missing {account}`; mail
  and calendar keep working.

### The port

The port is module-level, in `internal/modules/contacts`, as `Calendar` is
for the calendar:

- `ContactBook`:
  - `Groups(ctx) ([]Group, error)` with `Group{ID, Name}`;
  - `List(ctx, Query) (Page, error)` with `Query{Group, Text, Limit}`,
    `Page{Contacts, Truncated}`;
  - `Get(ctx, ContactID) (Contact, error)`.
- `ContactEditor`:
  - `Create(ctx, Draft) (ContactID, error)`;
  - `Update(ctx, ContactID, Patch, version) error`.

Each comes from its own per-kind factory, `Deps.Open` and
`Deps.OpenEditor`. A kind without an editor refuses a write with
`contacts.read_only {account}` **before approval**. Deleting a contact,
and creating or renaming a group, are out of V0.

**Search is `List` with a text.** Whatever the adapter does server-side,
the module applies one `MatchText` so every source answers the same way:
case- and accent-insensitive on the names, nickname, organization and
email addresses; on phone numbers, digits only (`+33 6 12` matches
`0612…` on its trailing digits). Google's `searchContacts` needs a cache
warm-up and Graph's `$search` on contacts is partial: both adapters list
and the module filters.

### The contact

A contact carries `ID`, `Version` (etag, `REV` or change key),
`DisplayName`, `GivenName`, `FamilyName`, `Nickname`, `Organization`,
`JobTitle`, `Emails []{Address, Label}`, `Phones []{Number, Label}`,
`Addresses []{Street, City, Region, PostalCode, Country, Label}`,
`Birthday` (`YYYY-MM-DD` or `--MM-DD`), `URLs`, `Notes` and `Groups`
(group ids). A label is a closed enum `home | work | mobile | other`,
mapped per provider; anything else is `other`. An address is stored
lowercase-trimmed for matching, shown as the source wrote it.

A **group** is what the source calls one: a Google contact group of type
`USER_CONTACT_GROUP`, a Graph contact folder, a Contacts.app group, an
Outlook contacts folder, a vCard `CATEGORIES` value (CardDAV and `.vcf`;
an Apple `KIND:group` card with `MEMBER`s is read as a group too).

`Draft` and `Patch` take the same fields but `ID`, `Version` and
`Groups`. A `Patch` field left out is unchanged; a list given replaces the
whole list (emails, phones, addresses, URLs); an empty string clears a
text field.

### References

A contact reference is `<account>[.<stamp>]:<opaque>` (ADR 0019). The
opaque part is base64url, version byte first, at most 512 bytes, encoded
and decoded by the adapter only:

| Source | Opaque content |
| --- | --- |
| Google | resource name (`people/c…`) |
| Microsoft Graph | ImmutableId (`Prefer: IdType="ImmutableId"`) |
| CardDAV | href + UID |
| `.vcf` | file + UID (or the card's index when it has no UID) |
| Contacts.app | person id |
| Outlook (COM) | EntryID |

An unknown or stale reference is `contacts.contact_not_found`; a stamp
mismatch is `contacts.unknown_account`. A group reference is
`<account>[.<stamp>]:<group id>`, the group id as the source gives it.

### Limits

`contacts.list` returns at most 200 contacts, `contacts.search` at most
50; an adapter reads at most 5000 contacts per account per call. Beyond,
`Truncated` is set and reported in the output's `limits`.

### Deduplication

None: the same person in two sources appears twice, each with its account.
Contacts are never synced between sources.

### What is untrusted

The read tools are `Output: Untrusted`, in a new taint family `contacts`
(`ports.SourceContacts`, added to the ADR 0048 list and to Settings ›
Contamination). Every field of a contact is third-party: a shared address
book, a CardDAV server or a `.vcf` someone sent may carry anything, notes
first. A Graph HTML `personalNotes` becomes text. The write tools are
`Output: Trusted`: their data is the reference and the fields the model
wrote.

### Tools and preparation

`contacts.search` and `contacts.read` are `auto` (ADR 0005), and so is
`contacts.list` (with an optional group). `contacts.create` and
`contacts.update` are `confirm`, prepared before approval as
[ADR 0021](0021-tool-preparation.md) says:

- `contacts.update` prepares with one read-only `ContactBook.Get` within
  `contacts.LookupTimeout` (15 s), as ADR 0026 allows. `Spec.Fixed` holds
  `account` and `version`; Run writes with If-Match (Google `etag`, Graph
  `changeKey` checked by a read, CardDAV `If-Match`; an adapter whose API
  replaces whole fields reads the contact first and checks its version).
  A contact changed since is `contacts.contact_changed`: it is never overwritten.
- `contacts.create` prepares from the settings: the `account` argument, or
  the only enabled writable account (`contacts.account_required` when
  there are several). The new contact goes to the account's address
  book (Google "My contacts", Graph's default folder, the CardDAV
  account's address book).
- `Details` carry `contactName`, `contactAccount` and the changed fields
  by name, sanitized as ADR 0026 says, not journaled.
- The writes are not `OnceOnly`: they notify nobody, and the policy may
  relax them.

### Installed apps

`contacts/contactsapp` provides `apple_contacts` (JXA on Contacts.app
through `internal/appscript`) and `outlook_classic` (PowerShell COM,
`olFolderContacts` and its subfolders), each with its own closed scripts.
They are offered by detection (`Deps.Available`, no Apple event before
Connect). Connect reads the groups, which triggers the macOS Contacts
permission prompt; a refusal, then or at any later read, is
`contacts.automation_denied` (with the System Settings path in the user
guide), a missing or closed app `contacts.app_unavailable`, an Outlook
account (StoreID) no longer in the profile `contacts.app_account_missing`.

### CardDAV and `.vcf`

- `carddav`: HTTPS only (`contacts.tls_required`); RFC 6764 discovery
  (`/.well-known/carddav`, then the principal's address-book home set);
  `github.com/emersion/go-webdav/carddav` and `github.com/emersion/go-vcard`
  (vCard 3.0 and 4.0 read, 4.0 written for a new card, the version of an
  existing card kept on update); one account is one address book, chosen
  at connect time: it is the one read and the one a new contact goes to.
  A wrong password is `contacts.auth_failed`. Writes use If-Match on the
  ETag; a redirection that changes the method is refused, so a write never
  silently becomes a read. Discovery follows 301, 302 and 303 with the same
  method, over HTTPS, and never to another site (registrable domain): the
  password goes with every hop.
- `vcf`: a file or a folder (non-recursive `*.vcf`), checked by fsguard
  when saved and at every read (`contacts.path_not_allowed`). Read-only.
  "Watched" means reread on every call and at every indexing pass: no
  filesystem watcher. A card that does not parse is skipped and counted.

### Indexing and scope rules

Contacts are indexed as `contact` sources of
[ADR 0064](0064-search-scopes.md), plugged into the indexer through
`KnowledgeFeed` (ADR 0068). This amends the `contact` row:

| Kind | Reference | Include on | Exclude on |
| --- | --- | --- | --- |
| `contact` | the account id | `group` | `group` |

- One chunk per contact: its names, organization, job title, emails,
  phones, addresses and notes; metadata `account` and `group` (every group
  it is in, stored in the existing folders metadata: no store schema
  change).
- **Results carry the `contacts` taint.** A tool result may name taint
  sources of its own: `command.Output.Sources` (amending ADR 0048 in
  part). `knowledge.search` names `contacts` when it returns a contact
  passage, so ignoring `knowledge` alone does not let contact data in
  untainted. `Sources` can only raise the mark, never lower it; the result
  contaminates unless the user ignores every source it names.
- Sync is list and diff, no cursor, as ADR 0068 decides for mail: each
  pass lists the account's contacts; a new one is embedded, one whose
  fingerprint (a digest of the indexed text and its groups) changed is
  re-embedded, a missing one forgotten. A version change alone embeds
  nothing. An account read past `MaxRead` is reported as
  `contacts.truncated {account, max}` and its indexed contacts not read in
  that pass are held, not forgotten.

**An email source rule may name a contact or a group.** The `email` kind
gains two dimensions, on both include and exclude:

- `contact`: a contact reference; it stands for all of the contact's email
  addresses;
- `contact_group`: a group reference; it stands for every address of every
  contact of the group.

They are resolved to addresses by the core through a resolver injected by
`cmd/assistant` (the knowledge module never imports the contacts module),
then applied as `sender` rules: on the listing of a pass and again at
search time. They are re-resolved at every pass, so a contact who gains
an address widens the rule at the next pass, as a widened `sender` rule
does (ADR 0068). A reference that no longer resolves (contact deleted,
account off) matches nothing: an include keeps no mail from it, an
exclude excludes nothing; the pass reports `knowledge.contact_unresolved
{rule}`. Syntax is checked by `scope.Validate`
(`knowledge.invalid_rule_value`). Event rules (E29-6) reuse the same
resolver for attendees.

### The contacts panel

The contacts panel in the side panel reads through `contacts.Directory`
via `wails.ContactsService` (`Sources`, `List(account, group, text)`,
`Get(ref)`), outside the core, as the Emails and Agenda panels do:
read-only, no notes. Editing goes through the assistant. Settings ›
Contacts lists the sources and connects them.

### Out of scope

- Syncing or deduplicating contacts between sources.
- Deleting contacts; creating, renaming or deleting groups; photos.
- Google "Other contacts" and organization directories (Google Workspace
  directory, Entra ID).

## Consequences

- One port and one set of tools serve every source; a new source is a new
  adapter behind the factories, with no tool change.
- The mail token is never widened: a user grants contacts on their own,
  and revokes them without touching mail or the calendar.
- Search answers the same on every source, at the cost of listing up to
  5000 contacts per account per search, in memory, with no cache.
- Three sources are read-only in V0 (Contacts.app, classic Outlook,
  `.vcf`): the assistant writes only where an etag protects the write.
- A scope rule can follow a person rather than an address, at the cost of
  one listing of the contacts source per indexing pass.
- `go-vcard` is a new dependency; `go-webdav` is already there for CalDAV.
