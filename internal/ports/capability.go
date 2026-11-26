package ports

// Capability is a capability of Kleia the user picks a provider or modules
// for (ADR 0057), as the application log and the error codes name it.
type Capability string

// The capabilities.
const (
	// CapabilityEmbedding is the embedding of the semantic search.
	CapabilityEmbedding Capability = "embedding"
	// CapabilityDocumentAnalysis is the text of documents: the router of
	// document analysis walks the modules of the routing table for it
	// (E38-4).
	CapabilityDocumentAnalysis Capability = "document_analysis"
)
