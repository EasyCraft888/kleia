# 0038 – Dictation: captured by the webview, transcribed locally, nothing kept

- Status: proposed
- Date: 2026-11-22

## Context

The user wants to dictate a message instead of typing it (E17-14). Kleia
already transcribes audio on the user's machine
([ADR 0036](0036-local-transcription.md)) and offers the speech model
before any transcription ([ADR 0037](0037-audio-video-transcripts.md)).
What dictation adds is the microphone: something has to capture it, the
operating system has to allow it, and the recording must not outlive the
text it gives.

Two ways capture sound in a Wails application: native code per platform
(AVFoundation, WASAPI, PulseAudio), or the webview's own `getUserMedia` and
`MediaRecorder`, which every webview Kleia runs in has (WKWebView, WebView2,
WebKitGTK). Until now Kleia never set what its web content may ask for,
and Wails v3.1.0's defaults differ per platform: on macOS the system's
prompt; on Linux media capture allowed and the rest denied; on Windows,
without a policy, WebView2's global permission set to Allow, a silent
grant of every capability (camera, location, notifications, clipboard
read included).

## Decision

**The webview captures the microphone.** The composer records with
`getUserMedia({audio: true})` and `MediaRecorder` (WebM/Opus, or MP4 where
WebM is not recorded, as in WKWebView), at a fixed bit rate, in memory, and
stops every track as soon as the recording stops, is cancelled or the
composer goes away. No native capture code is added.

**The main window has explicit capabilities, the same on every platform.**
`WebviewWindowOptions.Permissions` (`wails.MainWindowPermissions`): the
microphone is allowed; the camera, the location, web notifications and
reading the clipboard are denied, never prompted for. Allowing the
microphone skips the webview's own prompt only: the operating system still
asks the user the first time, on macOS from `NSMicrophoneUsageDescription`
in both `Info.plist` and `Info.dev.plist` (English, with a French
`fr.lproj/InfoPlist.strings` copied into the bundle), on Windows from its
privacy settings. A refusal reaches the composer as a `DOMException`
(`NotAllowedError`, `NotFoundError`, `NotReadableError`…), explained in
the user's language with where to allow it.

**Bytes in, text out, nothing stored.** `wails.DictationService.Transcribe(
ctx, data)` takes the bytes of the recording, hands them to the same
`ports.Transcriber` as the session (`cmd/assistant`), and answers plain text
(`ports.Transcript.Text()`: the segments trimmed, empty ones skipped, joined
by one space). It is synchronous: cancelling the call's promise cancels the
transcription. A dictation is not an attachment: no blob, no message, no
event, no session. The bytes are never logged; the transcriber writes its
own temporary copy and removes it, whether it succeeds, fails or is
cancelled. Nothing is sent: the text is typed in at the cursor, and the
user sends it, or not.

**The limits of audio apply.** A dictation is bounded by
`attachments.max_audio_minutes` and by the per-file size limit: the
recorder stops by itself at the lower of the two (at its fixed bit rate),
transcribes, and says so; the service refuses a longer or larger recording
with `dictation.too_long` (`limit` in minutes). An empty or undecodable
recording is `dictation.unreadable`; the failures of the transcription keep
their `transcription.*` codes.

**The speech model is checked first.** Without it, Dictate offers the
download of ADR 0037 (`SpeechModelService`) and records nothing; once it is
in place, the user chooses Dictate again.

## Consequences

- No native code per platform for audio capture; the formats are the
  webview's, decoded by the ffmpeg of ADR 0036.
- On Windows, setting a policy turns off Wails' blanket Allow: a kind the
  policy does not list falls back to WebView2's own prompt. Every kind
  Wails knows is listed, so none prompts today; a kind added by a later
  Wails version would prompt until it is listed.
- The web content of the main window can no longer prompt for the camera,
  the location, notifications or the clipboard: a later feature that needs
  one changes `MainWindowPermissions` and says so.
- A notarized macOS build with the hardened runtime needs the
  `com.apple.security.device.audio-input` entitlement, or the microphone is
  silently unavailable; it belongs to the signing work (E12), not here.
- Regenerating the build assets from `build/config.yml`
  (`wails3 update build-assets`) may rewrite the plists: the usage
  description must survive it.
- Until the transcription runtime is published (ADR 0036), Dictate records,
  then shows `transcription.unavailable`.
