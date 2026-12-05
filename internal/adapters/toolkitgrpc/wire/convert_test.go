package wire_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

func TestCapabilitiesRoundTrip(t *testing.T) {
	all := []ports.Capability{ports.CapabilityEmbedding, ports.CapabilityDocumentAnalysis, ports.CapabilityTranscription, ports.CapabilityVectorStore, ports.CapabilityLightModel}
	wireCapabilities := wire.CapabilitiesToProto(append(slices.Clone(all), "unknown"))
	if len(wireCapabilities) != len(all) {
		t.Fatalf("to proto %v", wireCapabilities)
	}
	if got := wire.CapabilitiesFromProto(append(wireCapabilities, toolkitpb.Capability(99))); !slices.Equal(got, all) {
		t.Errorf("from proto %v", got)
	}
}

func TestPurposeRoundTrip(t *testing.T) {
	for _, purpose := range []ports.EmbedPurpose{ports.EmbedDocument, ports.EmbedQuery} {
		if got := wire.PurposeFromProto(wire.PurposeToProto(purpose)); got != purpose {
			t.Errorf("%s came back as %s", purpose, got)
		}
	}
	if wire.PurposeFromProto(toolkitpb.EmbedPurpose_EMBED_PURPOSE_UNSPECIFIED) != ports.EmbedDocument {
		t.Error("unspecified is not a document")
	}
}

func TestVectorsRoundTrip(t *testing.T) {
	vectors := [][]float32{{1, 2}, {3, 4}}
	got := wire.VectorsFromProto(wire.VectorsToProto(vectors))
	if len(got) != 2 || !slices.Equal(got[1], vectors[1]) {
		t.Errorf("vectors %v", got)
	}
}
