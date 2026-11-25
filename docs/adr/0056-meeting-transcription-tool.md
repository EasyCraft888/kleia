# 0056 – Meeting transcription as a tool, with its progress

- Status: accepted
- Date: 2026-11-25
- Supplements: [0037](0037-local-transcription.md),
  [0038](0038-audio-video-transcripts.md)

## Context

[ADR 0037](0037-local-transcription.md) transcribes the audio and video the
user attaches; it is "not a tool call". A meeting recording is different: it
is a file already in the user's folders, often an hour or more, longer than
the 32 MB an attachment may weigh, and the user wants a transcript kept and
summarised, not only read once (E13-6). A call of that length also needs to
show that it is progressing, and to stop when asked.

## Decision

**A tool, `transcribe.file`** (`{path, language?, title?}`), in a built-in
module enabled by default. The path is an allowed folder's file, checked by
`fsguard`. The tool is `SideEffect` (it saves a note), `Untrusted` with the
source `document`, automatic by default (a tainted conversation still asks),
with a timeout of four hours.

**On the same transcriber, by path.** `ports.TranscribeRequest.Path` gives
the transcriber a file to decode where it is, never read into memory; the
format is still told from the file's first bytes. The duration limit is the
module's `max_minutes` (240 by default), checked before whisper runs, as
for attachments. The language is the call's, else the settings'.

**The model is downloaded in the settings, never by the tool.** A missing
model is `transcription.model_missing`, with what it weighs and where it
comes from; **Settings › Transcription** chooses the size and the language
and downloads the model with its progress and a cancel
(`SettingsService.SaveTranscription`, `SpeechModelService`).

**Saved as a note.** The note is titled "Transcript of" and the file's
name (or the call's title), its body a header (file, duration, language) and one
`[hh:mm:ss] text` line per segment. The model receives the note's id and
the transcript, cut at 60 000 characters (the note keeps all of it), and
summarises from there.

**Tool progress, for any tool.** `command.WithProgress` puts a reporter in
the call's context and `command.ReportProgress` reports 0 to 100; the agent
emits `ToolCallProgress` once per new value, the Wails event
`tool_call_progress` carries it, and the tool block shows the percentage
while the call runs. It is not part of the security sequence: a tool that
reports nothing changes nothing. Stopping the conversation cancels the call,
which kills ffmpeg and whisper ([ADR 0037](0037-local-transcription.md)).

## Consequences

- A note written by the tool from a recording is the user's note from then
  on: reading it later with `notes.read` is trusted, as for any note the
  model writes from external content.
- Other long tools (OCR) can report their progress the same way.
