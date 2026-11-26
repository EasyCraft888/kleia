package session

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

// Transcribe makes the transcript of a registered audio or video, on the
// user's machine, with the Transcriber (ADR 0037), and holds it with the
// attachment (Summaries.Transcribe, ADR 0038): it is the composer's doing
// once the file is attached, not a tool call. language is the language of
// the settings ("" detects it); the duration limit of the settings caps it.
// progress is told 0 to 100. A transcript already made is returned at once;
// one being made of the same bytes is errcode.AgentBusy.
// CancelTranscription, or the attachment forgotten (Summaries.OnForget),
// stops it, with an error rattached to context.Canceled. The failures of
// the Transcriber are coded: transcription.unavailable,
// attachment.audio_unreadable {name}, attachment.too_long {name, limit in
// minutes}, transcription.language_unsupported {language},
// transcription.model_missing {modelSize, size, source}. A remote
// transcriber's own code (settings.* of its provider,
// transcription.file_too_large, transcription.format_unsupported) is kept.
func (m *Manager) Transcribe(ctx context.Context, ref ports.AttachmentRef, language string, progress func(percent int)) (ports.AttachmentPart, error) {
	sums, err := m.summaries()
	if err != nil {
		return ports.AttachmentPart{}, err
	}
	if m.d.Transcriber == nil {
		return ports.AttachmentPart{}, fmt.Errorf("session: %w", errcode.New(errcode.TranscriptionUnavailable))
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	key := ref.ID
	m.mu.Lock()
	if _, busy := m.transcribing[key]; busy {
		m.mu.Unlock()
		return ports.AttachmentPart{}, fmt.Errorf("session: %w", errcode.New(errcode.AgentBusy))
	}
	m.transcribing[key] = cancel
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.transcribing, key)
		m.mu.Unlock()
	}()

	limit := attachment.EffectiveLimits(m.limits()).MaxAudioDuration
	part, err := sums.Transcribe(runCtx, ref, func(ctx context.Context, data []byte) (ports.Transcript, error) {
		t, err := m.d.Transcriber.Transcribe(ctx, ports.TranscribeRequest{Data: data, Language: language, MaxDuration: limit}, progress)
		switch {
		case err == nil:
			return t, nil
		case ctx.Err() != nil:
			return t, fmt.Errorf("session: %w", ctx.Err())
		}
		return t, transcriptionFailure(err, ref.Name, language, limit)
	})
	if err != nil {
		return ports.AttachmentPart{}, fmt.Errorf("session: %w", err)
	}
	return part, nil
}

// transcriptionFailure codes a failure of the Transcriber.
func transcriptionFailure(err error, name, language string, limit time.Duration) error {
	var missing *ports.ModelMissingError
	var coded *errcode.Error
	switch {
	case errors.As(err, &coded) && errcode.PassesThroughTranscription(coded.Code):
		// A remote transcriber's own code, kept as it is.
		return fmt.Errorf("session: %w", err)
	case errors.As(err, &missing):
		coded = errcode.Wrap(errcode.TranscriptionModelMissing, err,
			"modelSize", missing.ModelSize, "size", strconv.FormatInt(missing.Size, 10), "source", missing.Source)
	case errors.Is(err, ports.ErrAudioTooLong):
		coded = errcode.Wrap(errcode.AttachmentTooLong, err, "name", name, "limit", strconv.Itoa(int(limit/time.Minute)))
	case errors.Is(err, ports.ErrAudioUnreadable):
		coded = errcode.Wrap(errcode.AttachmentAudioUnreadable, err, "name", name)
	case errors.Is(err, ports.ErrLanguageUnsupported) && language != "":
		coded = errcode.Wrap(errcode.TranscriptionLanguageUnsupported, err, "language", language)
	case errors.Is(err, ports.ErrLanguageUnsupported):
		// Detected, not set: the language is not known here.
		coded = errcode.Wrap(errcode.TranscriptionLanguageUnsupported, err)
	default:
		// The runtime unavailable, or any failure of it.
		coded = errcode.Wrap(errcode.TranscriptionUnavailable, err)
	}
	return fmt.Errorf("session: %w", coded)
}

// CancelTranscription stops the transcription being made of the bytes of a
// file; false if none is.
func (m *Manager) CancelTranscription(ref ports.AttachmentRef) bool {
	return m.cancelTranscriptionOf(ref.ID)
}

func (m *Manager) cancelTranscriptionOf(id string) bool {
	m.mu.Lock()
	cancel, ok := m.transcribing[id]
	m.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}
