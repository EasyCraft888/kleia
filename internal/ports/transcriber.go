package ports

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Transcriber is the transcription port (E17-12): it turns an audio file, or
// the audio track of a video, into text with timestamps, on the user's
// machine (ADR 0037) or on a provider of the settings the user chose
// (E38-2: an OpenAI-compatible /audio/transcriptions endpoint). A
// transcription is not a tool call: the application runs it, never the
// agent.
type Transcriber interface {
	// Transcribe decodes the bytes of req.Data and transcribes them. progress,
	// if not nil, receives 0 to 100, never decreasing. Cancelling ctx stops
	// the work and kills its processes. It never downloads the speech
	// model: a missing model is a *ModelMissingError; fetching it is
	// TranscriptionModels.Download, the user's explicit choice.
	Transcribe(ctx context.Context, req TranscribeRequest, progress func(percent int)) (Transcript, error)
}

// TranscriptionModels is the explicit download of the speech model, which
// Transcribe never does by itself.
type TranscriptionModels interface {
	// Download fetches the speech model of the configured size, with
	// progress (0 to 100, never decreasing), and checks it. Cancelling ctx
	// stops it; a later Download resumes. It returns nil at once when the
	// model is in place.
	Download(ctx context.Context, progress func(percent int)) error
	// Missing returns the model the configured size needs, or nil when it
	// is installed. It fails with ErrTranscriberUnavailable when no model
	// can be offered: the transcription cannot run here at all.
	Missing() (*ModelMissingError, error)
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
	// ErrAudioTooLong, found before the speech model runs (a remote adapter
	// that cannot decode the file locally finds it in the provider's
	// answer, and drops the text). Zero: no limit.
	MaxDuration time.Duration
}

// Transcript is the result of a transcription.
type Transcript struct {
	// Language is the language of the speech, as detected or requested.
	Language string
	// Duration is the length of the audio.
	Duration time.Duration
	Segments []TranscriptSegment
	// Decoder names what decoded the file to 16 kHz mono WAV
	// ("ffmpeg-downloaded", "ffmpeg-system"); "" when the file was sent
	// as it is to a provider.
	Decoder string
	// Provider is the id of the provider of the settings that transcribed
	// it; "" for this computer. It is kept in memory only (E38-3).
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
// transcription.file_too_large {limit} or transcription.format_unsupported
// {format}; callers pass such a code through unchanged.
var (
	// ErrTranscriberUnavailable: the runtime cannot run (no pinned runtime
	// for this target, a download that failed, a runtime that does not match
	// its checksum, a process that does not start).
	ErrTranscriberUnavailable = errors.New("transcription: unavailable")
	// ErrAudioUnreadable: the file is not audio or video, or is damaged.
	ErrAudioUnreadable = errors.New("transcription: audio unreadable")
	// ErrLanguageUnsupported: the model does not know the language.
	ErrLanguageUnsupported = errors.New("transcription: language unsupported")
	// ErrAudioTooLong: the audio lasts longer than the request's
	// MaxDuration.
	ErrAudioTooLong = errors.New("transcription: audio too long")
)

// ModelMissingError means the speech model is not on the machine. It carries
// what the user is asked to accept before Download.
type ModelMissingError struct {
	// ModelSize is "base", "small" or "medium".
	ModelSize string
	// Size is the size of the download, in bytes.
	Size int64
	// Source is the address the model comes from.
	Source string
}

// Error is a code and its parameters.
func (e *ModelMissingError) Error() string {
	return "transcription: model missing " + e.ModelSize
}
