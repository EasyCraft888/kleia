//go:build !production

package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/easycraft/kleia/internal/adapters/whispercpp"
)

// localTranscription is the transcription runtime of a development build:
// whisper-cli, ffmpeg and a speech model installed by hand (task
// transcription:dev), named by KLEIA_WHISPER_CLI, KLEIA_FFMPEG and
// KLEIA_WHISPER_MODEL. Nil, and the pinned downloads, when one is not set
// or not a file. A release build never reads them (transcription_prod.go).
func localTranscription() *whispercpp.Local {
	l := &whispercpp.Local{
		Whisper: os.Getenv("KLEIA_WHISPER_CLI"),
		FFmpeg:  os.Getenv("KLEIA_FFMPEG"),
		Model:   os.Getenv("KLEIA_WHISPER_MODEL"),
	}
	if l.Whisper == "" && l.FFmpeg == "" && l.Model == "" {
		return nil
	}
	for name, p := range map[string]string{"KLEIA_WHISPER_CLI": l.Whisper, "KLEIA_FFMPEG": l.FFmpeg, "KLEIA_WHISPER_MODEL": l.Model} {
		if info, err := os.Stat(p); !filepath.IsAbs(p) || err != nil || !info.Mode().IsRegular() {
			log.Printf("local transcription: %s=%q is not an absolute path to a file; using the pinned runtime", name, p)
			return nil
		}
	}
	log.Print("local transcription: using KLEIA_WHISPER_CLI, KLEIA_FFMPEG and KLEIA_WHISPER_MODEL")
	return l
}
