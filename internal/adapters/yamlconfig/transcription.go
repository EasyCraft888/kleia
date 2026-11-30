package yamlconfig

import (
	"regexp"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// transcriptionFile holds the transcription settings: the language
// (E17-12), the chosen provider, its upload limit and the consent to it
// (E38-3). Every key is optional.
type transcriptionFile struct {
	Provider string `yaml:"provider,omitempty"`
	Model    string `yaml:"model,omitempty"`
	Language string `yaml:"language,omitempty"`
	// ModelSize was the size of the local speech model, removed with it
	// (E38-16): a file that still has it loads, the key read and ignored,
	// and it is never written back.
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
func (transcription *transcriptionFile) settings(add func(format string, arguments ...any)) ports.TranscriptionSettings {
	var out ports.TranscriptionSettings
	if transcription == nil {
		return out
	}
	out.CapabilityChoice = ports.CapabilityChoice{Provider: transcription.Provider, Model: transcription.Model}
	if transcription.MaxUploadMiB < 0 {
		add("transcription.max_upload_mib: must be positive")
	} else {
		out.MaxUploadMiB = transcription.MaxUploadMiB
	}
	if transcription.ConsentedAt != "" {
		consentedAt, err := time.Parse(time.RFC3339, transcription.ConsentedAt)
		if err != nil {
			add("transcription.consented_at: an RFC 3339 date is required")
		}
		out.ConsentedAt = consentedAt
	}
	out.ConsentedTo = transcription.ConsentedTo
	if transcription.Language != "" && !isoLanguage.MatchString(transcription.Language) {
		add("transcription.language: %q is not an ISO 639-1 code (absent: automatic)", transcription.Language)
	} else {
		out.Language = transcription.Language
	}
	return out
}

func transcriptionToFile(settings ports.TranscriptionSettings) *transcriptionFile {
	transcription := &transcriptionFile{
		Provider: settings.Provider, Model: settings.Model, Language: settings.Language, MaxUploadMiB: settings.MaxUploadMiB,
		ConsentedTo: settings.ConsentedTo,
	}
	if !settings.ConsentedAt.IsZero() {
		transcription.ConsentedAt = settings.ConsentedAt.UTC().Format(time.RFC3339)
	}
	if *transcription == (transcriptionFile{}) {
		return nil
	}
	return transcription
}
