# Semantic search

With semantic search, the assistant searches your own notes and documents by
meaning, not only by keyword: asking “what did we decide about the budget?”
finds the paragraph about “the quarterly figures”, in French as well as in
English. You choose what is indexed; nothing else is ever read.

## Choose what is indexed

Open **Settings › Semantic search**. What you index is grouped into
**search scopes**: a scope has a name and holds files, folders, your notes,
your past conversations and your memory. Kleia starts with one scope,
**Default**, the one the assistant searches.

In a scope, click **Add files or folders** and pick one or more files and
folders in the window that opens. Kleia indexes them in the background;
each one shows how many files and passages it holds, or **Not found** when
it no longer exists.

Plain-text files are read up to 2 MB each:

- text and markup: `.md`, `.markdown`, `.txt`, `.text`, `.rst`, `.adoc`,
  `.org`, `.tex`, `.log`;
- data and configuration: `.csv`, `.tsv`, `.json`, `.jsonl`, `.yaml`,
  `.yml`, `.toml`, `.xml`, `.ini`, `.cfg`, `.conf`;
- source code: `.go`, `.py`, `.js`, `.ts`, `.java`, `.c`, `.cpp`, `.rs`,
  `.sh`, `.sql` and the other common languages.

A file that is not text (not UTF-8) is skipped, whatever its name. HTML
pages are not indexed, nor are `.env` files and keys, nor any other kind of
file. Inside a folder, hidden folders (`.git`…) and Kleia's own folders are
skipped.

Kleia notices a change within a few minutes and indexes only the files whose
content changed. Indexing resumes where it stopped after a restart.

### PDF and Office documents

PDF, Word, Excel and PowerPoint documents (`.pdf`, `.docx`, `.xlsx`,
`.pptx`) are indexed too, and so are their LibreOffice (OpenDocument)
counterparts: text documents, spreadsheets and presentations (`.odt`,
`.ods`, `.odp`), read and limited like the Office documents. Old Office
formats (`.doc`, `.xls`, `.ppt`) are not: save them again in the newer
format.

Kleia has no document reader of its own: it reads a document's text through
the modules you chose in **Settings › Documents**, as it does for an
attached document (see [Documents](documents.md)). A document no module reads
is not indexed. A module on another computer receives a document only if
you consented to it in **Settings › Documents**: the same consent as for
attachments, which says that the documents of your indexed folders are sent
too. Without it, Kleia tries the next module of the type, and never sends
the document there.

A document is read again only when its content changes. In a PDF, each
passage keeps its page: a passage never spans two pages, and the assistant
sees the page of each result.

Documents have their own limits: 32 MB per document, checked before
anything is read or sent, and 4 MB of text read from it. A document over a
limit is not indexed at all, never in part. The limits are the keys
`max_document_mib` and `max_extracted_text_mib` of the `knowledge` section
of the configuration file.

### EPUB books

EPUB books (`.epub`) are indexed too, read, consented and limited like the
other documents through **Settings › Documents**, under the type
**E-books**: the [Kleia toolkit](toolkit.md) converts them. In a book, each passage keeps its
chapter: a passage never spans two chapters, and the assistant sees the
chapter's title with each result. A book protected by DRM is never sent:
it is listed under **Not indexed**, as protected. MOBI and AZW books are
not read.

If your document lists were saved before this version, the type **E-books**
has no module yet: add one, or click **Use the Kleia toolkit**.

### Not indexed

A file that cannot be indexed does not stop the indexing: it is listed under
**Indexing**, in **Not indexed**, with its name and the reason: protected by
a password or by DRM, unreadable, over a limit, no text found (a scanned
PDF), or no module to read its type. Kleia does not try it again until it changes, or
until you change the modules or the consents in **Settings › Documents**,
or the toolkit's address;
it tries again after a restart. Other files that are not indexed, of a
format Kleia does not read, are not listed.

To stop indexing a file or a folder, click its bin. Kleia stops reading it
at once, even in the middle of indexing, and what it held is removed from
the index, unless another scope still holds it: the assistant can no longer
find it. A file you delete is removed from the index when Kleia notices the
change.

## Your notes

Your [notes](notes.md) can be searched by meaning too. In a scope, click
**Add the notes**: every note is indexed, its title and its text, and the
scope lists **Notes** with how many notes and passages the index holds. The
notes have no rule: a scope holds all of them or none.

The index follows your notes. A note you create or edit in Kleia, or that
the assistant writes, is indexed again right away; a note you delete leaves
the index at once. A note you edit by hand in its file is seen within a few
minutes. To stop searching your notes, click the bin of **Notes**.

If the search engine or the vector store is not on this computer, your
notes are sent there to be indexed: Kleia asks you to confirm first
(“Your notes leave for …”).

## Your past conversations

The assistant can find what you said together before, by meaning. In a
scope, click **Add the conversations**: every past conversation is
indexed, exchange by exchange — what you wrote and what the assistant
answered, never a tool result, an attachment or a summary — and the scope
lists **Conversations** with how many conversations and passages the index
holds. Each passage comes with the conversation it belongs to and its date.
The conversations have no rule: a scope holds all of them or none.

A conversation is indexed once it has been quiet for a few minutes, so a
conversation still going on is not indexed again at each message. A
conversation you delete leaves the index at once. A search never returns
the conversation it runs in. To stop searching your conversations, click
the bin of **Conversations**.

**Incognito conversations are never indexed**, whatever the
[incognito](incognito.md) switches. One exception: Kleia remembers that a
conversation was incognito only since this version. An incognito
conversation kept in your history (the **History** switch off) by an earlier
version is indexed like any other: delete it before you add your
conversations to a scope. A passage of a conversation that held
external content (a web page, an email) stays external content: the
conversation that reads it is marked as such too.

If the search engine or the vector store is not on this computer, your
conversations are sent there to be indexed: Kleia asks you to confirm first
(“Your conversations leave for …”).

## Your memory

What the assistant [remembers](memory.md) can be searched by meaning too,
where `memory.search` only matches its words. In a scope, click **Add the
memory**: every memory is indexed, dated by the day it was saved, and the
scope lists **Memory** with how many memories and passages the index holds.
The memory has no rule: a scope holds all of it or none.

The index follows the memory. A memory the assistant saves is indexed right
away; a memory you delete in **Settings › Modules and plugins › Memory**
leaves the index at once. To stop searching your memory, click the bin of
**Memory**.

If the search engine or the vector store is not on this computer, your
memories are sent there to be indexed: Kleia asks you to confirm first
(“Your memories leave for …”).

## Search scopes

A scope is a named set of sources, each with its **rules**: what it keeps
and what it leaves out. For a folder, a rule leaves out a folder or a file
inside it: click **Exclude a folder from …** next to the folder, and pick
what to leave out. The section lists it under the folder (“Except …”);
click **Include … again** to take it back.

- **Default** is the scope the assistant searches. It is marked as such and
  cannot be deleted; you can rename it.
- Type a name under the scopes and click **Create the scope** to make
  another one, for a project or a part of your life. Rename a scope with
  its pencil, delete it with its bin.
- A conversation searches the scope chosen in its panel, or, in a
  [project](projects.md#search-scope), the project's.
- A file is indexed **once**, whatever the number of scopes that hold it: a
  scope only limits what a search finds. Deleting a scope removes from the
  index what no other scope holds.

Files, folders, your notes, your past conversations, your memory,
[emails](#index-emails) and [contacts](#index-contacts) can be added
today; events come with their own module.

**The assistant never changes a scope.** It does not see your scopes, not
even their names: Kleia passes it the default scope as a limit, and the
assistant may only narrow a search inside it (to a kind of source, or a
range of dates), never search outside it.

## Index emails

A scope can also hold the mail of an email account: click **Add emails** in
the scope. In the dialog:

- **Account**: pick one of the accounts of
  [Settings › Modules › Emails](configuration.md#email-accounts). IMAP,
  Gmail and Outlook accounts can be indexed; the accounts of Apple Mail and
  classic Outlook are shown greyed with the reason.
- **Folders**: the folders of the account, read from its server. Check the
  ones to index; none checked indexes every folder but the trash and the
  spam (the folders the server marks as such, and the folders under them),
  so that a mail you delete is forgotten; check them to index them. For Gmail, the folders
  are its labels (`INBOX`, `SENT`, `SPAM`, `TRASH` and yours): a message
  under several labels is indexed once with all of them, and it is kept
  or left out by any of them. The labels that are a state rather than a
  place (`UNREAD`, `STARRED`, `IMPORTANT`) are not offered. With no label
  checked, every message is indexed except spam and trash. For Outlook,
  a child folder is shown with its path (`Projects/Kleia`) and is not part
  of its parent: check it too to index it.
- **Senders to include** and **Senders to exclude**: addresses
  (`ana@example.com`) or whole domains (`@newsletter.example.com`),
  separated by commas. With senders to include, only their mail is kept; a
  sender to exclude is never read, even when included. A value that is not
  an address nor an `@domain` is shown in red and blocks the save.
- **Since**: the date the oldest mail kept was sent. It starts at 12 months
  ago; **Last 3 months**, **Last 6 months** and **Last 12 months** write the
  matching date, which then stays fixed. **All the mail**, or an empty
  field, keeps every date.
- **Contacts and groups to include** and **Contacts and groups to
  exclude** (when the contacts of an account are on, see
  [Contacts](#index-contacts)): type at least two letters of a name, an
  address or a group name, and pick the contact or the group in the list. A contact stands for all
  of its addresses, a group for the addresses of all of its contacts, as
  if you had typed them as senders; they add to the senders above. Kleia
  reads them again at every indexing pass: a contact who gains an address
  widens the rule at the next pass. A contact or a group that no longer
  exists, or whose contacts were turned off, keeps no mail when included
  and excludes nothing when excluded; the source then says so (“A contact
  or a group named by a rule of “work” no longer exists, or its contacts
  are off: that rule keeps no email.”), and the dialog shows it as
  **Contact or group not found**: remove it, or pick another one. While
  the dialog reads the names, a rule shows **Reading the contact…**; when
  its account cannot be read right now (offline, a sign-in to renew), it
  shows **Contact or group (its account can’t be read right now)**: the
  rule still exists, keep it.

Click **Save**: indexing starts at once. The source shows the account, its
folders and its date; its pencil opens the same dialog to change the
rules, its bin removes it. An account is indexed once, whatever the number of sources that use
it, and each source of that account shows its progress (“1,240 / 8,300
emails”, or “1,240 emails” while the total is not known yet). When the
account fails, the source shows why (“The mail server of “work” refused
the credentials.”) with **Reconnect**, which opens the account in
**Settings › Modules › Emails**: what was already indexed of it stays
searchable until the next pass that reaches the server.

Kleia only reads: it never marks a mail as read, moves nor deletes one. The
index follows the mailbox at each pass: a mail you delete (moved to the
trash, unless the source checks the trash), or move out of the folders,
senders or dates of the source, is forgotten at the next pass,
as is the mail of a source you remove, unless another source keeps it,
and the mail of an account you remove from the settings.

**What leaves this computer.** The content of each indexed email, its
subject, sender and text, is sent to the search engine and stored in the
vector store, like the content of your files. When the engine is a provider
on another computer, or the store is a Qdrant server or the Kleia toolkit on
another computer not marked trusted, saving an email source asks you first and names where
the mail goes (“The content of your indexed emails is sent to openai.”);
**Cancel** saves nothing. A document module on another computer that you
already allowed to read your documents (see
[Documents](documents.md#documents-that-leave-this-computer)) is named too, since it reads
the attachments (“The attachments of your indexed emails are sent to …,
which reads your documents.”). This is asked again for every email source
you add. With an engine, a store and document modules on this computer, or
trusted, nothing is asked. Changing the engine or the store says so for your emails too.

### Attachments

The attachments of an indexed mail are indexed too: a search finds the
words of a PDF attached to a mail, and the result names that mail, its
account, folders, sender and date, as if the text were the mail's. An
attachment is read like a document of an indexed folder (see
[PDF and Office documents](#pdf-and-office-documents)): through the modules
of **Settings › Documents**, and by a module on another computer only if
you consented to it there; the consent says that the attachments of your
indexed emails are sent too. Plain-text attachments (`.txt`, `.md`,
`.csv`…) are read as they are. An image shown inside a mail is not an
attachment. The attachments of a mail that a rule leaves out are never
read, and they are forgotten with their mail.

Two limits bound what is fetched, without a setting on screen: an
attachment over 10 MB, judged on the size the server announces before
anything is downloaded, and an attachment of a format left out are never
downloaded. To change them, edit `config.yaml`:

```yaml
knowledge:
  email_attachments:
    max_mib: 20
    types: [pdf, docx, txt]
```

`types` holds extensions without their dot; by default every format the
file index reads. An attachment over the size, of a format left out, that
no module reads, or whose text cannot be read (protected by a password, a
scan with no text) is skipped and counted: the source shows it next to its
progress (“1,240 / 8,300 emails · 3 attachments skipped”), and one that
could not be read is listed under [Not indexed](#not-indexed) too. A
skipped attachment is tried again when you change the modules, the
consents or these limits, or after a restart.

## Index contacts

A scope can also hold the contacts of a contacts account (a Gmail or
Outlook account whose contacts are on in **Settings › Contacts**, the
contacts of an app of this computer, a CardDAV server or a `.vcf` file or
folder, see [CardDAV and .vcf](carddav-vcf.md)): click **Add contacts** in the scope.
In the dialog, pick the **Account**, then, if you wish, **Groups to
include** (none checked: every contact) and **Groups to leave out**. Click
**Save**: indexing starts at once.

Each contact is indexed as one passage: its names, organization, job
title, emails, phones, postal addresses and notes (not its birthday nor
its web pages). The source shows the account and the groups it keeps, and
the progress of its account (“120 / 340 contacts”); its pencil changes the
groups, its bin removes it. At each pass, Kleia lists the contacts of the
account again: a new contact is indexed, a changed one indexed again, and
one you delete, or move out of the groups, is forgotten. When the account
cannot be reached, what was indexed of it stays searchable until the next
pass that reaches it.

A passage of a contact found by a search is third-party content: it
taints the conversation as the source **Contacts** of
[Settings › Contamination](external-content.md), even if you chose that
the semantic search itself no longer does. What leaves this computer is
asked as for emails: with a search engine or a store on another computer,
saving a contact source names where the contacts go (“The content of your
indexed contacts is sent to openai.”).

## Follow the indexing

The **Indexing** block shows how many files are up to date, the file
being read, and the files that could not be indexed
([Not indexed](#not-indexed)). If indexing stops, the reason is shown (a
provider that refuses its key, a search engine or a document module that is
not answering…); it starts again by itself
a few minutes later, or as soon as you change the settings.

## The search engine

Kleia has no search engine of its own: it does not download a model nor
run one. Until you choose an engine, **No embedder** is selected and
semantic search is off: nothing is indexed, and the assistant's search tells
it no engine is chosen. If indexing stops with “No embedding engine is
chosen”, choose one here.

Choose **With a provider**: an OpenAI, OpenRouter, LM Studio
or Ollama provider you configured in **Model providers**, with the name of
its embedding model and the size of its vectors. With a provider whose
address is not on this computer (OpenAI, OpenRouter, a server on your
network), the content of every indexed file is sent to it: the section
warns you before you confirm, and Kleia keeps the date of your consent with
the choice. A provider at `localhost`, `127.0.0.1` or `::1`, or one you
marked `trusted: true` in the configuration file, is treated as this
computer (see [Transcription](configuration.md#transcription)).

Click **Test** to check a model before you choose it: Kleia sends it one
short text and shows the size of its vectors (“This model gives vectors of
1536 values.”). If you left the size empty, it is filled in for you; if the
size you gave differs, or the model answers without a vector (it is not an
embedding model), the section says so. Testing saves nothing.

To keep everything on this computer, run the
[Kleia toolkit](toolkit.md), or LM Studio or Ollama, and choose it here.

Changing the engine indexes everything again, because the results of two
engines cannot be compared. An index built by the engine that earlier
versions of Kleia embedded is indexed again the same way as soon as you
choose an engine. Kleia asks you to confirm first; searches find
less until it is done.

## The vector store

The vector store is where the index lives. By default it is **On this
computer**, in Kleia's folder. You can choose **Qdrant** instead: a Qdrant
server (version 1.10 or later) you host or rent. Give its **Address**
(`http://` or `https://`): its gRPC address, port 6334 when none is given,
not the REST port 6333 (details in
[Configuration](configuration.md#semantic-search)); its **API key** if it has one, and a
**Collection** (empty: `kleia`). Use one collection per computer: each pass
forgets from the collection the files and emails that are not this
computer's sources, so two computers writing the same collection undo each
other's work. The key is kept in the system keychain, never in the configuration
file, and is sent only to the address it was typed for: after you change
the server's address, type the key again. Leave the field empty to keep the
saved key.

Click **Test the connection** to check the server before you choose it:
Kleia reads its version, checks the key, and checks that the collection, if
it already exists, is Kleia's (“Connected to the server.”). The test never
creates nor deletes anything; Kleia never deletes a collection that is not
its own, so choose another name if the section says the collection belongs
to another tool. Testing saves nothing.

A server on another computer receives the content of every indexed file:
the confirmation says so (“The content of your indexed files is sent to
qdrant.example.com.”), and confirming is your consent, kept with its date
while you keep the same server and collection. A server on this computer
(`localhost`, `127.0.0.1`, `::1`) needs no consent, nor does one you mark
**Trusted server**, a server of your own network for instance. Only the
files and emails you chose are indexed: nothing written in incognito
reaches the store.

You can also choose **Kleia toolkit**: the index lives with the
[Kleia toolkit](toolkit.md#the-semantic-index), when its gateway hosts one.
There is no address, key or collection to give: the section shows the
toolkit's address ("Uses the Kleia toolkit at …"), changed in **Settings ›
Kleia toolkit**. The toolkit keeps one index per computer: Kleia searches
only this computer's index (its id is not a credential, see
[the Kleia toolkit](toolkit.md#the-semantic-index)). **Test the connection** asks
the toolkit to check its index, reading only; a toolkit that hosts none
says so ("This Kleia toolkit does not host a semantic index."). A toolkit
on another computer, not marked trusted, receives the content of every
indexed file: the confirmation says so, and confirming is your consent. A
new toolkit address withdraws it, as for the toolkit's other capabilities.

Changing the store indexes everything again into the new one, which starts
empty; the previous store is left as it is, so switching back only indexes
what changed since. If the server stops answering or refuses the key, the
reason is shown with the store and the search fails: Kleia never searches
the index of this computer instead.

## How the assistant uses it

The assistant calls the `knowledge.search` tool when your files may help.
It runs on its own, without asking you, because it only reads what you
chose to index, and only in the default scope. Each result is a passage
with the source it comes from, and its page in a PDF or its chapter in a
book; expand the tool block to read them.

The passages are content of files, which anyone may have written: once the
assistant has read them, the conversation is marked as containing external
content, and every action with an effect asks you first. See
[External content](external-content.md).

You can turn the tool off in **Settings › Modules and plugins › Semantic search**, or
change its rule in **Permissions**.
