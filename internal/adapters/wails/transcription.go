package wails

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// TranscriptionDeps are what the transcription section needs.
type TranscriptionDeps struct {
	Store SettingsStore
	// Applied is called with the saved settings: the composition root
	// switches the transcriber to them.
	Applied func(ports.Settings)
	// Now dates the consent; nil is time.Now.
	Now func() time.Time
	// Locator finds the system ffmpeg, for the section's status line; nil:
	// none.
	Locator ports.BinaryLocator
}

// TranscriptionService is the "Transcription" section of the settings
// (E38-3): who transcribes the recordings attached to a message and the
// dictation, one choice for both (ADR 0057), and the language.
type TranscriptionService struct {
	deps TranscriptionDeps
}

// NewTranscriptionService creates the service.
func NewTranscriptionService(d TranscriptionDeps) *TranscriptionService {
	if d.Applied == nil {
		d.Applied = func(ports.Settings) {}
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &TranscriptionService{deps: d}
}

// TranscriptionProviderView is a provider that can transcribe: an
// OpenAI-compatible provider of the settings. Remote: the sound leaves the
// computer.
type TranscriptionProviderView struct {
	ID     string `json:"id"`
	Remote bool   `json:"remote"`
}

// TranscriptionView is the section. An empty provider is no choice:
// transcription is not configured (E38-16).
type TranscriptionView struct {
	Provider  string                      `json:"provider"`
	Model     string                      `json:"model"`
	Language  string                      `json:"language"`
	Providers []TranscriptionProviderView `json:"providers"`
	// FFmpeg tells whether a system ffmpeg was found.
	FFmpeg bool `json:"ffmpeg"`
	// MaxUploadMiB is the upload limit that applies without it.
	MaxUploadMiB int `json:"maxUploadMiB"`
	// Unavailable is the code the chosen provider is refused with when the
	// transcriber is built (settings.unknown_provider,
	// settings.provider_unsupported, settings.consent_required); "" when
	// the choice builds.
	Unavailable string `json:"unavailable"`
	// Toolkit is the Kleia toolkit, offered next to the providers (ADR
	// 0065); remote when the sound would leave the computer.
	Toolkit *TranscriptionProviderView `json:"toolkit"`
}

// TranscriptionChoiceView is the choice the section saves; an empty
// provider is no choice.
type TranscriptionChoiceView struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// View returns the section.
func (s *TranscriptionService) View(context.Context) (TranscriptionView, error) {
	settings := s.deps.Store.Current()
	t := settings.Transcription
	v := TranscriptionView{
		Provider: t.Provider, Model: t.Model, Language: t.Language,
		Providers: []TranscriptionProviderView{}, MaxUploadMiB: t.UploadLimitMiB(),
		Toolkit: &TranscriptionProviderView{ID: ports.KleiaToolkit, Remote: settings.Toolkit.LeavesMachine()},
	}
	if s.deps.Locator != nil {
		path, err := s.deps.Locator.Locate("ffmpeg")
		v.FFmpeg = err == nil && path != ""
	}
	if coded, ok := errcode.As(remotetranscriber.Check(settings)); ok {
		v.Unavailable = string(coded.Code)
	}
	for _, p := range settings.Providers {
		if p.Kind == "openai" && p.BaseURL != "" {
			v.Providers = append(v.Providers, TranscriptionProviderView{ID: p.ID, Remote: ports.LeavesMachine(p.BaseURL, p.Trusted)})
		}
	}
	return v, nil
}

// SetProvider chooses the transcription provider: no provider leaves
// transcription not configured; a provider needs an OpenAI-compatible
// provider of the settings and a model, the Kleia toolkit
// (ports.KleiaToolkit, ADR 0065) none: its model is its gateway's, and a
// model given with it is not saved.
// Choosing one the sound leaves the computer for stores the
// user's consent, dated, with the address it is given for; it is kept
// while the same provider and model are saved again at the same address.
// A change of provider writes one line to the application log, "none"
// naming no choice. Nothing is sent to the provider.
func (s *TranscriptionService) SetProvider(c TranscriptionChoiceView) error {
	settings := s.deps.Store.Current()
	previous := settings.Transcription
	next := previous
	next.CapabilityChoice, next.ConsentedAt, next.ConsentedTo = ports.CapabilityChoice{}, time.Time{}, ""
	if c.Provider != "" {
		baseURL, trusted, err := endpointOf(settings, c.Provider)
		if err != nil {
			return err
		}
		model := strings.TrimSpace(c.Model)
		if model == "" && c.Provider != ports.KleiaToolkit {
			return fail(errcode.New(errcode.SettingsInvalid).WithFields(
				[]errcode.FieldError{{InstancePath: "/model", Keyword: "required"}}))
		}
		if c.Provider == ports.KleiaToolkit {
			model = ""
		}
		next.CapabilityChoice = ports.CapabilityChoice{Provider: c.Provider, Model: model}
		if ports.LeavesMachine(baseURL, trusted) {
			// The consent holds for the same choice at the same address
			// (the toolkit's: its BaseURL()).
			next.ConsentedAt, next.ConsentedTo = previous.ConsentedAt, baseURL
			if previous.CapabilityChoice != next.CapabilityChoice || previous.ConsentMissing(baseURL, trusted) {
				next.ConsentedAt = s.deps.Now().UTC().Truncate(time.Second)
			}
		}
	}
	settings.Transcription = next
	if err := s.save(settings); err != nil {
		return err
	}
	if previous.Provider != next.Provider {
		slog.Info("provider choice changed", "capability", string(ports.CapabilityTranscription),
			"from", transcriptionChoiceID(previous.CapabilityChoice), "to", transcriptionChoiceID(next.CapabilityChoice))
	}
	return nil
}

// transcriptionChoiceID names a transcription choice in the application
// log: its provider, "none" for no choice (there is no local runtime any
// more, E38-16).
func transcriptionChoiceID(c ports.CapabilityChoice) string {
	if !c.Chosen() {
		return "none"
	}
	return c.Provider
}

var isoLanguage = regexp.MustCompile(`^[a-z]{2}$`)

// SetLanguage sets the language of the speech, an ISO 639-1 code; ""
// detects it.
func (s *TranscriptionService) SetLanguage(language string) error {
	language = strings.TrimSpace(language)
	if language != "" && !isoLanguage.MatchString(language) {
		return fail(errcode.New(errcode.SettingsInvalid).WithFields(
			[]errcode.FieldError{{InstancePath: "/language", Keyword: "pattern"}}))
	}
	settings := s.deps.Store.Current()
	settings.Transcription.Language = language
	return s.save(settings)
}

func (s *TranscriptionService) save(settings ports.Settings) error {
	if err := s.deps.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	s.deps.Applied(settings)
	return nil
}
