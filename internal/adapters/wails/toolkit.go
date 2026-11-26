package wails

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// toolkitHealthTimeout bounds the health probe of the section: a toolkit
// that does not answer is told so quickly.
const toolkitHealthTimeout = 3 * time.Second

// ToolkitDeps are what the Kleia toolkit section needs.
type ToolkitDeps struct {
	Store SettingsStore
	// Applied is called with the saved settings: the composition root moves
	// the transcriber, the document router and the embedder to the new
	// endpoint.
	Applied func(ports.Settings)
	// Now dates the consents; nil is time.Now.
	Now func() time.Time
	// HTTP is the client of the health probe; nil is one bounded to
	// toolkitHealthTimeout.
	HTTP *http.Client
}

// ToolkitService is the "Kleia toolkit" section of the settings (E38-21,
// ADR 0065): the toolkit's base URL, whether it is trusted, whether it
// answers its health route, and the capabilities that use it.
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
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: toolkitHealthTimeout}
	}
	return &ToolkitService{deps: d}
}

// ToolkitView is the section: the saved URL ("" is DefaultURL), whether the
// toolkit is trusted, whether content sent to it leaves the computer, and
// the capabilities whose choice names it (ports.ToolkitUsers).
type ToolkitView struct {
	URL          string   `json:"url"`
	DefaultURL   string   `json:"defaultURL"`
	Trusted      bool     `json:"trusted"`
	Remote       bool     `json:"remote"`
	Capabilities []string `json:"capabilities"`
}

// ToolkitChoiceView is what the section saves. Consent: the user accepted
// that the content of the capabilities using the toolkit leaves the
// computer for this endpoint.
type ToolkitChoiceView struct {
	URL     string `json:"url"`
	Trusted bool   `json:"trusted"`
	Consent bool   `json:"consent"`
}

// ToolkitHealthView tells whether the saved toolkit answered its health
// route.
type ToolkitHealthView struct {
	Answers bool `json:"answers"`
}

// View returns the section; it sends nothing to the toolkit.
func (s *ToolkitService) View() ToolkitView {
	settings := s.deps.Store.Current()
	t := settings.Toolkit
	v := ToolkitView{
		URL: t.URL, DefaultURL: ports.DefaultToolkitURL, Trusted: t.Trusted, Remote: t.LeavesMachine(),
		Capabilities: []string{},
	}
	for _, c := range ports.ToolkitUsers(settings) {
		v.Capabilities = append(v.Capabilities, string(c))
	}
	return v
}

// Health asks the saved toolkit's health route (GET <url>/health), bounded
// to a few seconds: it answers when the route returns 200. The interface
// calls it after showing the section, which never waits for it.
func (s *ToolkitService) Health(ctx context.Context) ToolkitHealthView {
	ctx, cancel := context.WithTimeout(ctx, toolkitHealthTimeout)
	defer cancel()
	url := s.deps.Store.Current().Toolkit.HealthURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ToolkitHealthView{}
	}
	resp, err := s.deps.HTTP.Do(req)
	if err != nil {
		return ToolkitHealthView{}
	}
	_ = resp.Body.Close()
	return ToolkitHealthView{Answers: resp.StatusCode == http.StatusOK}
}

// Set saves the toolkit's endpoint: an http or https base URL
// (settings.invalid_url otherwise), "" for the default, and whether it is
// trusted. A new endpoint withdraws the consents given for the previous
// one: the transcription's and the embedder's when they name the toolkit,
// and the document module kleia_toolkit's. When content would leave the
// computer for the new endpoint (off loopback, not trusted) and a
// capability uses the toolkit, the save needs the user's consent
// (settings.consent_required {id: kleia_toolkit} without it), recorded,
// dated, for each of them. A change writes one line to the application
// log, with the capabilities' names and no address. Nothing is sent to the
// toolkit.
func (s *ToolkitService) Set(c ToolkitChoiceView) error {
	url, err := normalizeBaseURL(c.URL)
	if err != nil {
		return fail(err)
	}
	settings := s.deps.Store.Current()
	previous := settings.Toolkit
	next := ports.ToolkitSettings{URL: url, Trusted: c.Trusted}
	if previous.BaseURL() == next.BaseURL() && previous.Trusted == next.Trusted {
		return nil
	}
	users := ports.ToolkitUsers(settings)
	leaves := next.LeavesMachine()
	if leaves && len(users) > 0 && !c.Consent {
		return fail(errcode.New(errcode.SettingsConsentRequired, "id", ports.KleiaToolkit))
	}
	settings.Toolkit = next
	withdrawToolkitConsents(&settings)
	if leaves {
		s.consent(&settings, users)
	}
	if err := s.deps.Store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	s.deps.Applied(settings)
	slog.Info("toolkit endpoint changed", "kind", ports.KleiaToolkit, "leaves_machine", leaves, "capabilities", users)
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
		}
	}
}
