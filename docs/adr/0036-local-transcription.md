# 0036 – Local transcription: whisper.cpp and an LGPL ffmpeg, fetched at first use

- Status: proposed
- Date: 2026-11-22

## Context

Epic E17 attaches audio and video files, and E17-14 adds dictation. Both need
speech-to-text, and the product promise is that nothing leaves the machine
that the user did not choose to send ([ADR 0014](0014-local-semantic-search.md)
makes the same promise for the search index). Transcription must therefore run
locally, on a CPU, on the six targets Kleia ships for.

Two programs are needed: one decodes any audio or video container into raw
audio, the other turns raw audio into text. Embedding them would add
hundreds of megabytes to every installer for a feature many users never use,
and an ffmpeg built with GPL components would change Kleia's licence
obligations.

## Decision

**whisper.cpp for the speech, an audio-only ffmpeg for the decoding.** The
port takes the bytes of the file (`TranscribeRequest.Data`, at most the
per-file attachment limit), never a path: the adapter writes its own copy in
its temporary folder. Every input is decoded by ffmpeg to 16 kHz mono WAV in
that folder (the first audio track only: a video without one is unreadable),
then `whisper-cli` runs on that file and exits. One process per file, never a
resident server: transcriptions are rare and a resident model would hold
gigabytes of memory. The temporary folder is removed afterwards.

**A duration limit, checked before the model runs.** The request carries the
longest audio to transcribe (`TranscribeRequest.MaxDuration`, the
`attachments.max_audio_minutes` setting of
[ADR 0037](0037-audio-video-transcripts.md)). The decoding is capped a second
past it (`-t`), so a long file is never decoded whole; a WAV longer than the
limit is `ErrAudioTooLong`, before whisper starts.

**Fetched at first use, pinned, verified.** Neither program is embedded. Per
target (`GOOS_GOARCH`), the code pins the URL and the SHA-256 of one archive
for `whisper-cli` and one for ffmpeg. They are downloaded on the first
transcription, extracted next to Kleia's data, and their files are checked
against SHA-256 before **every** start; a mismatch refuses to run. An empty
pin (a target we have not built) makes the transcriber unavailable.

**Pins come from our own release.** The archives are built from the upstream
sources with an LGPL, audio-only configuration (no GPL component, no video
encoder, no network protocol) and published as a release of Kleia's
repository. `tools/pinwhisper` downloads each asset and each model, computes
SHA-256 and size and rewrites the pins. A pin change is a pull request, thus a
review. Our release repository is therefore part of the trust chain.

**The model goes through the embedding-model downloader.** The speech model
(`ggml-base`, `ggml-small` or `ggml-medium`, from the whisper.cpp repository
on Hugging Face at a pinned revision) is fetched by the same resumable,
checksummed downloader as the embedding model, into `appdirs.Dirs.Models`.
The size is a setting (`transcription.model_size`, `small` by default), and so
is the language (`transcription.language`, empty detects it).

**The model download is explicit.** Transcribing never downloads the model: a
missing model is a typed outcome that carries its size and its source, so the
interface can ask for consent. The size is everything the download fetches:
the model, and the runtime archives not installed yet. Only the explicit
download operation, with progress and cancel, fetches them. A download is
never silent. A target without a pinned runtime offers no model: the
transcriber is unavailable there.

**Supervised like llama-server.** `whisper-cli` and ffmpeg run under the same
supervisor as llama-server (`internal/adapters/procsup`, extracted from the
llama-server adapter): no process outlives Kleia, and cancelling kills them.

**A transcript says how it was made.** `Transcript.Decoder` records what
decoded the file (`ffmpeg-downloaded`), so a different decoder tomorrow is
visible in what was stored.

**Not a tool call.** Transcription is an application operation, run when the
user attaches a file or dictates, not something the agent invokes; it does not
go through the Command model of [ADR 0005](0005-modele-command.md). The
formats are recognised from the file's content (the magic numbers of
[ADR 0030](0030-attachments.md)), never from its name.

## Consequences

- The first use needs the network, for the two runtime archives and then, on
  consent, the model. After that it works offline.
- Nothing leaves the machine but those downloads, and no audio is ever sent.
- Updating whisper.cpp or ffmpeg is a pin change reviewed in a pull request,
  after our release has been rebuilt.
- Until the pins are filled in by `tools/pinwhisper`, the transcriber is
  unavailable: the code and the tests exist, the real runtime does not.
- Licences: whisper.cpp is MIT, the models MIT, ffmpeg is LGPL-2.1+ and is
  run as a separate program, never linked. No GPL component ships.
