package yamlconfig

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// transcriptionFile holds the transcription settings: the language and the
// size of the local model (E17-12), the chosen provider, its upload limit
// and the consent to it (E38-3). Every key is optional.
type transcriptionFile struct {
	Provider  string `yaml:"provider,omitempty"`
	Model     string `yaml:"model,omitempty"`
	Language  string `yaml:"language,omitempty"`
	ModelSize string `yaml:"model_size,omitempty"`
	// MaxUploadMiB is the upload limit of the chosen provider; absent: 25.
	MaxUploadMiB int `yaml:"max_upload_mib,omitempty"`
	// ConsentedAt is the date of the consent to a provider the sound
	// leaves the computer for, RFC 3339.
	ConsentedAt string `yaml:"consented_at,omitempty"`
	// ConsentedTo is the provider's base URL the consent was given for.
	ConsentedTo string `yaml:"consented_to,omitempty"`
}

var isoLanguage = regexp.MustCompile(`^[a-z]{2}$`)

// settings validates the section: an unknown value is a problem, never
// silently replaced. add records a problem. The provider is not checked
// against the providers: Kleia refuses a choice it cannot build when it
// builds the transcriber (settings.unknown_provider).
func (t *transcriptionFile) settings(add func(format string, args ...any)) ports.TranscriptionSettings {
	out := ports.TranscriptionSettings{ModelSize: ports.DefaultTranscriptionModelSize}
	if t == nil {
		return out
	}
	out.CapabilityChoice = ports.CapabilityChoice{Provider: t.Provider, Model: t.Model}
	if t.MaxUploadMiB < 0 {
		add("transcription.max_upload_mib: must be positive")
	} else {
		out.MaxUploadMiB = t.MaxUploadMiB
	}
	if t.ConsentedAt != "" {
		at, err := time.Parse(time.RFC3339, t.ConsentedAt)
		if err != nil {
			add("transcription.consented_at: an RFC 3339 date is required")
		}
		out.ConsentedAt = at
	}
	out.ConsentedTo = t.ConsentedTo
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
	f := &transcriptionFile{
		Provider: t.Provider, Model: t.Model, Language: t.Language, MaxUploadMiB: t.MaxUploadMiB,
		ConsentedTo: t.ConsentedTo,
	}
	if t.ModelSize != ports.DefaultTranscriptionModelSize {
		f.ModelSize = t.ModelSize
	}
	if !t.ConsentedAt.IsZero() {
		f.ConsentedAt = t.ConsentedAt.UTC().Format(time.RFC3339)
	}
	if *f == (transcriptionFile{}) {
		return nil
	}
	return f
}
