package yamlconfig

import (
	"regexp"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// transcriptionFile holds the local transcription settings (E17-12).
type transcriptionFile struct {
	Language  string `yaml:"language,omitempty"`
	ModelSize string `yaml:"model_size,omitempty"`
}

var isoLanguage = regexp.MustCompile(`^[a-z]{2}$`)

// settings validates the section: an unknown value is a problem, never
// silently replaced. add records a problem.
func (t *transcriptionFile) settings(add func(format string, args ...any)) ports.TranscriptionSettings {
	out := ports.TranscriptionSettings{ModelSize: ports.DefaultTranscriptionModelSize}
	if t == nil {
		return out
	}
	if t.Language != "" && !isoLanguage.MatchString(t.Language) {
		add("transcription.language: %q is not an ISO 639-1 code (absent: automatic)", t.Language)
	} else {
		out.Language = t.Language
	}
	switch {
	case t.ModelSize == "":
	case !slices.Contains(ports.TranscriptionModelSizes(), t.ModelSize):
		add("transcription.model_size: %q is unknown (%s)", t.ModelSize, strings.Join(ports.TranscriptionModelSizes(), ", "))
	default:
		out.ModelSize = t.ModelSize
	}
	return out
}

func transcriptionToFile(t ports.TranscriptionSettings) *transcriptionFile {
	if t.Language == "" && (t.ModelSize == "" || t.ModelSize == ports.DefaultTranscriptionModelSize) {
		return nil
	}
	return &transcriptionFile{Language: t.Language, ModelSize: t.ModelSize}
}
