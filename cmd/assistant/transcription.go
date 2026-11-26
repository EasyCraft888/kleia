package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/adapters/whispercpp"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/ports"
)

// transcriptionTimeout bounds one request to a transcription provider: a
// chunk of up to ten minutes of sound, uploaded and transcribed.
const transcriptionTimeout = 10 * time.Minute

// newTranscriber is the local transcription runtime (E17-12, ADR 0037). It
// downloads nothing until it is used. Kleia's own executable supervises its
// processes (procsup.RunSupervisorIfAsked in main); Windows uses a job
// object instead and ignores it.
func newTranscriber(dirs appdirs.Dirs, settings func() ports.Settings) (*whispercpp.Transcriber, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("executable: %w", err)
	}
	return whispercpp.New(whispercpp.Options{
		Root:       filepath.Join(dirs.Data, "transcription"),
		ModelsDir:  dirs.Models,
		Settings:   func() ports.TranscriptionSettings { return settings().Transcription },
		Supervisor: self,
	}), nil
}

// newFollowingTranscriber is the transcriber of the attachments and the
// dictation (E38-3): the provider of the transcription choice, or this
// computer's runtime with no choice until E38-16, switched by
// applyTranscription on every saved change, with no restart.
func newFollowingTranscriber(local ports.Transcriber, settings func() ports.Settings, secrets ports.Secrets,
	locator ports.BinaryLocator, runner ports.ProcessRunner,
) *remotetranscriber.Following {
	t := remotetranscriber.NewFollowing(local, remotetranscriber.Options{
		Secrets: secrets, HTTP: &http.Client{Timeout: transcriptionTimeout}, Locator: locator, Runner: runner,
	})
	applyTranscription(t, settings)
	return t
}

// applyTranscription switches the transcriber to the choice of the
// settings in force, read once any earlier switch is done, so that it ends
// on the last save; a choice it cannot build is logged, and every
// transcription fails with its code until the user fixes it.
func applyTranscription(t *remotetranscriber.Following, settings func() ports.Settings) {
	if err := t.Refresh(settings); err != nil {
		slog.Warn("transcription choice refused", "err", err)
	}
}
