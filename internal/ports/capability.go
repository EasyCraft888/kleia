package ports

// Capability is a capability of Kleia the user picks a provider or modules
// for (ADR 0057), as the application log and the error codes name it: a
// provider that cannot serve it is refused with the code
// settings.provider_unsupported {id, capability}.
type Capability string

// The capabilities.
const (
	// CapabilityTranscription: turning a recording into text
	// (Transcriber).
	CapabilityTranscription Capability = "transcription"
	// CapabilityEmbedding is the embedding of the semantic search.
	CapabilityEmbedding Capability = "embedding"
	// CapabilityDocumentAnalysis is the text of documents: the gate of
	// document analysis hands them to its one module, the Kleia toolkit
	// (E38-4, ADR 0086).
	CapabilityDocumentAnalysis Capability = "document_analysis"
	// CapabilityVectorStore is where the semantic index lives (E38-12).
	CapabilityVectorStore Capability = "vector_store"
	// CapabilityLightModel is the fast and cheap model of the core's
	// micro-features: suggestions, titles, command summaries (ADR 0098).
	CapabilityLightModel Capability = "light_model"
)
