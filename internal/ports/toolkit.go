package ports

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"
	"strings"
)

// KleiaToolkit is the endpoint kind of the Kleia toolkit (ADR 0065): the
// provider of a CapabilityChoice and the module id of the document routing
// table that name the toolkit. No entry of Settings.Providers may take it.
const KleiaToolkit = "kleia_toolkit"

// DefaultToolkitURL is the base URL of the self-hosted toolkit stack
// (E38-20), used when the settings name none.
const DefaultToolkitURL = "http://127.0.0.1:8765"

// The models the toolkit stack serves, sent when a choice names the
// toolkit with no model (ADR 0065).
const (
	// ToolkitTranscriptionModel is the speech model of the stack's
	// OpenAI-compatible transcription server.
	ToolkitTranscriptionModel = "Systran/faster-whisper-small"
	// ToolkitEmbeddingModel is the embedding model of ADR 0014, served by
	// the stack's llama-server.
	ToolkitEmbeddingModel = "granite-embedding-311m-multilingual-r2"
)

// ToolkitSettings is the endpoint of the Kleia toolkit (ADR 0065): one base
// URL that serves transcription, embeddings and document conversion. The
// zero value is the self-hosted stack on DefaultToolkitURL. It holds
// values only: copying it copies it.
type ToolkitSettings struct {
	// URL is the toolkit's base URL, http or https; empty is
	// DefaultToolkitURL.
	URL string
	// Trusted: the user marked the toolkit as theirs; no consent is asked
	// even off loopback.
	Trusted bool
	// APIKey is the keychain reference of the gateway's key
	// (ToolkitKeyRef of the address it was saved for); empty for a gateway
	// without one (ADR 0084).
	APIKey SecretRef
	// APIKeyFor is the address the key was saved for: it is sent to that
	// host only (KeyFits).
	APIKeyFor string
}

// KeyFits tells whether the saved key may be sent to the toolkit's
// address: a key is saved, was saved for the same host (SameHost), and its
// reference is the one of that host (ToolkitKeyRef), so that a stale or
// hand-edited reference never reads another host's key. An empty binding
// matches nothing.
func (t ToolkitSettings) KeyFits() bool {
	return t.APIKey != "" && SameHost(t.APIKeyFor, t.BaseURL()) && t.APIKey == ToolkitKeyRef(t.BaseURL())
}

// ToolkitKeyRefPrefix is the namespace of the toolkit keys in the keychain:
// every toolkit key reference is under it, and the toolkit section writes
// or deletes no other reference.
const ToolkitKeyRefPrefix = "provider/" + KleiaToolkit

// ToolkitKeyRef is the keychain reference of the toolkit key bound to
// baseURL's host: ToolkitKeyRefPrefix, "/", then the first 16 hex digits of
// the SHA-256 of the host (with its port), lowercased. One reference per
// host: a key saved for a new host never overwrites the one an in-flight
// call to the previous host reads (ADR 0084). "" for a URL without a host.
func ToolkitKeyRef(baseURL string) SecretRef {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.ToLower(u.Host)))
	return SecretRef(ToolkitKeyRefPrefix + "/" + hex.EncodeToString(sum[:])[:16])
}

// IsToolkitKeyRef tells whether ref is under ToolkitKeyRefPrefix.
func IsToolkitKeyRef(ref SecretRef) bool {
	return strings.HasPrefix(string(ref), ToolkitKeyRefPrefix+"/")
}

// KeyTransportAllowed tells whether a key may travel to the toolkit's
// address: over https, or over http to loopback only. Trusted grants no
// exception (ADR 0084).
func (t ToolkitSettings) KeyTransportAllowed() bool {
	u, err := url.Parse(t.BaseURL())
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Scheme, "https") || !LeavesMachine(t.BaseURL(), false)
}

// BaseURL is the toolkit's base URL, without a trailing slash: URL, or
// DefaultToolkitURL when empty.
func (t ToolkitSettings) BaseURL() string {
	u := strings.TrimSpace(t.URL)
	if u == "" {
		u = DefaultToolkitURL
	}
	return strings.TrimRight(u, "/")
}

// LeavesMachine tells whether content sent to the toolkit leaves this
// computer (ADR 0057): off loopback, unless it is marked trusted.
func (t ToolkitSettings) LeavesMachine() bool { return LeavesMachine(t.BaseURL(), t.Trusted) }

// Provider is the toolkit as a model provider, for the clients that speak
// the OpenAI APIs (transcription, embeddings): id and kind KleiaToolkit /
// "openai", base URL "<url>/v1", no key, Local (it costs nothing) and
// Trusted copied.
func (t ToolkitSettings) Provider() ProviderConfig {
	return ProviderConfig{
		ID: KleiaToolkit, Kind: "openai", BaseURL: t.BaseURL() + "/v1",
		Local: true, Trusted: t.Trusted,
	}
}

// ResolveProvider is the provider a capability choice names (ADR 0065):
// the toolkit's endpoint as a provider (ToolkitSettings.Provider) for
// KleiaToolkit, which no provider of the settings may take, otherwise the
// provider of s.Providers with that id; false when there is none. The
// transcriber, the embedder and their settings sections resolve a choice
// through it alone.
func ResolveProvider(s Settings, id string) (ProviderConfig, bool) {
	if id == KleiaToolkit {
		return s.Toolkit.Provider(), true
	}
	for _, p := range s.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return ProviderConfig{}, false
}

// ToolkitUsers are the capabilities whose choice names the toolkit, in a
// fixed order: transcription, document analysis (a type of the effective
// routing table lists the module KleiaToolkit), embedding, vector store. A new toolkit
// address moves them all at once.
func ToolkitUsers(s Settings) []Capability {
	var users []Capability
	if s.Transcription.Provider == KleiaToolkit {
		users = append(users, CapabilityTranscription)
	}
	for _, ids := range s.Documents.Table() {
		if slices.Contains(ids, KleiaToolkit) {
			users = append(users, CapabilityDocumentAnalysis)
			break
		}
	}
	if s.Knowledge.Embedder.Provider == KleiaToolkit {
		users = append(users, CapabilityEmbedding)
	}
	if s.Knowledge.Store.Provider == KleiaToolkit {
		users = append(users, CapabilityVectorStore)
	}
	return users
}
