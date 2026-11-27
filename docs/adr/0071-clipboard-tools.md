# 0071 – Clipboard tools

- Status: accepted
- Date: 2026-11-26

## Context

The user asks the assistant to "copy this reply to my clipboard" and has
to select the text by hand. The specifications list the clipboard among
the plugins considered next ("Clipboard and screenshots").

Until now Kleia had no clipboard access on the Go side, and the webview
reads the clipboard only inside a paste event of the composer (E17-6).
[ADR 0039](0039-dictation.md) denies the webview's clipboard-read
permission, never prompted for. "Summarise what I copied" is already
covered by a paste in the composer, which the user starts.

Reading the clipboard from a tool would bring outside content into the
conversation without a gesture of the user, and would need a new taint
source. Writing only replaces what the user had copied.

## Decision

Kleia **writes** the clipboard from the Go side, with one tool, and never
reads it.

- **Port.** `ports.Clipboard` has one method, `WriteText(ctx, text) error`.
  No `ReadText`: no tool and no service reads the clipboard.
- **Adapter.** `internal/adapters/wails`: `Desktop.Clipboard()` writes
  through `application.ClipboardManager.SetText` of Wails 3 (plain text
  only). A `false` from Wails is an error of the port.
- **Module.** `internal/modules/clipboard` imports only `ports`, `command`
  and `errcode`, and is wired only in `cmd/assistant`. It provides
  `clipboard.write {text}`: `SideEffect`, `Trusted` (the result only says
  the copy happened), "to confirm" by default (`clipboard.Defaults`). The
  approval window shows the arguments, hence the text.
- **Validation.** The text is not empty, holds no NUL character and is at
  most `clipboard.MaxTextBytes` (64 KiB, in bytes). The schema refuses an
  empty text; the module's `Prepare` checks the rest, so an invalid text
  ends with `invalid_args` before any approval request. `Run` checks it
  again, for a text the user edited in the approval window.
- **Errors.** A refusal of the system, and a Kleia with no clipboard (a nil
  port), end the call with the code `clipboard.unavailable`. The tool is
  registered even with no adapter, so the model hears why the copy failed.
- **Webview.** Unchanged: the clipboard-read permission of the main window
  stays denied (ADR 0039).

## Consequences

- The model can hand the user a text ready to paste, once the user saw and
  approved it.
- No clipboard content ever reaches the model through a tool: there is no
  new taint source.
- Images and rich content on the clipboard, a clipboard read and a
  clipboard history are out of this decision; each would need its own.
- The server build (`-tags server`, Kleia in a browser tab) has no
  clipboard: Wails' server clipboard always returns `false`, so
  `clipboard.write` fails there with `clipboard.unavailable`.
- Whether `SetText` behaves the same in the packaged macOS app is checked by
  hand; if not, the adapter needs native code, behind the same port.
