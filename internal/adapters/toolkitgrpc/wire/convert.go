package wire

import (
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// MaxMessageSize bounds a message the gateway sends: its server's send
// limit and the desktop client's receive limit (ADR 0084 § Transport).
const MaxMessageSize = 64 << 20

// capabilities maps the port's capabilities to the proto's.
var capabilities = map[ports.Capability]toolkitpb.Capability{
	ports.CapabilityEmbedding:        toolkitpb.Capability_CAPABILITY_EMBEDDING,
	ports.CapabilityDocumentAnalysis: toolkitpb.Capability_CAPABILITY_DOCUMENT_ANALYSIS,
	ports.CapabilityTranscription:    toolkitpb.Capability_CAPABILITY_TRANSCRIPTION,
	ports.CapabilityVectorStore:      toolkitpb.Capability_CAPABILITY_VECTOR_STORE,
}

// CapabilitiesToProto converts capabilities; an unknown one is dropped.
func CapabilitiesToProto(cs []ports.Capability) []toolkitpb.Capability {
	out := make([]toolkitpb.Capability, 0, len(cs))
	for _, c := range cs {
		if p, ok := capabilities[c]; ok {
			out = append(out, p)
		}
	}
	return out
}

// CapabilitiesFromProto converts capabilities; an unknown one (a newer
// gateway's) is dropped.
func CapabilitiesFromProto(ps []toolkitpb.Capability) []ports.Capability {
	out := make([]ports.Capability, 0, len(ps))
	for _, p := range ps {
		for c, q := range capabilities {
			if p == q {
				out = append(out, c)
			}
		}
	}
	return out
}

// PurposeToProto converts an embedding purpose.
func PurposeToProto(p ports.EmbedPurpose) toolkitpb.EmbedPurpose {
	if p == ports.EmbedQuery {
		return toolkitpb.EmbedPurpose_EMBED_PURPOSE_QUERY
	}
	return toolkitpb.EmbedPurpose_EMBED_PURPOSE_DOCUMENT
}

// PurposeFromProto converts an embedding purpose; unspecified is a document,
// the purpose that adds no query prompt.
func PurposeFromProto(p toolkitpb.EmbedPurpose) ports.EmbedPurpose {
	if p == toolkitpb.EmbedPurpose_EMBED_PURPOSE_QUERY {
		return ports.EmbedQuery
	}
	return ports.EmbedDocument
}

// VectorsToProto converts vectors.
func VectorsToProto(vs [][]float32) []*toolkitpb.Vector {
	out := make([]*toolkitpb.Vector, len(vs))
	for i, v := range vs {
		out[i] = &toolkitpb.Vector{Values: v}
	}
	return out
}

// VectorsFromProto converts vectors.
func VectorsFromProto(vs []*toolkitpb.Vector) [][]float32 {
	out := make([][]float32, len(vs))
	for i, v := range vs {
		out[i] = v.GetValues()
	}
	return out
}
