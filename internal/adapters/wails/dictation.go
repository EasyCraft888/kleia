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
// microphone (E17-14, ADR 0039): bytes in, plain text out, on the user's
// machine. A dictation is not an attachment: nothing of it is stored and
// nothing is sent; it has no session, no conversation, no event.
type DictationService struct {
	transcriber ports.Transcriber
	settings    func() ports.Settings
}

// NewDictationService returns the service over the transcriber the session
// manager uses (cmd/assistant) and the current settings.
func NewDictationService(t ports.Transcriber, settings func() ports.Settings) *DictationService {
	return &DictationService{transcriber: t, settings: settings}
}

// Transcribe answers the text spoken in the recording data (the bytes the
// webview's MediaRecorder wrote): its segments, trimmed, empty ones skipped,
// joined by one space; "" when nothing was said. It runs in the language of
// the settings, within the duration limit of audio and the per-file size
// limit. Cancelling the call cancels the transcription. Its failures are
// coded: dictation.unreadable, dictation.too_long {limit in minutes},
// transcription.unavailable, transcription.language_unsupported
// {language}, transcription.model_missing {modelSize, size, source},
// cancelled. The bytes are never logged nor kept.
func (s *DictationService) Transcribe(ctx context.Context, data []byte) (string, error) {
	var settings ports.Settings
	if s.settings != nil {
		settings = s.settings()
	}
	limits := attachment.EffectiveLimits(settings.Attachments)
	language := settings.Transcription.Language
	switch {
	case len(data) == 0:
		return "", fail(errcode.New(errcode.DictationUnreadable))
	case int64(len(data)) > limits.MaxFileBytes:
		return "", fail(tooLong(limits.MaxAudioDuration, nil))
	case s.transcriber == nil:
		return "", fail(errcode.New(errcode.TranscriptionUnavailable))
	}
	t, err := s.transcriber.Transcribe(ctx, ports.TranscribeRequest{
		Data: data, Language: language, MaxDuration: limits.MaxAudioDuration,
	}, nil)
	if err != nil {
		return "", fail(dictationFailure(ctx, err, language, limits.MaxAudioDuration))
	}
	return t.Text(), nil
}

// tooLong is dictation.too_long, with the limit in minutes.
func tooLong(limit time.Duration, err error) *errcode.Error {
	return errcode.Wrap(errcode.DictationTooLong, err, "limit", strconv.Itoa(int(limit/time.Minute)))
}

// dictationFailure codes a failure of the Transcriber.
func dictationFailure(ctx context.Context, err error, language string, limit time.Duration) *errcode.Error {
	var missing *ports.ModelMissingError
	kept, coded := errcode.As(err)
	switch {
	case ctx.Err() != nil:
		return errcode.Wrap(errcode.Cancelled, fmt.Errorf("dictation: %w", ctx.Err()))
	case coded && errcode.PassesThroughTranscription(kept.Code):
		// A remote transcriber's own code: the settings code of its
		// provider, or the limit or format the provider refused.
		return kept
	case errors.As(err, &missing):
		return errcode.Wrap(errcode.TranscriptionModelMissing, err,
			"modelSize", missing.ModelSize, "size", strconv.FormatInt(missing.Size, 10), "source", missing.Source)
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
		// The runtime unavailable, or any failure of it.
		return errcode.Wrap(errcode.TranscriptionUnavailable, err)
	}
}
