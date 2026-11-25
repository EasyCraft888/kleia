package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/easycraft/kleia/internal/adapters/whispercpp"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/ports"
)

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
		Local:      localTranscription(),
	}), nil
}
