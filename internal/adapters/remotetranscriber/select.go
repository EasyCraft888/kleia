package remotetranscriber

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Select returns the transcriber of the transcription choice of s (E38-3):
// the provider it names, with o's keychain, HTTP client, system ffmpeg and
// upload limit (settings.unknown_provider when the settings declare none,
// settings.provider_unsupported when it cannot transcribe), the Kleia
// toolkit for kleia_toolkit (ADR 0065, 0084) on the model its gateway
// serves, whatever model the choice names (only the server knows it), sent
// through o.Toolkit's sender (its gateway's jobs;
// settings.provider_unsupported without one);
// transcription.not_configured for an empty choice (ADR 0057, E38-16).
func Select(s ports.Settings, o Options) (ports.Transcriber, error) {
	c := s.Transcription.CapabilityChoice
	if !c.Chosen() {
		return nil, errcode.Wrap(errcode.TranscriptionNotConfigured,
			fmt.Errorf("remotetranscriber: no provider chosen: %w", ports.ErrTranscriberUnavailable))
	}
	o.Model = c.Model
	if c.Provider == ports.KleiaToolkit {
		// The toolkit is no provider (ADR 0084 § Deployment): its gateway's
		// sender, the provider only naming it, on the model the gateway
		// serves: the desktop names none (ADR 0084, amended).
		o.Model = ""
		if o.Toolkit == nil {
			return nil, unsupported(ports.KleiaToolkit, fmt.Errorf("remotetranscriber: no toolkit client: %w", ports.ErrTranscriberUnavailable))
		}
		o.Provider = ports.ProviderConfig{ID: ports.KleiaToolkit}
		o.Sender = o.Toolkit(s.Toolkit, o.Model)
	} else {
		p, err := chosen(s)
		if err != nil {
			return nil, err
		}
		o.Provider = p
	}
	t, err := New(o)
	if err != nil {
		return nil, err // a nil interface, never a nil *Transcriber in one
	}
	return t, nil
}

// chosen is the provider of the settings the transcription choice of s
// names; settings.unknown_provider when there is none (kleia_toolkit is
// never one).
func chosen(s ports.Settings) (ports.ProviderConfig, error) {
	id := s.Transcription.Provider
	p, ok := ports.ResolveProvider(s, id)
	if !ok {
		return ports.ProviderConfig{}, fmt.Errorf("remotetranscriber: provider %s: %w", id,
			errcode.New(errcode.SettingsUnknownProvider, "id", id))
	}
	return p, nil
}

// Check tells whether the transcription choice of s can be built, without
// building it: nil for an empty choice; settings.unknown_provider {id}
// when the settings declare no such provider; settings.provider_unsupported
// {id, capability} when it cannot transcribe; settings.consent_required
// {id} when the sound would leave the computer with no consent given for
// the provider's address (a hand-written choice, a provider moved
// elsewhere since the consent). The Kleia toolkit needs no consent on
// loopback or when trusted, else one given for its address
// (Toolkit.BaseURL(); one given for "<url>/v1" before E45-7 no longer
// holds, and is asked again).
func Check(s ports.Settings) error {
	t := s.Transcription
	if !t.Chosen() {
		return nil
	}
	if t.Provider == ports.KleiaToolkit {
		if t.ConsentMissing(s.Toolkit.BaseURL(), s.Toolkit.Trusted) {
			return consentRequired(ports.KleiaToolkit)
		}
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
	if t.ConsentMissing(p.BaseURL, p.Trusted) {
		return consentRequired(p.ID)
	}
	return nil
}

// consentRequired is the refusal of a choice whose sound would leave the
// computer with no consent for its address.
func consentRequired(id string) error {
	return errcode.Wrap(errcode.SettingsConsentRequired,
		fmt.Errorf("remotetranscriber: no consent for %s: %w", id, ports.ErrTranscriberUnavailable), "id", id)
}

// Following is the transcriber of the attachments and the dictation: it
// transcribes on the choice of the settings it was last applied, and Apply
// switches it at once, with no restart. A transcription in flight finishes
// on the transcriber it started on.
type Following struct {
	base Options

	// applying covers a whole Apply: two saves applied at once are built
	// one after the other, the last one read winning.
	applying sync.Mutex
	mu       sync.RWMutex
	current  ports.Transcriber
}

var _ ports.Transcriber = (*Following)(nil)

// NewFollowing returns the transcriber over the options every provider
// gets (keychain, HTTP client, system ffmpeg); it transcribes nothing until
// Apply.
func NewFollowing(base Options) *Following {
	return &Following{base: base, current: refused{fmt.Errorf("remotetranscriber: no settings applied: %w", ports.ErrTranscriberUnavailable)}}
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
	return Select(s, o)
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
