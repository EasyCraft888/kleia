package remotetranscriber

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Select returns the transcriber of the transcription choice of s (E38-3):
// the provider it names, with o's keychain, HTTP client, system ffmpeg and
// upload limit (settings.unknown_provider when the settings declare none,
// settings.provider_unsupported when it cannot transcribe), the Kleia
// toolkit's endpoint for kleia_toolkit (ADR 0065), on the toolkit's model
// when the choice names none, or local for an empty choice, until E38-16
// removes it (ADR 0057, the transition).
func Select(s ports.Settings, local ports.Transcriber, o Options) (ports.Transcriber, error) {
	c := s.Transcription.CapabilityChoice
	if !c.Chosen() {
		if local == nil {
			return nil, fmt.Errorf("remotetranscriber: no local runtime: %w", ports.ErrTranscriberUnavailable)
		}
		return local, nil
	}
	p, err := chosen(s)
	if err != nil {
		return nil, err
	}
	o.Provider, o.Model = p, c.Model
	if p.ID == ports.KleiaToolkit && strings.TrimSpace(o.Model) == "" {
		o.Model = ports.ToolkitTranscriptionModel
	}
	t, err := New(o)
	if err != nil {
		return nil, err // a nil interface, never a nil *Transcriber in one
	}
	return t, nil
}

// chosen is the provider the transcription choice of s names: the
// toolkit's endpoint for kleia_toolkit, which no provider of the settings
// may take, else the provider of the settings with that id
// (settings.unknown_provider when there is none).
func chosen(s ports.Settings) (ports.ProviderConfig, error) {
	id := s.Transcription.Provider
	if id == ports.KleiaToolkit {
		return s.Toolkit.Provider(), nil
	}
	i := slices.IndexFunc(s.Providers, func(p ports.ProviderConfig) bool { return p.ID == id })
	if i < 0 {
		return ports.ProviderConfig{}, fmt.Errorf("remotetranscriber: provider %s: %w", id,
			errcode.New(errcode.SettingsUnknownProvider, "id", id))
	}
	return s.Providers[i], nil
}

// Check tells whether the transcription choice of s can be built, without
// building it: nil for an empty choice; settings.unknown_provider {id}
// when the settings declare no such provider; settings.provider_unsupported
// {id, capability} when it cannot transcribe; settings.consent_required
// {id} when the sound would leave the computer with no consent given for
// the provider's address (a hand-written choice, a provider moved
// elsewhere since the consent). The Kleia toolkit is checked as the
// provider its endpoint is: no consent on loopback or when trusted, else
// one given for "<toolkit URL>/v1".
func Check(s ports.Settings) error {
	t := s.Transcription
	if !t.Chosen() {
		return nil
	}
	p, err := chosen(s)
	if err != nil {
		return err
	}
	if p.Kind != "openai" || strings.TrimSpace(p.BaseURL) == "" {
		return unsupported(p.ID, fmt.Errorf("remotetranscriber: provider of kind %q at %q: %w",
			p.Kind, p.BaseURL, ports.ErrTranscriberUnavailable))
	}
	if t.ConsentMissing(p) {
		return errcode.Wrap(errcode.SettingsConsentRequired,
			fmt.Errorf("remotetranscriber: no consent for %s: %w", p.ID, ports.ErrTranscriberUnavailable), "id", p.ID)
	}
	return nil
}

// Following is the transcriber of the attachments and the dictation: it
// transcribes on the choice of the settings it was last applied, and Apply
// switches it at once, with no restart. A transcription in flight finishes
// on the transcriber it started on.
type Following struct {
	local ports.Transcriber
	base  Options

	// applying covers a whole Apply: two saves applied at once are built
	// one after the other, the last one read winning.
	applying sync.Mutex
	mu       sync.RWMutex
	current  ports.Transcriber
}

var _ ports.Transcriber = (*Following)(nil)

// NewFollowing returns the transcriber over this computer's runtime and the
// options every provider gets (keychain, HTTP client, system ffmpeg); it
// transcribes nothing until Apply.
func NewFollowing(local ports.Transcriber, base Options) *Following {
	return &Following{local: local, base: base, current: refused{fmt.Errorf("remotetranscriber: no settings applied: %w", ports.ErrTranscriberUnavailable)}}
}

// Apply builds the transcriber of s's choice, with the upload limit of the
// settings, and transcribes on it from now on. A choice it cannot build
// (Check, Select) is its error, and every transcription fails with it
// until a choice that builds is applied: nothing is sent to a provider the
// user no longer chose, nor without their consent.
func (f *Following) Apply(s ports.Settings) error {
	return f.Refresh(func() ports.Settings { return s })
}

// Refresh is Apply on the settings current returns, read once the previous
// Apply is done: the composition root passes the store's Current, so that
// the transcriber always ends on the last saved settings.
func (f *Following) Refresh(current func() ports.Settings) error {
	f.applying.Lock()
	defer f.applying.Unlock()
	s := current()
	t, err := f.build(s)
	if err != nil {
		t = refused{err}
	}
	f.mu.Lock()
	f.current = t
	f.mu.Unlock()
	return err
}

func (f *Following) build(s ports.Settings) (ports.Transcriber, error) {
	if err := Check(s); err != nil {
		return nil, err
	}
	o := f.base
	o.MaxUploadBytes = int64(s.Transcription.UploadLimitMiB()) << 20
	return Select(s, f.local, o)
}

// Transcribe transcribes on the current choice.
func (f *Following) Transcribe(ctx context.Context, req ports.TranscribeRequest, progress func(percent int)) (ports.Transcript, error) {
	f.mu.RLock()
	t := f.current
	f.mu.RUnlock()
	return t.Transcribe(ctx, req, progress) //nolint:wrapcheck // the chosen transcriber's error, coded by it
}

// refused is a choice that could not be built: every transcription fails
// with its error.
type refused struct{ err error }

func (r refused) Transcribe(context.Context, ports.TranscribeRequest, func(int)) (ports.Transcript, error) {
	return ports.Transcript{}, r.err
}
