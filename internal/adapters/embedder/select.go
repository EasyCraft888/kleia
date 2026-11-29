package embedder

import (
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ToolkitFactory builds the Kleia toolkit's embedder for the toolkit's
// settings, a model and the size of its vectors: the gateway's client
// (toolkitgrpc.Client.Embedder, ADR 0084).
type ToolkitFactory func(t ports.ToolkitSettings, model string, dimensions int) ports.Embedder

// Select returns the embedder of the user's choice (s.Knowledge.Embedder):
// the provider it names (ports.ResolveProvider; settings.unknown_provider
// when there is none). With no choice there is no embedder:
// embedding.not_configured, never a hidden default (ADR 0057, E38-17). A
// choice of the Kleia toolkit is built by toolkit, over gRPC (ADR 0084);
// it never falls back to another embedder (ADR 0065), is refused (Check)
// when the content would leave the computer with no consent, and is
// settings.provider_unsupported when toolkit is nil.
func Select(s ports.Settings, secrets ports.Secrets, client *Client, toolkit ToolkitFactory) (ports.Embedder, error) {
	c := s.Knowledge.Embedder
	if !c.Chosen() {
		return nil, fmt.Errorf("embedder: %w", errcode.New(errcode.EmbeddingNotConfigured))
	}
	if c.Provider == ports.KleiaToolkit {
		if err := Check(s); err != nil {
			return nil, err
		}
		if toolkit == nil {
			return nil, fmt.Errorf("embedder: no toolkit client: %w", errcode.New(errcode.SettingsProviderUnsupported,
				"id", ports.KleiaToolkit, "capability", string(ports.CapabilityEmbedding)))
		}
		return toolkit(s.Toolkit, ModelOf(c.CapabilityChoice), c.Dimensions), nil
	}
	p, ok := ports.ResolveProvider(s, c.Provider)
	if !ok {
		return nil, fmt.Errorf("embedder: provider %s: %w", c.Provider, errcode.New(errcode.SettingsUnknownProvider, "id", c.Provider))
	}
	if err := Check(s); err != nil {
		return nil, err
	}
	return NewProvider(ProviderOptions{Provider: p, Model: ModelOf(c.CapabilityChoice), Dimensions: c.Dimensions, Secrets: secrets, Client: client})
}

// Check tells whether the embedder choice of s may send content where it
// names: knowledge.embedder_consent_required {id} when it names the Kleia
// toolkit, the toolkit leaves the computer (off loopback, not trusted) and
// the settings hold no consent, as a choice written by hand or a toolkit
// moved since leaves them (E38-21); nil otherwise. Nothing is sent.
func Check(s ports.Settings) error {
	e := s.Knowledge.Embedder
	if e.Provider == ports.KleiaToolkit && s.Toolkit.LeavesMachine() && e.ConsentedAt.IsZero() {
		return fmt.Errorf("embedder: no consent for the toolkit: %w",
			errcode.New(errcode.KnowledgeEmbedderConsentRequired, "id", ports.KleiaToolkit))
	}
	return nil
}

// ModelOf is the model a choice sends: its own, or the toolkit's model
// (ports.ToolkitEmbeddingModel) when it names the toolkit with none.
func ModelOf(c ports.CapabilityChoice) string {
	if c.Model == "" && c.Provider == ports.KleiaToolkit {
		return ports.ToolkitEmbeddingModel
	}
	return c.Model
}
