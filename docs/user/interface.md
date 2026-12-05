# The window

Kleia's window has three columns.

- **The sidebar**, on the left: the notification bell, the button to start a
  new conversation, the search field, your conversations, the modules
  (Tasks, Notes, Emails, Files, Web search), and at the bottom
  Costs, Settings and Help.
- **The conversation**, in the centre: what you write to the assistant and
  its answers.
- **The side panel**, on the right: the module (for example your
  [tasks](tasks.md#the-tasks-panel) or your
  [notes](notes.md#the-notes-panel)), the help you opened, or the
  settings of the open conversation (see
  [Conversation settings](conversation.md)). Drag
  its left edge to resize it; close it with the cross in its header and
  reopen it with the "Side panel" button of the conversation header. It never
  covers the conversation.

The window follows the light or dark theme of your system, and its language
(see [Configuration](configuration.md#interface-language)).

## Conversations

The sidebar lists your conversations: **Pinned** first, then **Recent**,
with the time of the last message (or the day: yesterday, Mon…). The open
conversation is highlighted.

- **New conversation**: the **+** button at the top of the sidebar. While
  the open conversation is still empty, **+** keeps it instead of adding
  another empty one.
- **Search**: click "Search" or press ⌘K (Ctrl+K) and type; titles and
  messages are searched. Choose a result to open it.
- **Title**: a new conversation is named after the first line of your first
  message. With **Title my conversations** on
  ([light model](configuration.md#light-model)), the light model gives it a
  short title, in the language of your message, once the first reply has
  arrived. A title you chose with **Rename** is never replaced.
- **Pin, rename, delete**: hover a conversation and open its **…** menu.
  **Delete** asks you to confirm, then deletes the conversation, its
  messages and its attachments for good. If a reply is still being written
  in it, it is stopped first. Deleting the open conversation takes you back
  to an empty chat.
- **Export**, in the same **…** menu: saves the whole conversation as one
  Markdown file, where you choose in the save dialog. The dialog opens in
  your first allowed folder, with the title as the file name, and the file
  must stay inside your allowed folders (see [Files](files.md)). The file
  has a **User** or **Assistant** heading per turn, the text of the
  messages, one line per action of the assistant, the attachments by their
  name, and a line for an answer that failed. Choosing the place is your
  approval: Kleia does not ask a second time, but the export is still
  refused if your permission rules forbid writing files, and it is recorded
  in the journal as your own action. An incognito conversation can be
  exported too: the file you save is yours to keep.
- **Fork from here**, under an answer of the assistant: makes a copy of the
  conversation to try another direction (see
  [Forking a conversation](#forking-a-conversation)).
- A shield icon next to a title means the conversation contains external
  content (see [External content](external-content.md)).

If creating, pinning, renaming or deleting a conversation fails, a message in
the bottom-right corner says why.

## Writing to the assistant

Write in the field at the bottom of the conversation and press Enter
(Shift+Enter for a new line). If no conversation is open, one is created; its
title is the first line of your message. The answer is displayed as it is
written.

- **Suggested next message**: with **Suggest my next message** on
  ([light model](configuration.md#light-model)), once an answer has ended the
  empty field may show, in grey, the message you are likely to write next,
  with a **Tab** hint. Press Tab to type it in (Undo takes it back), edit it
  if you like, then press Enter to send it: it is never sent on its own. The
  first character you type hides it until the next answer.

To attach files, click the paperclip button (**Attach files**) under the
field, or reach it with Tab and press Enter: your system's file dialog opens,
and you can pick several files at once. Each file appears above the field as
a chip, with a thumbnail for an image or an icon for its kind, its name and
its size. A chip shows a spinner while Kleia copies the file. A file Kleia
refuses (an unsupported type, a file over a limit, too many files for one
message: see [Attachment limits](configuration.md#attachment-limits)) shows
why on its own chip; the other files stay attached. **Remove** (the cross on
a chip) takes a file off the message before you send it.

You can also drag files from Finder, Explorer or your file manager onto the
Kleia window while a conversation is shown: a dashed frame reads **Drop
files to attach them** over the conversation, and the files you drop join
the field as chips, exactly as if you had picked them, with the same limits
and refusals. A folder is refused with a message; drop the files it holds
instead. Dropping never sends anything, even while the assistant is
answering: the files wait in the field until you send your next message. On
an empty conversation, the conversation is created when you send. Dragging
text or a link inside Kleia shows no frame, and dropping files on another
screen, such as the settings, does nothing.

You can paste, too (Cmd+V on macOS, Ctrl+V elsewhere, or **Paste** in the
Edit menu) into the field:

- an image of the clipboard, a screenshot for example, is attached as a
  PNG named after the time you paste it, "Pasted image 14:05.png"; several
  images pasted at once are numbered, "Pasted image 14:05 (2).png";
- files you copied in Finder, Explorer or your file manager are attached
  under their names, with the same limits and refusals as files you pick;
- a text longer than 5,000 characters (the `paste_text_chars` setting of
  [Attachment limits](configuration.md#attachment-limits)) is attached as
  the text file "Pasted text.txt" instead of filling the field. Its chip
  has a **Paste as text** button that removes the file and types the text
  in the field, where the cursor was (at the end if you never placed it).
  A shorter text pastes in the field as usual.

When you paste an image together with some text, the image is attached
and the text follows the same rule. Cells copied from a spreadsheet, or
text copied from a document (Numbers, Excel, Word, Pages…), paste as their
text, without the picture of them those applications add. Pasted files show
a spinner at once and **Send** waits for them; a file over the per-file
limit is refused without being read. Text Kleia types in for you (the text
beside a pasted image, **Paste as text**) can be undone with Cmd+Z
(Ctrl+Z). Two files of one message never share a
name: a second pasted text is "Pasted text (2).txt". Kleia only reads the
clipboard when you paste: it never looks at it on its own.

Kleia takes PNG, JPEG, WebP and GIF images (only the first frame of an
animated GIF is sent). On macOS, a HEIC or HEIF photo (an iPhone photo, for
one) is converted to JPEG when you attach it, and named with `.jpg`; on other
systems it is refused. An image so large Kleia cannot open it safely (more
than 40 million pixels) is refused when you attach it. Before an image goes
to the model, Kleia turns it the right way up, shrinks it to the size the
model takes, and removes its metadata (the place it was taken, the device):
the model never receives them, and the file you attached stays as it was.
The model sees each image after its file name, so you can talk about
"holiday.jpg". A message with more images than the model takes at once, or
images too large together, is refused, and nothing is sent. When a long
conversation holds more images than the model takes in one request, the
oldest reach it as their file name only, and a notice in the thread says
which.

Kleia also takes text, code and data files: plain text, Markdown, source
code, CSV and TSV, JSON, YAML, XML, HTML (sent as its source, never
displayed as a page) and logs, coloured ones included, in UTF-8, UTF-16
or Windows-1252. Every
model reads them, local ones included: the model receives the content of
the file, marked with its name. Their chip and card show their number of
lines. A file holding binary data instead of text is refused when you
attach it.

Kleia takes PDF documents too. Their chip and card show their number of
pages. A model that reads PDFs itself (Claude, and the models of other
providers that say they do, see
[Images and PDF documents a model reads](configuration.md#images-and-pdf-documents-a-model-reads))
receives the document. Any other model, local ones included, receives its
text, read by the Kleia toolkit (see
[Documents](documents.md)), page by page, each page marked with its
number; a page without text (a scanned page) is marked as such. A
PDF that is only scanned pages has no text to extract: its chip warns "This
PDF contains no selectable text" while the selected model does not read
PDFs, and **Send** stays disabled until you remove it or choose a model that
reads PDFs (reading the text of scans is planned). A PDF protected by a
password is refused when you attach it, and so is a PDF of more pages than
the limit of [Attachment limits](configuration.md#attachment-limits). When a
conversation holds more PDF pages than the model reads in one request, the
oldest PDFs reach it as their extracted text, and a notice in the thread
says which.

Kleia takes office documents too: Word (.docx), Excel (.xlsx), PowerPoint
(.pptx) and their OpenDocument equivalents (.odt, .ods, .odp). No office
suite is needed: the Kleia toolkit (see [Documents](documents.md)) reads
their text, and every model, local ones included, receives it, marked with
the file's name. Without the toolkit, an Office document is refused when you
attach it. A document keeps its headings, lists and tables as the toolkit
reads them. Nothing in a
document ever runs: files with macros (.docm,
.xlsm, .pptm, and OpenDocument files holding macros) are refused. A sheet longer than the row limit of
[Attachment limits](configuration.md#attachment-limits) reaches the model
cut, its header row and its first rows kept; the chip and the card say so,
for example "Sheet “Sales”: the model reads the first 1,000 of 5,000 rows".
The old formats (.doc, .xls, .ppt) are refused when you attach them: open
the file in its application, save it as .docx, .xlsx or .pptx, and attach
the new copy. So is a document protected by a password, or one Kleia
cannot read.

Kleia takes audio recordings and videos too: MP3, M4A, WAV, OGG, FLAC,
WebM, MP4 and MOV. No model receives the sound: the transcription provider
you chose, the Kleia toolkit or a third party, transcribes it (see
[Transcription](configuration.md#transcription)), and the model receives
the transcript, marked with the file's name, one line per stretch of
speech, each after its time ("[00:02:05] Let us
begin"). Of a video, only the sound is transcribed. The transcription starts
as soon as you attach the file: its chip shows its progress ("Transcribing…
40%") and a **Cancel** button, then the length of the file ("3:05") once it
is done. **Send** waits until every recording and video is transcribed, or
removed. A transcription that stops keeps its chip, with the reason: a file
longer than the duration limit of
[Attachment limits](configuration.md#attachment-limits) (60 minutes by
default), a file whose sound cannot be read (a damaged file, a video without
sound), a language the provider does not know. With no transcription
provider chosen, the chip says "No transcription provider is chosen.
Choose one in Settings › Transcription." **Retry** is there when trying
again can help: after **Cancel**, when the transcription could not run, or
once you have chosen a provider (see
[Transcription](configuration.md#transcription)). The transcript is kept with the conversation: reopening it, or
attaching the same file again, never transcribes it again. The card of a sent
recording or video shows its length and a **Show transcript** button, which
opens the transcript, line by line, read-only. A transcript is a text like
the others: too long to send whole, you choose what to send, as below.

A text file too long to send whole (over the text limit of
[Attachment limits](configuration.md#attachment-limits), or over what the
selected model can read at once), the text of a PDF too long for a model
that does not read PDFs, or the text of an office document too long, says
"Too long to send whole" on its chip,
and **Send** waits until you choose, with the buttons of the chip:

- **Send truncated** sends the beginning of the file, cut at the end of a
  line, and the model is told the rest is missing. The chip, then the card
  of the sent message, say so, for example "Truncated to 2,000 lines".
- **Summarize** has the file summarized, part by part, by your local model
  when one is configured, otherwise by the selected model. The chip first
  shows an estimate: the model and its provider, about how many input
  tokens, and the cost for a paid model ("cost unknown" for a model missing
  from the price grid); choose **Summarize** again to confirm, or **Back**.
  If your local model fails, the chip offers **Summarize with** the
  conversation's model, with its own estimate to confirm: Kleia never
  switches models without asking. While the
  summary is being made, the chip shows its progress ("Summarizing… 3/8")
  and a **Cancel** button. Once done, the chip says "Summarized"; the model
  receives the summary, marked as such, and the card of the sent message
  says "Summarized". The summary is kept with the conversation: reopening
  it, or attaching the same file again, never summarizes it again. A
  summary still being made when you remove the file or open another
  conversation is cancelled. Its cost shows in
  [Costs](#costs) like any other request.
- **Remove** takes the file off the message.

You can send attachments without any text. Sending empties the chips; if
the message cannot be sent, they stay, so you can try again or remove them.
The attachments belong to the conversation you write in: opening another
conversation or the settings removes them. A chip
may warn you instead: "This model can't read images" when the selected model
cannot see images, or "This PDF
contains no selectable text" for a scanned PDF and a model that only reads
the text of PDFs. **Send** stays disabled until you remove that
file or choose another model.

Before you send, Kleia estimates what the message will weigh with the
selected model. Each chip shows the tokens of its file, for example
"≈ 1,200 tokens", and the bar under the field shows the total of the
message, with its estimated cost for a paid model: "≈ 3,400 tokens ·
≈ $0.01" ("< $0.01" below a cent). The estimate follows the message as you
write it, the files you attach or remove, your choice on a file too long to
send whole, and the model you select. It is approximate: an image counts by
the rule of the model's provider on its size once shrunk for the model, a
text or the text of a document by its length (or the length of its summary
or of the part sent), a PDF the model reads itself by its pages. The cost is
the input cost of this message alone: the conversation sent with it and the
answer are billed too. A local model, or one missing from the price grid,
shows no cost. The usage under each answer still gives the real counts of
the provider. When the message and the conversation may not fit in what the
model can read at once (its context window), a warning reads "This message
may exceed the model's context window"; you can still send it.

Once sent, a message shows its attachments above its text. Images appear as
thumbnails: click one (or reach it with Tab and press Enter) to see the full
image, with its name; **Previous image** and **Next image**, or the Left and
Right arrow keys, go through the images of the same message, and Esc closes
the view without stopping the assistant. Other files appear as cards, with
the icon of their kind, their name, their size, and their page count, line
count or duration when Kleia knows it. A Markdown file (`.md`) also offers
**Read**, which shows it formatted inside Kleia by the
[reader](reading.md), with **Source** to see its text as is. **Open** opens a copy of the file, under its
original name, in the application your system uses for that kind of file;
the copies are deleted when you quit Kleia. When a file's name does not
match its content (a text file named `run.command`, for example), Kleia
adds the right extension (`run.command.txt`), so opening a file never runs
it as a program. **Save as…** asks where to save
the file, with its original name proposed; Kleia never saves into its own
folders. The attachments are shown again when you reopen the conversation;
one whose file Kleia no longer has reads "File no longer available", and
cannot be opened or saved.

While the assistant works, the bar under the field shows its current step
(for example "Step 2 · Reading file" while it runs a tool, "Step 3 ·
drafting" while it writes) and a **Stop** button: click it or press
Esc to stop at once. The steps already done are kept: an answer cut off
mid-sentence is not (see [When an answer fails](#when-an-answer-fails)).
Until it starts writing, the answer shows a pulsing star and a word that
changes every few seconds ("Thinking…", "Analysing…", "Pondering…").

While the answer is being written, the thread follows it as long as you stay
at the bottom. Scroll up to read and it stays where you are, with a **New
messages** button that takes you back down.

You can dictate instead of typing: click the microphone button
(**Dictate**) under the field, next to the paperclip. The composer shows
"Recording" and the time elapsed, for example "0:07", with a **Stop**
button of its own (**Stop dictation**, distinct from the assistant's).
Click **Stop**: Kleia transcribes what you said, by the same choice as
the recordings you attach, and types
it in the field where the cursor was, over the text you had selected,
after a space when needed. Nothing is sent: read it, change it, then send
it as any message, or undo it with Cmd+Z (Ctrl+Z). Press Esc to cancel a
dictation, while you speak or while Kleia transcribes it: nothing is typed
in, and the assistant goes on answering; a second Esc stops the assistant.
You can dictate while the assistant answers, one dictation at a time. A
dictation is as long as a recording may be (`max_audio_minutes`, 60
minutes by default, see [Attachment limits](configuration.md#attachment-limits)):
at the limit, the recording stops by itself, is transcribed, and the
composer says "Dictation stopped at the 60-minute limit". When nothing was
said, the composer says "No speech was heard" and types nothing in.
Opening another conversation cancels a dictation. The recording is
deleted once transcribed, and leaves your computer only for a
transcription provider you chose and accepted; Kleia uses the microphone
only while you dictate.

The first time, your system asks whether Kleia may use the microphone. If
you refused, the composer says where to allow it: on macOS, in System
Settings → Privacy & Security → Microphone, turn on Kleia; on Windows, in
Settings → Privacy & security → Microphone, allow desktop apps to use it;
on Linux, in the sound or privacy settings of your desktop. Then click
**Dictate** again. Without a microphone, or with one another application
holds, the composer says so. With no transcription provider chosen, the
composer says so as soon as you click **Dictate**, pointing to
**Settings › Transcription**, and nothing is recorded (see
[Transcription](configuration.md#transcription)).

### When an answer fails

An answer can fail: the model's provider returns an error, you stop the
assistant, or it reaches its limit of steps without a final answer. The
answer then shows why under it, for example "The model provider returned an
error.", or "Stopped." when you stopped it. This message is saved with the
conversation: you find it again when you reopen it.

When the model's provider fails, the message names it and the cause, with
what to do:

| Cause | What to do |
| --- | --- |
| The provider refused the API key, or no key is saved | **Open Settings › Providers and models** and save a valid key. No **Retry**: it would fail the same way. |
| The provider does not know the model, or its address is wrong | **Open Settings › Providers and models** and check the model and the address. No **Retry**. |
| The provider could not be reached | Check your connection, or start the local server (LM Studio, Ollama), then **Retry**. |
| The provider did not answer in time | Check your connection, or that its server is running, then **Retry**. |
| The provider is limiting requests | Wait the time it asked for, when it said, then **Retry**. |
| The conversation is too long for the model | Remove attachments, start a new conversation or choose a model with a larger context. |

Any other error of the provider reads "The model provider returned an
error." and offers **Retry**.

Kleia gives up on a provider it cannot connect to in time (ten seconds to
reach it, ten more to secure the connection), or that sends nothing for two
minutes, before its first word as between two parts of the answer: the answer then says the provider "did not answer in
time" and offers **Retry**. A long answer that keeps coming is never cut. A
local model loading for the first time can take longer than this: **Retry**
once it is loaded.

Under the last answer, a button resumes it where it stopped:

- **Retry**, after an error or a stop (except a refused key or an unknown
  model, see above);
- **Continue**, after the limit of steps ("The assistant stopped after 20
  steps without a final answer."): the assistant gets a fresh set of steps,
  on top of what it already did.

Resuming keeps the steps already done: a tool that already ran, a file
already read or an email already sent, is not run again, and its result
stays in the conversation. Text the assistant was writing when the answer
failed is dropped: only the part that was cut off is written again, the
steps already done stay. Kleia never retries by itself. An older failed
answer, followed by another message, stays shown with its error, with
nothing to resume.

### Editing a message

To correct a message you sent, click **Edit** (the pencil) under it. The
message turns into an editor holding its text: change it, then press
**Enter** or click **Send**. **Shift+Enter** starts a new line; **Escape** or
**Cancel** leaves the editor and keeps the message as it was.

Sending the edit removes everything that followed the message, replaces its
text and the assistant answers again, from that point: the model reads the
conversation up to the edited message, never what was removed. Only the text
changes: the message's attachments stay as they were. A skill you chose with
`/` for the message is not used again: choose it in a new message if you need
it. You can edit any of your messages, an older one or one whose answer
failed.

Actions the assistant already took are not undone: a file written, an email
sent or a tool that ran stays as it is. When tool calls follow the message,
the editor says so. The **Costs** screen keeps the cost of the answers you
replaced, and an **External content** banner stays, even when the content that
brought it is removed.

**Edit** is not offered while the assistant works: stop it first, or wait for
its answer.

### Forking a conversation

To try another direction without losing the conversation as it is, click
**Fork from here** (the branch icon) under an answer of the assistant. It is
offered on a finished answer only: not on your messages, not on an answer
that failed or stopped on a tool, and not while that answer is being
written.

Kleia makes a copy of the conversation up to that answer, titled after the
original, "Trip (fork)" for "Trip", and opens it at once. The copy holds the
messages up to there and keeps the model, the conversation's permission
rules, its instructions, its search scope and its incognito state: continue
it as you would the original, which stays as it was.

- The **External content** banner is shown in the copy whenever the original
  has it, even when you fork from before the content that brought it.
- Approvals you gave "for this session" are asked again in the copy.
- The scratchpad of the copy starts empty.
- The files the assistant wrote and your attachments are shared with the
  original, not duplicated: deleting the original keeps them for the copy.
  Changing a shared page in one conversation changes it in the other.
- A copy of an incognito conversation is incognito too, and is kept or
  discarded like its original: with the **History** switch on, it disappears
  when you turn incognito off.

## Notifications

The bell at the top of the sidebar shows how many actions wait for your
validation. Click it to open the notification centre: pending validations
(**Review** opens the conversation), budget alerts (**View costs**), and
other news. Filter on **Validations**, or **Mark all as read**.

When Kleia is in the background, a system notification tells you an action
is waiting; it never shows the content of the action. Click it to go back to
the conversation. System notifications can be turned off in the
configuration (`notifications: { native: false }`).

## External content banner

When a tool brings external content into a conversation (an email, a web
page), a banner appears under the conversation header: from then on, every
action asks for your validation. The banner stays, even when you reopen the
conversation. Its **Sources** link opens
[External content](external-content.md).

## Model and usage

The conversation header shows the model the conversation uses, always with
a badge: **Remote** or **Local · LM Studio**. **Local** marks a model that
costs nothing (a server at `localhost`, or a provider marked `local: true`).
Whether your content leaves your computer does not follow this badge: it
follows the provider's address and its `trusted` mark (see
[Transcription](configuration.md#transcription)). Click it to choose
another model, grouped by provider; the next message uses it. A new
conversation starts with the default model of the
[configuration](configuration.md). If the conversation holds images and you
switch to a model that can't read images, a notice in the thread tells you
once that this model gets only the file names of the earlier images. A
model that can't use tools answers without them: a notice in the thread
says so ("qwen3-8b can’t use tools: this answer comes without notes, files,
emails or any other action.") and links to **Open Settings › Providers and
models**, where you can choose another one.

With no model configured, the header reads **No model**, **Send** stays
disabled and the composer offers **Open Settings › Providers and models**.
A provider whose connection test failed still lets you send: the
conversation then shows the error the provider returned.

On the right, the conversation's usage: tokens and cost, in the currency of
your budget (US dollars by default). A local model costs nothing; a model
Kleia cannot price (see [Model prices](configuration.md#model-prices)) shows
"cost unknown".

Under each answer, a discreet line shows what it cost: input → output
tokens and the amount, for example "1,240 → 380 tokens · €0.02". When the
assistant called the model several times for one answer (to use tools),
the line shows the sum; click "2 model calls" to see each call. The calls of
a [sub-agent](sub-agents.md) are part of it, each named after the sub-agent
and its model: "Call 2, sub-agent research (gpt-5): 300 → 60 tokens ·
€0.01". The cost is
the one computed when the answer was written: changing the price grid later
does not change it. Answers written before this version show no cost line.

## Costs

**Costs**, at the bottom of the sidebar, shows the amount spent this month
next to it. Click it (or **View costs** on a budget alert) to open the costs
in the side panel, on the current month. The arrows next to the month go to
the previous or the next month; you cannot go past the current month.

For the month, the panel shows:

- **the total**: cost and tokens of every model call;
- **the budget**, on the current month only, when it is nearly reached
  (80% or more) or exceeded, for example "80% of the monthly budget
  reached — €16.00 of €20.00". A past month shows no budget line;
- **one bar per day**, today's in the accent colour;
- **the total of each provider**;
- **one row per conversation**, the most expensive first: its title, the
  model that cost the most and its provider, "+2" when it used two other
  models, its tokens and its cost. A conversation that no longer exists is
  shown as "Deleted conversation". The costs shown under its answers add up
  to its row.

Amounts are in the currency of your budget (US dollars by default). A model
call Kleia cannot price counts its tokens but shows "cost unknown"; the total
then reads "excludes usage with unknown cost (1)", with
the number of such model calls (an answer that used tools can make several). A month without any usage reads "No usage this
month".

## Emails

**Emails**, in the sidebar, opens your inbox in the side panel: the 50 most
recent messages of the inbox of every enabled account, merged newest first.
Each message shows its sender, its subject, its date and its account; an
unread message is marked **Unread**. The list is loaded when you open the
panel; **Refresh** loads it again.

Click a message to read it: its sender, recipients, date and account, its
attachments (name and size; they are not downloaded), then its content.
**Back** returns to the list. Reading a message in the panel never marks it
as read on the server, and never brings it into a conversation: to work on
an email with the assistant, ask it in a conversation.

An email is untrusted content. Its formatting is shown in a closed frame:
nothing in it runs, its links cannot be followed (hover one to see its
address), and remote content — images, styles, tracking pixels — is never
loaded. A message without formatting is shown as plain text.

When an account does not answer, a banner names it and the other accounts'
messages are listed. When no account answers, the panel says so; check your
connection and click **Refresh**. Without any email account, the panel tells
you to add one: see [Email accounts](configuration.md#email-accounts).

## Calendar

**Calendar**, in the sidebar, opens your agenda in the side panel: the
events of the next seven days from every calendar source turned on, grouped
by day. See [Calendar](calendar.md#the-calendar-panel).

## Contacts

**Contacts**, in the sidebar, opens your contacts in the side panel: the
contacts of every source turned on, sorted by name, with a search box and
an account and a group filter. Click a contact to open its card. See
[Contacts](contacts.md#the-contacts-panel).

## Questions from the assistant

When the assistant needs information only you have, it asks in the
conversation with a small form, under its answer, and waits. Fill it in and click
**Send**, or **Decline**; mistakes are shown under the field. Stopping the
assistant (Stop, Esc) cancels the question. A question never asks for a
password or a key.

A form can hold text, numbers, dates, switches and choices. It can also hold
lists you fill one entry at a time, groups of boxes when several answers are
allowed, and titled sections that group related fields. The assistant can
also choose how a field looks: a larger text area for a long answer, all the
options shown at once instead of a list, an example in an empty field, or the
order of the fields.

Some forms repeat a group of fields, one per person or item: click **Add**
for each new one, and the bin icon to remove one. Some fields only appear
once an earlier answer calls for them, such as a car plate once you ask for
parking.

In a conversation with external content, a warning reminds you the question
may come from that content: do not enter anything you would not share.

## Tool calls

Each action of the assistant appears in its answer as a block, where it
happened between the texts of the answer. The block reads as the action: a
verb and what it acts on, for example "Sent email · Q3 quote" or "Reading
file · notes/q3.md" (with "research → Sending email" when a sub-agent calls
it), then its status and how long it took. What it acts on comes from the
assistant's request, shown as plain text and cut after 80 characters.

A refused or failed action keeps the verb of what it was about to do and
says so: "Sending email · Q3 quote — refused". A tool Kleia does not know
itself, from an [MCP server](mcp.md) for example, reads by its
name: "Used tool github.search_issues".

| Status | Meaning |
| --- | --- |
| Running | the tool is working (its time counts live) |
| Awaiting validation | the action waits for your answer (see [Validating actions](validation.md)) |
| Succeeded | the tool ran |
| Refused | you refused the action, or your settings forbid it |
| Error | the tool failed; open the block to see why |
| Stopped | a sub-agent was stopped before it finished; open the block to see why |

Click a finished block to see the tool it ran (`email.send`), its arguments
as the assistant sent them, and its result.

A [sub-agent](sub-agents.md)'s block (`core.delegate`) stays **Running**
while the sub-agent works, even once the assistant has moved on; its
validations appear on it, and its end shows on it when it comes. A
sub-agent still working when the answer ends shows "Stopped: the answer
ended". While it works, the block also shows the sub-agent's name, its model,
its step (the tool it runs, "Thinking", or "Awaiting your confirmation") and
a **Cancel** button that cancels that sub-agent alone; it then reads
"Cancelled by you" (see [Sub-agents](sub-agents.md#following-and-cancelling-a-sub-agent)). When the assistant waits for its sub-agents, a plain line says so:
"Waiting for minutes and budget".

### Answers only

The **Show the steps** button of the conversation header (the list icon)
hides the tool blocks, the waits, the step indicator and the usage line:
the conversation then shows only your messages and the assistant's answers.
The files the assistant made stay: their [card](artifacts.md#the-card), or
the line of a page it changed, shows under the answer, even when the turn
has no text.
Click it again to see the steps. It only changes the display: the assistant
does the same work, and actions still ask for your validation. Kleia
remembers the choice.

### The scratchpad

On a long task, the assistant keeps its working notes in the conversation's
scratchpad: its plan, how far it got ("3/10 emails done"), the decisions it
took. This saves it from repeating them in its answers. The scratchpad
appears as a folded `scratchpad.write` or `scratchpad.read` block. Open the
block to read it.

- Each conversation has its own scratchpad. It is deleted with the
  conversation.
- It is not a note, and no search finds it.
- An incognito conversation keeps its scratchpad in memory only.
- To keep it, click **Save as note** under the block: a note is created
  with its text and opens in the side panel.

## Keyboard

Every control can be reached with Tab and activated with Enter or Space. The
focused control is outlined in the accent colour. The edge of the side panel
can be moved with the arrow keys once focused.
