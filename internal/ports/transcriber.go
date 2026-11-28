package ports

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Transcriber is the transcription port (E17-12): it turns an audio file, or
// the audio track of a video, into text with timestamps, on the provider
// the user chose for transcription (ADR 0057: an OpenAI-compatible
// /audio/transcriptions endpoint, the Kleia toolkit's included). A
// transcription is not a tool call: the application runs it, never the
// agent.
type Transcriber interface {
	// Transcribe decodes the bytes of req.Data and transcribes them. progress,
	// if not nil, receives 0 to 100, never decreasing. Cancelling ctx stops
	// the work and kills its processes.
	Transcribe(ctx context.Context, req TranscribeRequest, progress func(percent int)) (Transcript, error)
}

// TranscribeRequest is a file to transcribe.
type TranscribeRequest struct {
	// Data are the bytes of the audio or video file (an attachment, at most
	// the per-file limit): the adapter writes its own temporary copy.
	Data []byte
	// Language is an ISO 639-1 code; "" uses the language of the settings,
	// and, if there is none, detects it.
	Language string
	// MaxDuration is the longest audio transcribed; a longer one is
	// ErrAudioTooLong, found before the upload when a system ffmpeg
	// decodes the file, otherwise in the provider's answer, the text
	// dropped. Zero: no limit.
	MaxDuration time.Duration
}

// Transcript is the result of a transcription.
type Transcript struct {
	// Language is the language of the speech, as detected or requested.
	Language string
	// Duration is the length of the audio.
	Duration time.Duration
	Segments []TranscriptSegment
	// Decoder names what decoded the file to 16 kHz mono WAV or FLAC
	// ("ffmpeg-system"); "" when the file was sent as it is to a provider.
	// Transcripts stored before E38-16 may say "ffmpeg-downloaded".
	Decoder string
	// Provider is the id of the provider that transcribed it. It is kept
	// in memory only (E38-3).
	Provider string
}

// Text is the plain text of the transcript, as a dictation types it in
// (E17-14): the segments, trimmed, empty ones skipped, joined by one space.
func (t Transcript) Text() string {
	parts := make([]string, 0, len(t.Segments))
	for _, s := range t.Segments {
		if text := strings.TrimSpace(s.Text); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " ")
}

// TranscriptSegment is a stretch of speech.
type TranscriptSegment struct {
	Start, End time.Duration
	Text       string
}

// Failures of a transcription. Adapters wrap them; callers test them with
// errors.Is. They carry codes, never text for the user. A remote adapter
// may wrap the sentinel in an errcode.Error of its own: a settings.* code
// of its provider (settings.provider_unauthorized {id}…),
// transcription.not_configured when no provider is chosen,
// transcription.file_too_large {limit} or transcription.format_unsupported
// {format}; callers pass such a code through unchanged.
var (
	// ErrTranscriberUnavailable: the transcriber cannot run (no choice
	// applied yet, a provider that cannot transcribe, a failure of the
	// provider with no code of its own).
	ErrTranscriberUnavailable = errors.New("transcription: unavailable")
	// ErrAudioUnreadable: the file is not audio or video, or is damaged.
	ErrAudioUnreadable = errors.New("transcription: audio unreadable")
	// ErrLanguageUnsupported: the provider does not know the language.
	ErrLanguageUnsupported = errors.New("transcription: language unsupported")
	// ErrAudioTooLong: the audio lasts longer than the request's
	// MaxDuration.
	ErrAudioTooLong = errors.New("transcription: audio too long")
)
