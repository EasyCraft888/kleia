# 0070 – Summary of the commands to confirm

- Status: accepted; superseded in part by [0098](0098-light-model.md)
  (the model that writes the summary, and its switch)
- Date: 2026-11-27

## Context

`bash.run` asks for confirmation every time, and the allowlisted programs
ask for their writes ([ADR 0053](0053-allowlisted-cli-runner.md),
[ADR 0054](0054-bash-tool-sandbox.md)). The dialog shows the command
whole, as it will run. A user who does not read shell cannot tell what
they approve, and so ends up approving without reading.

## Decision

**A model writes a plain summary of the command while the user reads the
dialog.** The summary is one or two sentences, cut to 280 characters.

- **It decides nothing.** The dialog still shows the command whole, and the
  command is what runs. The summary is labelled as written by a model, which
  can be wrong. It is never journaled and never sent to the conversation's
  model.
- **It never delays the dialog.** The Hub's relay announces the summary on
  `ApprovalRequested` (`Explaining`), writes it in the background, and emits
  `ApprovalExplained` before `ApprovalResolved`. An empty summary means none
  could be written. An answer cancels the call, and the event is then not
  sent. The call times out after 15 seconds.
- **Which requests.** Any request whose `Details` hold a `command`, with a
  model configured and the switch on. The domain package
  `internal/domain/explain` decides, and the agent package only knows its
  `Explainer` interface.
- **Which model.** The first local model, otherwise the default model of
  the settings, the same choice as the attachment summaries. The call is
  priced and recorded with no conversation.
- **Untrusted input.** The command may come from external content. It is
  sent as data, between `<script>` tags, with a system prompt that forbids
  following it and asks to say so when it tries to steer the summary. The
  call carries no tools, and the answer is plain text (no fences, folded
  whitespace).
- **Language.** The summary is written in the language the interface shows.
  The frontend tells it to `PreferencesService.SetShownLanguage`, at start
  and on each change, in memory only. Without it, the backend uses the
  settings' override, otherwise English. The summary is free text passed
  along as data, like an attachment summary, so
  [ADR 0008](0008-english-repository-language.md)'s codes-only rule does
  not apply to it.
- **The switch.** `explain_commands` in the settings (`ExplainCommands`,
  nil is on), set in Settings › General and read at each request.

## Consequences

- With no local model, each confirmation of a command costs one call to the
  default model, which the cost tracker shows.
- A misleading summary remains possible: the script stays on screen, and
  the label says so.
- An approval read back after a reload (`ApprovalService.Pending`) has no
  summary: only the stream carries it.
