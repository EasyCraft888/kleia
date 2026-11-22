# 0037 – Audio and video attachments: the model reads a stored transcript

- Status: proposed
- Date: 2026-11-22

## Context

[ADR 0030](0030-attachments.md) stores every attachment as a
content-addressed blob and gives the model what it can read: an image, a
text, a PDF natively or as its text, an Office document as Markdown. An
audio file, or a video, is attached the same way (E17-13), but no model Kleia
talks to takes sound, and a recording of an hour would not fit a context
window as audio anyway. [ADR 0036](0036-local-transcription.md) gives Kleia a
local transcriber; this decision says where its output lives, when it runs,
and what the model reads of it.

## Decision

**The model reads the transcript, never the sound.** An audio or a video
reaches the model as a document text: one `[hh:mm:ss] text` line per segment
of speech, between delimiters naming the file and marking it as a
transcript:

```text
<file name="memo.mp3" transcript="true">
[00:00:00] Hello everyone
[00:00:02] Let us begin
</file>
```

A transcript without speech reads `[no speech detected]`. Of a video, only
the first sound track is transcribed. A transcript is a document text like
any other: over the text budget, the user chooses to send its head, its
summary, or to remove it ([ADR 0030](0030-attachments.md)).

**The transcript is a derived blob, referenced from the attachment.**
`ports.AttachmentPart.Transcript` (`AttachmentTranscript{ID, Decoder}`) names
a blob of the attachment store holding the transcript as JSON (its segments
in milliseconds, its duration, its language): the source the model's text and
the "Show transcript" dialog are both rendered from, so nothing derivable is
stored twice. It is separate from `Derived`, the head or summary of a text
over the budget: a transcript can itself be summarized. The attachment keeps
the duration of the file and the length of the rendered text (`TextBytes`,
for the estimate of E17-15). The blob is referenced like the bytes of the
attachment: deleting a conversation, the sweep of unreferenced blobs and the
Keeper's holdings count it (`$.transcript.id` in the stored parts). Rows saved
before this decision have no transcript and load as they are.

**Made once, on attach, on the user's machine.** The composer starts the
transcription as soon as an audio or a video is registered, with its progress
and a cancel; the message waits until every audio and video is transcribed or
removed (`attachment.transcript_missing` otherwise). The Keeper holds the
transcript with the bytes, as it holds a summary: a removed file cancels its
transcription, and nothing of it is kept. The same bytes attached again, or
reopened in a saved conversation, reuse the stored transcript
(`ConversationStore.SavedTranscript`): nothing is transcribed twice. The run
mirrors the summaries of E17-9: one at a time per blob (the same bytes running
are `agent.busy`), outside the Keeper's lock.

**A duration limit, in the settings.** `attachments.max_audio_minutes` (60 by
default) caps what is transcribed: a longer file is `attachment.too_long`, with
the limit in minutes. The per-file size limit of 32 MB applies as to any file;
the transcriber takes the bytes in memory.

**The speech model is offered, never fetched silently.** Without it, a
transcription fails with `transcription.model_missing` and what the download
takes (its size, the runtime archives not installed included, and its source);
the chip offers the download, one download serves every file waiting for it,
and their transcriptions start once it is done. `SpeechModelService` carries
it, so that the dictation (E17-14) reuses it.

## Consequences

- A conversation replays exactly what the model read of a recording, even if
  the transcriber, its model or its settings change later.
- Transcripts cost disk space next to their recordings, and go with them.
- An audio cannot be sent before its transcript: a slow machine makes the
  user wait, with the progress shown, rather than send nothing.
- Until the runtime release is published (ADR 0036), the chip shows
  `transcription.unavailable` and offers to retry.
