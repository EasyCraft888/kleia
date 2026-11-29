package wire_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

func TestCapabilitiesRoundTrip(t *testing.T) {
	all := []ports.Capability{ports.CapabilityEmbedding, ports.CapabilityDocumentAnalysis, ports.CapabilityTranscription, ports.CapabilityVectorStore}
	p := wire.CapabilitiesToProto(append(slices.Clone(all), "unknown"))
	if len(p) != len(all) {
		t.Fatalf("to proto %v", p)
	}
	if got := wire.CapabilitiesFromProto(append(p, toolkitpb.Capability(99))); !slices.Equal(got, all) {
		t.Errorf("from proto %v", got)
	}
}

func TestPurposeRoundTrip(t *testing.T) {
	for _, p := range []ports.EmbedPurpose{ports.EmbedDocument, ports.EmbedQuery} {
		if got := wire.PurposeFromProto(wire.PurposeToProto(p)); got != p {
			t.Errorf("%s came back as %s", p, got)
		}
	}
	if wire.PurposeFromProto(toolkitpb.EmbedPurpose_EMBED_PURPOSE_UNSPECIFIED) != ports.EmbedDocument {
		t.Error("unspecified is not a document")
	}
}

func TestVectorsRoundTrip(t *testing.T) {
	vs := [][]float32{{1, 2}, {3, 4}}
	got := wire.VectorsFromProto(wire.VectorsToProto(vs))
	if len(got) != 2 || !slices.Equal(got[1], vs[1]) {
		t.Errorf("vectors %v", got)
	}
}
