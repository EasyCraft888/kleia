# 0011 – Structured tool results for views

- Status: accepted
- Date: 2026-11-21

## Context

A tool returns text to the model: `command.Output.Text`, a numbered list of
results for `websearch.search`. The chat shows that same text in the
expanded tool block. Some results deserve a dedicated view: web search
results as cards with a clickable title, the source host and the snippet
(E9-3), and later notes, tasks or files.

Parsing the model's text back in the interface would be fragile, and that
text is written for a model, not for a view. `command.Output` already has a
`Data json.RawMessage` field, "structured data for the view", but nothing
carried it past the security core: neither the live event, nor the saved
conversation, nor the reopened transcript.

The view must work live and after reopening a conversation, never change
what the model reads, and stay safe when the data comes from third parties.

## Decision

**`Output.Data` travels with the tool result, end to end, on success only.**

- The agent copies `res.Output.Data` into `agent.ToolCallFinished.Data` and
  `ports.ToolResultPart.Data` when the call's status is `success`; a refused
  or failed call carries no data.
- The Wails boundary sends it as `data` on `ToolCallEvent` (live) and on
  `ChatToolCall` (transcript of a reopened conversation).
- SQLite stores it in the message's parts JSON, under the existing `raw` key
  of the stored part (`data` already holds the bytes of an `ImagePart`). The
  change is additive: rows saved before it decode with no data, without a
  migration.
- **It is never sent to a model.** Providers (`anthropic`, `openai` — also
  used for OpenRouter, LM Studio and Ollama) and the summary read
  `ToolResultPart.Content` only. One test per provider, and one for the
  summary, checks that the request is unchanged by `Data`.
- **Each tool owns its data shape**, documented next to its handler. For
  `websearch.search`: `{"results":[{"title","url","snippet"}]}`, the same
  results as the text, in the same order; no result is `{"results":[]}`.
- **Views validate and fall back to text.** The frontend maps a tool name to
  its view (`app/`); the view validates `data` first, and missing or invalid
  data shows the existing text block. Older conversations keep working.
- **Data is untrusted when the tool's output is.** A view renders it as
  plain React text: no Markdown, no `innerHTML`, no remote image, and only
  `http`/`https` links are clickable, opened in the system browser.
- The journal never records `Data`, not even in debug mode: it keeps the
  metadata (and the text in debug mode) as before
  ([ADR 0005](0005-modele-command.md)).

## Consequences

- A tool that wants a view fills `Output.Data` and gets a view registered in
  `frontend/src/app` under its name; nothing else changes in the core.
- The data costs disk space in the conversations database, like the text it
  duplicates; it is not indexed by the conversation search.
- A tool must filter unsafe content before writing both its text and its
  data (`websearch.search` keeps only web links), the view filtering again
  defensively.
- Changing a tool's data shape is a compatibility concern: old rows keep the
  old shape, so the view must reject what it does not understand and fall
  back to text.
