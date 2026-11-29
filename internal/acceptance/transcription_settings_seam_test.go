package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-3 seam: the only place the steps reach what E38-3 creates, the Wails
// TranscriptionService of the "Transcription" section and the transcriber
// that follows the settings. Until they exist, both functions below fail
// and every transcription settings scenario fails on them. The
// implementation replaces their bodies, and only them; nothing else in the
// steps names the new code. The new fields (TranscriptionSettings'
// CapabilityChoice and ConsentedAt, Transcript.Provider,
// ProviderConfig.Trusted, the YAML keys) are reached by name or through the
// configuration file, so that the steps compile before they exist.
//
// newTranscriptionSection becomes, for instance:
//
//	svc := wails.NewTranscriptionService(wails.TranscriptionDeps{
//		Store: d.Store, Applied: d.Applied, Now: d.Now, Locator: d.Locator,
//	})
//	return transcriptionSectionOver(svc), nil
//
// where the adapter calls View, SetProvider and SetLanguage and converts
// their values through JSON, as Wails sends them.
//
// newFollowingTranscriber becomes the transcriber cmd/assistant shares
// between the session (attachments) and the dictation: built from the
// settings with remotetranscriber.Select (an empty choice is
// transcription.not_configured since E38-16, an unknown id
// settings.unknown_provider, another kind than openai
// settings.provider_unsupported), with the upload limit of
// transcription.max_upload_mib, and rebuilt by Apply on every saved change.

// transcriptionSectionDeps are what the section needs.
type transcriptionSectionDeps struct {
	Store wails.SettingsStore
	// Applied is called with the saved settings: the composition root
	// rebuilds the transcriber from them.
	Applied func(ports.Settings)
	// Now dates the consent.
	Now func() time.Time
	// Locator finds the system ffmpeg, for the section's status line.
	Locator ports.BinaryLocator
}

// transcriptionProviderView is a provider the section offers. Remote: the
// sound leaves the computer.
type transcriptionProviderView struct {
	ID     string `json:"id"`
	Remote bool   `json:"remote"`
}

// transcriptionSectionView is the section, as the interface reads it.
type transcriptionSectionView struct {
	Provider  string                      `json:"provider"`
	Model     string                      `json:"model"`
	Language  string                      `json:"language"`
	Providers []transcriptionProviderView `json:"providers"`
	// FFmpeg tells whether a system ffmpeg was found.
	FFmpeg bool `json:"ffmpeg"`
	// MaxUploadMiB is the upload limit that applies without it.
	MaxUploadMiB int `json:"maxUploadMiB"`
}

// transcriptionChoiceView is what the section saves; an empty provider is
// no choice.
type transcriptionChoiceView struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// transcriptionSection is wails.TranscriptionService, as the steps call it.
type transcriptionSection interface {
	View(ctx context.Context) (transcriptionSectionView, error)
	SetProvider(choice transcriptionChoiceView) error
}

// newTranscriptionSection builds the section (wails.NewTranscriptionService
// once it exists).
func newTranscriptionSection(d transcriptionSectionDeps) (transcriptionSection, error) {
	svc := wails.NewTranscriptionService(wails.TranscriptionDeps{
		Store: d.Store, Applied: d.Applied, Now: d.Now, Locator: d.Locator,
	})
	return transcriptionSectionOver{svc}, nil
}

// transcriptionSectionOver calls the service and converts its values
// through JSON, as Wails sends them.
type transcriptionSectionOver struct{ svc *wails.TranscriptionService }

func (s transcriptionSectionOver) View(ctx context.Context) (transcriptionSectionView, error) {
	v, err := s.svc.View(ctx)
	if err != nil {
		return transcriptionSectionView{}, err
	}
	var out transcriptionSectionView
	return out, overJSON(v, &out)
}

func (s transcriptionSectionOver) SetProvider(c transcriptionChoiceView) error {
	var in wails.TranscriptionChoiceView
	if err := overJSON(c, &in); err != nil {
		return err
	}
	return s.svc.SetProvider(in)
}

// overJSON converts from into to through JSON.
func overJSON(from, to any) error {
	data, err := json.Marshal(from)
	if err != nil {
		return fmt.Errorf("json: %w", err)
	}
	if err := json.Unmarshal(data, to); err != nil {
		return fmt.Errorf("json: %w", err)
	}
	return nil
}

// transcriberRuntime is what the transcriber Kleia builds is given besides
// the settings.
type transcriberRuntime struct {
	Secrets ports.Secrets
	HTTP    *http.Client
	// Locator finds the system ffmpeg; Runner runs it.
	Locator ports.BinaryLocator
	Runner  ports.ProcessRunner
	// Toolkit builds the Kleia toolkit's sender (E45-4): the desktop's
	// gateway client, as cmd/assistant passes it.
	Toolkit func(t ports.ToolkitSettings, model string) remotetranscriber.Sender
}

// followingTranscriber is the transcriber of the attachments and the
// dictation: it transcribes on the current choice, and Apply switches it to
// the choice of saved settings, at once.
type followingTranscriber interface {
	ports.Transcriber
	Apply(s ports.Settings) error
}

// newFollowingTranscriber builds the transcriber from the settings, as
// cmd/assistant does; a choice it cannot build is its error, and the
// transcriber, still returned, fails every transcription with it.
func newFollowingTranscriber(s ports.Settings, rt transcriberRuntime) (followingTranscriber, error) {
	t := remotetranscriber.NewFollowing(remotetranscriber.Options{
		Secrets: rt.Secrets, HTTP: rt.HTTP, Locator: rt.Locator, Runner: rt.Runner, Toolkit: rt.Toolkit,
	})
	return t, t.Apply(s)
}
