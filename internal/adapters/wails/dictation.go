package wails

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DictationService transcribes what the composer recorded from the
// microphone (E17-14, ADR 0039): bytes in, plain text out, by the
// transcription choice of the settings (E38-3, ADR 0057), the same as the
// attachments': the provider the user chose and consented to, and with
// none, transcription.not_configured (E38-16). A dictation is not an attachment: nothing of it is stored
// and nothing goes to the model; it has no session, no conversation, no
// event.
type DictationService struct {
	transcriber ports.Transcriber
	settings    func() ports.Settings
}

// NewDictationService returns the service over the transcriber the session
// manager uses (cmd/assistant: the one that follows the transcription
// choice) and the current settings.
func NewDictationService(transcriber ports.Transcriber, settings func() ports.Settings) *DictationService {
	return &DictationService{transcriber: transcriber, settings: settings}
}

// Ready tells, before the microphone is opened, whether a dictation can be
// transcribed: nil when a provider is chosen for transcription;
// transcription.not_configured when none is, the interface pointing to
// Settings › Transcription; transcription.unavailable with no transcriber.
// A choice that cannot be built is told by Transcribe, with its code.
func (service *DictationService) Ready() error {
	switch {
	case service.transcriber == nil:
		return fail(errcode.New(errcode.TranscriptionUnavailable))
	case service.settings == nil || !service.settings().Transcription.Chosen():
		return fail(errcode.New(errcode.TranscriptionNotConfigured))
	}
	return nil
}

// Transcribe answers the text spoken in the recording data (the bytes the
// webview's MediaRecorder wrote): its segments, trimmed, empty ones skipped,
// joined by one space; "" when nothing was said. It runs in the language of
// the settings, within the duration limit of audio and the per-file size
// limit. Cancelling the call cancels the transcription. Its failures are
// coded: dictation.unreadable, dictation.too_long {limit in minutes},
// transcription.unavailable, transcription.language_unsupported
// {language}, cancelled, and, passed through unchanged from the
// transcriber, transcription.not_configured with no provider chosen, a
// settings.* code of the choice (settings.unknown_provider,
// settings.provider_unsupported, settings.consent_required,
// settings.provider_unauthorized, settings.provider_key_missing,
// settings.provider_unreachable…), transcription.file_too_large {limit}
// and transcription.format_unsupported {format}. The bytes are never
// logged nor kept.
func (service *DictationService) Transcribe(ctx context.Context, data []byte) (string, error) {
	var settings ports.Settings
	if service.settings != nil {
		settings = service.settings()
	}
	limits := attachment.EffectiveLimits(settings.Attachments)
	language := settings.Transcription.Language
	switch {
	case len(data) == 0:
		return "", fail(errcode.New(errcode.DictationUnreadable))
	case int64(len(data)) > limits.MaxFileBytes:
		return "", fail(tooLong(limits.MaxAudioDuration, nil))
	case service.transcriber == nil:
		return "", fail(errcode.New(errcode.TranscriptionUnavailable))
	}
	transcript, err := service.transcriber.Transcribe(ctx, ports.TranscribeRequest{
		Data: data, Language: language, MaxDuration: limits.MaxAudioDuration,
	}, nil)
	if err != nil {
		return "", fail(dictationFailure(ctx, err, language, limits.MaxAudioDuration))
	}
	return transcript.Text(), nil
}

// tooLong is dictation.too_long, with the limit in minutes.
func tooLong(limit time.Duration, err error) *errcode.Error {
	return errcode.Wrap(errcode.DictationTooLong, err, "limit", strconv.Itoa(int(limit/time.Minute)))
}

// dictationFailure codes a failure of the Transcriber.
func dictationFailure(ctx context.Context, err error, language string, limit time.Duration) *errcode.Error {
	kept, coded := errcode.As(err)
	switch {
	case ctx.Err() != nil:
		return errcode.Wrap(errcode.Cancelled, fmt.Errorf("dictation: %w", ctx.Err()))
	case coded && errcode.PassesThroughTranscription(kept.Code):
		// The transcriber's own code: no provider chosen, the settings
		// code of its provider, or the limit or format it refused.
		return kept
	case errors.Is(err, ports.ErrAudioTooLong):
		return tooLong(limit, err)
	case errors.Is(err, ports.ErrAudioUnreadable):
		return errcode.Wrap(errcode.DictationUnreadable, err)
	case errors.Is(err, ports.ErrLanguageUnsupported) && language != "":
		return errcode.Wrap(errcode.TranscriptionLanguageUnsupported, err, "language", language)
	case errors.Is(err, ports.ErrLanguageUnsupported):
		// Detected, not set: the language is not known here.
		return errcode.Wrap(errcode.TranscriptionLanguageUnsupported, err)
	default:
		// The transcriber unavailable, or any failure of it.
		return errcode.Wrap(errcode.TranscriptionUnavailable, err)
	}
}
