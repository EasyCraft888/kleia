package embedder

import (
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ToolkitFactory builds the Kleia toolkit's embedder for the toolkit's
// settings, a model and the size of its vectors: the gateway's client
// (toolkitgrpc.Client.Embedder, ADR 0084).
type ToolkitFactory func(settings ports.ToolkitSettings, model string, dimensions int) ports.Embedder

// Select returns the embedder of the user's choice (settings.Knowledge.Embedder):
// the provider it names (ports.ResolveProvider; settings.unknown_provider
// when there is none). With no choice there is no embedder:
// embedding.not_configured, never a hidden default (ADR 0057, E38-17). A
// choice of the Kleia toolkit is built by toolkit, over gRPC (ADR 0084);
// it never falls back to another embedder (ADR 0065), is refused (Check)
// when the content would leave the computer with no consent, and is
// settings.provider_unsupported when toolkit is nil.
func Select(settings ports.Settings, secrets ports.Secrets, client *Client, toolkit ToolkitFactory) (ports.Embedder, error) {
	embedder := settings.Knowledge.Embedder
	if !embedder.Chosen() {
		return nil, fmt.Errorf("embedder: %w", errcode.New(errcode.EmbeddingNotConfigured))
	}
	if embedder.Provider == ports.KleiaToolkit {
		if err := Check(settings); err != nil {
			return nil, err
		}
		if toolkit == nil {
			return nil, fmt.Errorf("embedder: no toolkit client: %w", errcode.New(errcode.SettingsProviderUnsupported,
				"id", ports.KleiaToolkit, "capability", string(ports.CapabilityEmbedding)))
		}
		return toolkit(settings.Toolkit, ModelOf(embedder.CapabilityChoice), embedder.Dimensions), nil
	}
	provider, ok := ports.ResolveProvider(settings, embedder.Provider)
	if !ok {
		return nil, fmt.Errorf("embedder: provider %s: %w", embedder.Provider, errcode.New(errcode.SettingsUnknownProvider, "id", embedder.Provider))
	}
	if err := Check(settings); err != nil {
		return nil, err
	}
	return NewProvider(ProviderOptions{Provider: provider, Model: ModelOf(embedder.CapabilityChoice), Dimensions: embedder.Dimensions, Secrets: secrets, Client: client})
}

// Check tells whether the embedder choice of settings may send content where it
// names: knowledge.embedder_consent_required {id} when it names the Kleia
// toolkit, the toolkit leaves the computer (off loopback, not trusted) and
// the settings hold no consent, as a choice written by hand or a toolkit
// moved since leaves them (E38-21); nil otherwise. Nothing is sent.
func Check(settings ports.Settings) error {
	embedder := settings.Knowledge.Embedder
	if embedder.Provider == ports.KleiaToolkit && settings.Toolkit.LeavesMachine() && embedder.ConsentedAt.IsZero() {
		return fmt.Errorf("embedder: no consent for the toolkit: %w",
			errcode.New(errcode.KnowledgeEmbedderConsentRequired, "id", ports.KleiaToolkit))
	}
	return nil
}

// ModelOf is the model a choice sends: its own, or the toolkit's model
// (ports.ToolkitEmbeddingModel) when it names the toolkit with none.
func ModelOf(choice ports.CapabilityChoice) string {
	if choice.Model == "" && choice.Provider == ports.KleiaToolkit {
		return ports.ToolkitEmbeddingModel
	}
	return choice.Model
}
