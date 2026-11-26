package ports

import "time"

// SetupSettings is the setup wizard of the first launch (E38-15): when the
// user went through it to the end, skipping steps or not. Once completed it
// no longer opens on its own; the settings can still reopen it.
type SetupSettings struct {
	// CompletedAt is when the user last finished the wizard; zero: never.
	CompletedAt time.Time
}

// Completed tells whether the user finished the wizard once.
func (s SetupSettings) Completed() bool { return !s.CompletedAt.IsZero() }

// UnconfiguredCapabilities lists, in this order, the capabilities among
// transcription, document analysis and embedding that have no provider:
// no transcription choice, a routing table with no module for any type, no
// embedder choice. The vector store is never listed: its empty choice is
// the local index.
func UnconfiguredCapabilities(s Settings) []Capability {
	var out []Capability
	if !s.Transcription.Chosen() {
		out = append(out, CapabilityTranscription)
	}
	routed := false
	for _, ids := range s.Documents.Table() {
		if len(ids) > 0 {
			routed = true
			break
		}
	}
	if !routed {
		out = append(out, CapabilityDocumentAnalysis)
	}
	if !s.Knowledge.Embedder.Chosen() {
		out = append(out, CapabilityEmbedding)
	}
	return out
}
