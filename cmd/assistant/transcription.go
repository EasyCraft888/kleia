package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// transcriptionTimeout bounds one request to a transcription provider: a
// chunk of up to ten minutes of sound, uploaded and transcribed.
const transcriptionTimeout = 10 * time.Minute

// newFollowingTranscriber is the transcriber of the attachments and the
// dictation (E38-3): the provider of the transcription choice, with none
// transcription.not_configured (E38-16), switched by applyTranscription on
// every saved change, with no restart.
func newFollowingTranscriber(settings func() ports.Settings, secrets ports.Secrets,
	locator ports.BinaryLocator, runner ports.ProcessRunner,
) *remotetranscriber.Following {
	t := remotetranscriber.NewFollowing(remotetranscriber.Options{
		Secrets: secrets, HTTP: &http.Client{Timeout: transcriptionTimeout}, Locator: locator, Runner: runner,
	})
	applyTranscription(t, settings)
	return t
}

// applyTranscription switches the transcriber to the choice of the
// settings in force, read once any earlier switch is done, so that it ends
// on the last save; a choice it cannot build is logged, and every
// transcription fails with its code until the user fixes it. No choice is
// not a refusal: it is not logged.
func applyTranscription(t *remotetranscriber.Following, settings func() ports.Settings) {
	err := t.Refresh(settings)
	if c, ok := errcode.As(err); err != nil && (!ok || c.Code != errcode.TranscriptionNotConfigured) {
		slog.Warn("transcription choice refused", "err", err)
	}
}
