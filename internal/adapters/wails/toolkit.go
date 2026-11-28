package wails

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// toolkitHealthTimeout bounds the health probe of the section: a toolkit
// that does not answer is told so quickly.
const toolkitHealthTimeout = 3 * time.Second

// toolkitKeyRef is the keychain reference of the toolkit gateway's key.
const toolkitKeyRef = ports.SecretRef("provider/" + ports.KleiaToolkit)

// The states of the toolkit's health (ToolkitHealthView.State).
const (
	ToolkitUnreachable  = "unreachable"
	ToolkitUnauthorized = "unauthorized"
	ToolkitReady        = "ready"
)

// ToolkitDeps are what the Kleia toolkit section needs.
type ToolkitDeps struct {
	Store SettingsStore
	// Applied is called with the saved settings: the composition root moves
	// the transcriber, the document router and the embedder to the new
	// endpoint.
	Applied func(ports.Settings)
	// Now dates the consents; nil is time.Now.
	Now func() time.Time
	// Health tells whether the toolkit's gateway at t answers
	// grpc.health.v1 (toolkitgrpc.Client.Health, ADR 0084); nil never
	// answers.
	Health func(ctx context.Context, t ports.ToolkitSettings) bool
	// CheckKey tells whether the gateway at t accepts the saved key
	// (toolkitgrpc.Client.CheckKey): settings.provider_unauthorized when it
	// refuses it; nil accepts every key.
	CheckKey func(ctx context.Context, t ports.ToolkitSettings) error
	// Secrets is the keychain the toolkit's key is written to; nil refuses
	// a key with settings.keychain_unavailable.
	Secrets SecretStore
}

// ToolkitService is the "Kleia toolkit" section of the settings (E38-21,
// ADR 0065): the toolkit's base URL, whether it is trusted, its API key,
// the state of its gateway (ADR 0084), and the capabilities that use it.
type ToolkitService struct {
	deps ToolkitDeps
}

// NewToolkitService creates the service.
func NewToolkitService(d ToolkitDeps) *ToolkitService {
	if d.Applied == nil {
		d.Applied = func(ports.Settings) {}
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Health == nil {
		d.Health = func(context.Context, ports.ToolkitSettings) bool { return false }
	}
	return &ToolkitService{deps: d}
}

// ToolkitView is the section: the saved URL ("" is DefaultURL), whether the
// toolkit is trusted, whether content sent to it leaves the computer, the
// capabilities whose choice names it (ports.ToolkitUsers), and whether a
// key is saved for its address (computed, never stored).
type ToolkitView struct {
	URL          string   `json:"url"`
	DefaultURL   string   `json:"defaultURL"`
	Trusted      bool     `json:"trusted"`
	Remote       bool     `json:"remote"`
	Capabilities []string `json:"capabilities"`
	HasKey       bool     `json:"hasKey"`
}

// ToolkitChoiceView is what the section saves. Consent: the user accepted
// that the content of the capabilities using the toolkit leaves the
// computer for this endpoint. APIKey is a key typed in the section, written
// to the keychain and never read back; ClearKey deletes the saved one.
type ToolkitChoiceView struct {
	URL      string `json:"url"`
	Trusted  bool   `json:"trusted"`
	Consent  bool   `json:"consent"`
	APIKey   string `json:"apiKey,omitempty"`
	ClearKey bool   `json:"clearKey,omitempty"`
}

// ToolkitHealthView is the state of the saved toolkit: "unreachable" (its
// gateway does not answer its health check), "unauthorized" (it refuses
// the key, missing or wrong) or "ready".
type ToolkitHealthView struct {
	State string `json:"state"`
}

// View returns the section; it sends nothing to the toolkit.
func (s *ToolkitService) View() ToolkitView {
	settings := s.deps.Store.Current()
	t := settings.Toolkit
	v := ToolkitView{
		URL: t.URL, DefaultURL: ports.DefaultToolkitURL, Trusted: t.Trusted, Remote: t.LeavesMachine(),
		Capabilities: []string{}, HasKey: t.KeyFits(),
	}
	for _, c := range ports.ToolkitUsers(settings) {
		v.Capabilities = append(v.Capabilities, string(c))
	}
	return v
}

// Health tells the saved toolkit's state, bounded to a few seconds: its
// gateway's grpc.health.v1 status, then whether it accepts the saved key
// (Toolkit.CheckKey). Any other failure of the check is unreachable, its
// code logged. The interface calls it after showing the section, which
// never waits for it.
func (s *ToolkitService) Health(ctx context.Context) ToolkitHealthView {
	ctx, cancel := context.WithTimeout(ctx, toolkitHealthTimeout)
	defer cancel()
	t := s.deps.Store.Current().Toolkit
	if !s.deps.Health(ctx, t) {
		return ToolkitHealthView{State: ToolkitUnreachable}
	}
	if s.deps.CheckKey == nil {
		return ToolkitHealthView{State: ToolkitReady}
	}
	err := s.deps.CheckKey(ctx, t)
	if err == nil {
		return ToolkitHealthView{State: ToolkitReady}
	}
	code := errcode.Internal
	if coded, ok := errcode.As(err); ok {
		code = coded.Code
	}
	if code == errcode.SettingsProviderUnauthorized {
		return ToolkitHealthView{State: ToolkitUnauthorized}
	}
	slog.Warn("toolkit key check failed", "kind", ports.KleiaToolkit, "code", string(code))
	return ToolkitHealthView{State: ToolkitUnreachable}
}

// Set saves the toolkit's endpoint: an http or https base URL
// (settings.invalid_url otherwise), "" for the default, whether it is
// trusted, and its API key, in one save (ADR 0084).
//
// A new endpoint (ports.SameEndpoint) withdraws the consents given for the
// previous one, the transcription's and the embedder's when they name the
// toolkit and the document module kleia_toolkit's, and deletes the saved
// key unless a new one is typed; a change of trust withdraws the consents
// too. When content would leave the computer for the new endpoint (off
// loopback, not trusted) and a capability uses the toolkit, the save needs
// the user's consent (settings.consent_required {id: kleia_toolkit}
// without it), recorded, dated, for each of them. A change of key alone
// keeps the consents.
//
// A typed key is written to the keychain and bound to the address saved;
// ClearKey deletes it (both at once is settings.invalid). A key that would
// travel over plain http off loopback, typed or kept, is
// settings.insecure_transport, before any keychain write. A keychain
// failure is settings.keychain_unavailable, with nothing saved. A change
// writes one line to the application log, with the capabilities' names and
// neither address nor key. Nothing is sent to the toolkit.
func (s *ToolkitService) Set(c ToolkitChoiceView) error {
	if c.APIKey != "" && c.ClearKey {
		return fail(errcode.New(errcode.SettingsInvalid))
	}
	url, err := normalizeBaseURL(c.URL)
	if err != nil {
		return fail(err)
	}
	key := strings.TrimSpace(c.APIKey)
	settings := s.deps.Store.Current()
	previous := settings.Toolkit
	next := ports.ToolkitSettings{URL: url, Trusted: c.Trusted, APIKey: previous.APIKey, APIKeyFor: previous.APIKeyFor}
	moved := !ports.SameEndpoint(previous.URL, next.URL)
	endpointChanged := moved || previous.Trusted != next.Trusted
	if !endpointChanged && key == "" && !c.ClearKey {
		return nil
	}
	if err := s.checkToolkitSave(settings, next, c, key, moved, endpointChanged); err != nil {
		return err
	}
	if err := s.storeToolkitKey(&next, previous, key, c.ClearKey || moved); err != nil {
		return err
	}
	settings.Toolkit = next
	users := ports.ToolkitUsers(settings)
	leaves := next.LeavesMachine()
	if endpointChanged {
		withdrawToolkitConsents(&settings)
		if leaves {
			s.consent(&settings, users)
		}
	}
	if err := s.deps.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	s.deps.Applied(settings)
	if endpointChanged {
		slog.Info("toolkit endpoint changed", "kind", ports.KleiaToolkit, "leaves_machine", leaves, "capabilities", users)
	}
	if next.APIKey != previous.APIKey || key != "" {
		slog.Info("toolkit key changed", "kind", ports.KleiaToolkit, "saved", next.APIKey != "")
	}
	return nil
}

// checkToolkitSave refuses a save before anything is written: a key that
// would remain (typed, or kept and fitting the next address) over plain
// http off loopback, then a new endpoint off the computer, used by a
// capability, without the user's consent.
func (s *ToolkitService) checkToolkitSave(settings ports.Settings, next ports.ToolkitSettings, c ToolkitChoiceView, key string, moved, endpointChanged bool) error {
	keeps := key != "" || (!c.ClearKey && !moved && next.KeyFits())
	if keeps && !next.KeyTransportAllowed() {
		return fail(errcode.New(errcode.SettingsInsecureTransport, "id", ports.KleiaToolkit))
	}
	if endpointChanged && next.LeavesMachine() && len(ports.ToolkitUsers(settings)) > 0 && !c.Consent {
		return fail(errcode.New(errcode.SettingsConsentRequired, "id", ports.KleiaToolkit))
	}
	return nil
}

// storeToolkitKey writes a typed key to the keychain, bound to next's
// address, or, with drop, deletes the saved one (a key already gone is
// fine) and clears both references.
func (s *ToolkitService) storeToolkitKey(next *ports.ToolkitSettings, previous ports.ToolkitSettings, key string, drop bool) error {
	ctx := context.Background()
	switch {
	case key != "":
		if s.deps.Secrets == nil {
			return fail(errcode.New(errcode.SettingsKeychainUnavailable))
		}
		if next.APIKey == "" {
			next.APIKey = toolkitKeyRef
		}
		if err := s.deps.Secrets.Set(ctx, next.APIKey, key); err != nil {
			return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
		}
		next.APIKeyFor = next.BaseURL()
	case drop:
		if previous.APIKey != "" {
			if s.deps.Secrets == nil {
				return fail(errcode.New(errcode.SettingsKeychainUnavailable))
			}
			if err := s.deps.Secrets.Delete(ctx, previous.APIKey); err != nil && !errors.Is(err, ports.ErrSecretNotFound) {
				return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
			}
		}
		next.APIKey, next.APIKeyFor = "", ""
	}
	return nil
}

// withdrawToolkitConsents removes the consents given for the toolkit's
// previous endpoint.
func withdrawToolkitConsents(s *ports.Settings) {
	if s.Transcription.Provider == ports.KleiaToolkit {
		s.Transcription.ConsentedAt, s.Transcription.ConsentedTo = time.Time{}, ""
	}
	if s.Knowledge.Embedder.Provider == ports.KleiaToolkit {
		s.Knowledge.Embedder.ConsentedAt = time.Time{}
	}
	if s.Knowledge.Store.Provider == ports.KleiaToolkit {
		s.Knowledge.Store.ConsentedAt = time.Time{}
	}
	if _, given := s.Documents.ConsentedAt[ports.KleiaToolkit]; given {
		s.Documents = s.Documents.Clone()
		delete(s.Documents.ConsentedAt, ports.KleiaToolkit)
	}
}

// consent records the user's consent, dated, for each capability that uses
// the toolkit at its new endpoint.
func (s *ToolkitService) consent(settings *ports.Settings, users []ports.Capability) {
	now := s.deps.Now().UTC().Truncate(time.Second)
	for _, c := range users {
		switch c {
		case ports.CapabilityTranscription:
			settings.Transcription.ConsentedAt = now
			settings.Transcription.ConsentedTo = settings.Toolkit.Provider().BaseURL
		case ports.CapabilityEmbedding:
			settings.Knowledge.Embedder.ConsentedAt = now
		case ports.CapabilityDocumentAnalysis:
			settings.Documents = settings.Documents.Clone()
			if settings.Documents.ConsentedAt == nil {
				settings.Documents.ConsentedAt = map[string]time.Time{}
			}
			settings.Documents.ConsentedAt[ports.KleiaToolkit] = now
		case ports.CapabilityVectorStore:
			settings.Knowledge.Store.ConsentedAt = now
		}
	}
}
