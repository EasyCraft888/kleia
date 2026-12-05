package wails

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// toolkitHealthTimeout bounds the health probe of the section: a toolkit
// that does not answer is told so quickly.
const toolkitHealthTimeout = 3 * time.Second

// The states of the toolkit's health (ToolkitHealthView.State).
const (
	ToolkitUnreachable  = "unreachable"
	ToolkitOutdated     = "outdated"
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
	// Health tells whether the gateway of toolkit answers
	// grpc.health.v1 (toolkitgrpc.Client.Health, ADR 0084); nil never
	// answers.
	Health func(ctx context.Context, toolkit ports.ToolkitSettings) bool
	// Info tells whether the gateway of toolkit serves the API revision this
	// Kleia needs (toolkitgrpc.Client.CheckRevision, E45-6): its version,
	// and settings.toolkit_outdated {id, required, found} when it is older;
	// nil takes every gateway as current.
	Info func(ctx context.Context, toolkit ports.ToolkitSettings) (version string, err error)
	// CheckKey tells whether the gateway of toolkit accepts the saved key
	// (toolkitgrpc.Client.CheckKey): settings.provider_unauthorized when it
	// refuses it; nil accepts every key.
	CheckKey func(ctx context.Context, toolkit ports.ToolkitSettings) error
	// Secrets is the keychain the toolkit's key is written to; nil refuses
	// a key with settings.keychain_unavailable.
	Secrets SecretStore
}

// ToolkitService is the "Kleia toolkit" section of the settings (E38-21,
// ADR 0065): the toolkit's base URL, whether it is trusted, its API key,
// the state of its gateway (ADR 0084), and the capabilities that use it.
type ToolkitService struct {
	dependencies ToolkitDeps
}

// NewToolkitService creates the service.
func NewToolkitService(dependencies ToolkitDeps) *ToolkitService {
	if dependencies.Applied == nil {
		dependencies.Applied = func(ports.Settings) {}
	}
	if dependencies.Now == nil {
		dependencies.Now = time.Now
	}
	if dependencies.Health == nil {
		dependencies.Health = func(context.Context, ports.ToolkitSettings) bool { return false }
	}
	return &ToolkitService{dependencies: dependencies}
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
// gateway does not answer its health check), "outdated" (it serves an API
// revision below the one this Kleia needs: ServerVersion is its version,
// "" when it reports none, RequiredRevision the revision needed),
// "unauthorized" (it refuses the key, missing or wrong) or "ready".
type ToolkitHealthView struct {
	State            string `json:"state"`
	ServerVersion    string `json:"serverVersion,omitempty"`
	RequiredRevision int    `json:"requiredRevision,omitempty"`
}

// View returns the section; it sends nothing to the toolkit.
func (service *ToolkitService) View() ToolkitView {
	settings := service.dependencies.Store.Current()
	toolkit := settings.Toolkit
	view := ToolkitView{
		URL: toolkit.URL, DefaultURL: ports.DefaultToolkitURL, Trusted: toolkit.Trusted, Remote: toolkit.LeavesMachine(),
		Capabilities: []string{}, HasKey: toolkit.KeyFits(),
	}
	for _, capability := range ports.ToolkitUsers(settings) {
		view.Capabilities = append(view.Capabilities, string(capability))
	}
	return view
}

// Health tells the saved toolkit's state, bounded to a few seconds: its
// gateway's grpc.health.v1 status, then its API revision (Toolkit.Info),
// then whether it accepts the saved key (Toolkit.CheckKey). A failure of
// Info other than an outdated gateway does not decide the state; any other
// failure of the key check is unreachable, its code logged. The interface
// calls it after showing the section, which never waits for it.
func (service *ToolkitService) Health(ctx context.Context) ToolkitHealthView {
	ctx, cancel := context.WithTimeout(ctx, toolkitHealthTimeout)
	defer cancel()
	toolkit := service.dependencies.Store.Current().Toolkit
	if !service.dependencies.Health(ctx, toolkit) {
		return ToolkitHealthView{State: ToolkitUnreachable}
	}
	if view, outdated := service.outdated(ctx, toolkit); outdated {
		return view
	}
	if service.dependencies.CheckKey == nil {
		return ToolkitHealthView{State: ToolkitReady}
	}
	err := service.dependencies.CheckKey(ctx, toolkit)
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

// outdated is the outdated state of the gateway of toolkit, when Info says so.
func (service *ToolkitService) outdated(ctx context.Context, toolkit ports.ToolkitSettings) (ToolkitHealthView, bool) {
	if service.dependencies.Info == nil {
		return ToolkitHealthView{}, false
	}
	version, err := service.dependencies.Info(ctx, toolkit)
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.SettingsToolkitOutdated {
		return ToolkitHealthView{}, false
	}
	required, _ := strconv.Atoi(coded.Params["required"])
	return ToolkitHealthView{State: ToolkitOutdated, ServerVersion: version, RequiredRevision: required}, true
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
// A typed key is written to the keychain under the reference of the host
// it is saved for (ports.ToolkitKeyRef), then the configuration names that
// reference and that address, then the previous reference, if another, is
// deleted: a call still holding the previous settings reads the previous
// key or none, never the new one (ADR 0084). ClearKey deletes the saved
// key after the save (both at once is settings.invalid). The service
// writes and deletes only references under ports.ToolkitKeyRefPrefix. A key
// that would travel over plain http off loopback, typed or kept, is
// settings.insecure_transport, before any keychain write. A keychain that
// fails to write, or is missing for a key to write or delete, is
// settings.keychain_unavailable, with nothing saved; a failed save deletes
// the reference just written when it is a new one; a previous key that
// cannot be deleted after the save is logged. A change writes one line to
// the application log, with the capabilities' names and neither address
// nor key. Nothing is sent to the toolkit.
func (service *ToolkitService) Set(choice ToolkitChoiceView) error {
	if choice.APIKey != "" && choice.ClearKey {
		return fail(errcode.New(errcode.SettingsInvalid))
	}
	url, err := normalizeBaseURL(choice.URL)
	if err != nil {
		return fail(err)
	}
	key := strings.TrimSpace(choice.APIKey)
	settings := service.dependencies.Store.Current()
	previous := settings.Toolkit
	next := ports.ToolkitSettings{URL: url, Trusted: choice.Trusted, APIKey: previous.APIKey, APIKeyFor: previous.APIKeyFor}
	moved := !ports.SameEndpoint(previous.URL, next.URL)
	endpointChanged := moved || previous.Trusted != next.Trusted
	if !endpointChanged && key == "" && !choice.ClearKey {
		return nil
	}
	if err := service.checkToolkitSave(settings, next, choice, key, moved, endpointChanged); err != nil {
		return err
	}
	written, err := service.writeToolkitKey(&next, previous, key, choice.ClearKey || moved)
	if err != nil {
		return err
	}
	settings.Toolkit = next
	users := ports.ToolkitUsers(settings)
	leaves := next.LeavesMachine()
	if endpointChanged {
		withdrawToolkitConsents(&settings)
		if leaves {
			service.consent(&settings, users)
		}
	}
	if err := service.dependencies.Store.Save(settings); err != nil {
		if written != "" && written != previous.APIKey {
			service.deleteToolkitKey(written)
		}
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	if previous.APIKey != "" && previous.APIKey != next.APIKey {
		service.deleteToolkitKey(previous.APIKey)
	}
	service.dependencies.Applied(settings)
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
func (service *ToolkitService) checkToolkitSave(settings ports.Settings, next ports.ToolkitSettings, choice ToolkitChoiceView, key string, moved, endpointChanged bool) error {
	keeps := key != "" || (!choice.ClearKey && !moved && next.KeyFits())
	if keeps && !next.KeyTransportAllowed() {
		return fail(errcode.New(errcode.SettingsInsecureTransport, "id", ports.KleiaToolkit))
	}
	if endpointChanged && next.LeavesMachine() && len(ports.ToolkitUsers(settings)) > 0 && !choice.Consent {
		return fail(errcode.New(errcode.SettingsConsentRequired, "id", ports.KleiaToolkit))
	}
	return nil
}

// writeToolkitKey writes a typed key to the keychain under the reference
// of next's host and binds next to it, returning that reference; with drop
// it clears next's reference, the saved key being deleted after the save.
// A keychain missing for either, or failing to write, is
// settings.keychain_unavailable.
func (service *ToolkitService) writeToolkitKey(next *ports.ToolkitSettings, previous ports.ToolkitSettings, key string, drop bool) (ports.SecretRef, error) {
	switch {
	case key != "":
		reference := ports.ToolkitKeyRef(next.BaseURL())
		if service.dependencies.Secrets == nil || reference == "" {
			return "", fail(errcode.New(errcode.SettingsKeychainUnavailable))
		}
		if err := service.dependencies.Secrets.Set(context.Background(), reference, key); err != nil {
			return "", fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
		}
		next.APIKey, next.APIKeyFor = reference, next.BaseURL()
		return reference, nil
	case drop:
		if previous.APIKey != "" && service.dependencies.Secrets == nil {
			return "", fail(errcode.New(errcode.SettingsKeychainUnavailable))
		}
		next.APIKey, next.APIKeyFor = "", ""
	}
	return "", nil
}

// deleteToolkitKey deletes a toolkit key reference, best effort: a key
// already gone is fine, another failure is logged without the reference's
// host. A reference outside ports.ToolkitKeyRefPrefix is never touched.
func (service *ToolkitService) deleteToolkitKey(reference ports.SecretRef) {
	if service.dependencies.Secrets == nil || !ports.IsToolkitKeyRef(reference) {
		return
	}
	err := service.dependencies.Secrets.Delete(context.Background(), reference)
	if err != nil && !errors.Is(err, ports.ErrSecretNotFound) {
		slog.Warn("toolkit key not deleted", "kind", ports.KleiaToolkit, "code", string(errcode.SettingsKeychainUnavailable))
	}
}

// withdrawToolkitConsents removes the consents given for the toolkit's
// previous endpoint.
func withdrawToolkitConsents(settings *ports.Settings) {
	if settings.Transcription.Provider == ports.KleiaToolkit {
		settings.Transcription.ConsentedAt, settings.Transcription.ConsentedTo = time.Time{}, ""
	}
	if settings.Knowledge.Embedder.Provider == ports.KleiaToolkit {
		settings.Knowledge.Embedder.ConsentedAt = time.Time{}
	}
	if settings.Knowledge.Store.Provider == ports.KleiaToolkit {
		settings.Knowledge.Store.ConsentedAt = time.Time{}
	}
	if _, given := settings.Documents.ConsentedAt[ports.KleiaToolkit]; given {
		settings.Documents = settings.Documents.Clone()
		delete(settings.Documents.ConsentedAt, ports.KleiaToolkit)
	}
}

// consent records the user's consent, dated, for each capability that uses
// the toolkit at its new endpoint.
func (service *ToolkitService) consent(settings *ports.Settings, users []ports.Capability) {
	now := service.dependencies.Now().UTC().Truncate(time.Second)
	for _, capability := range users {
		switch capability {
		case ports.CapabilityTranscription:
			settings.Transcription.ConsentedAt = now
			settings.Transcription.ConsentedTo = settings.Toolkit.BaseURL()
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
		case ports.CapabilityLightModel:
			// Not a toolkit user and no consent: switching a micro-feature
			// on is the consent (ADR 0098).
		}
	}
}
