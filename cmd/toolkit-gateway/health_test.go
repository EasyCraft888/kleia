package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/gateway"
)

// Each configured upstream gets a probe, on its own health route.
func TestTheProbesFollowTheEnvironment(t *testing.T) {
	var asked []string
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		asked = append(asked, request.URL.Path)
		if request.URL.Path == "/speaches/health" {
			writer.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer upstream.Close()
	probes := upstreamProbes(gateway.Config{
		EmbeddingsURL: upstream.URL + "/embeddings", DoclingURL: upstream.URL + "/docling",
		PandocURL: upstream.URL + "/pandoc", SpeachesURL: upstream.URL + "/speaches", QdrantURL: upstream.URL,
		LightModelURL: upstream.URL + "/light",
	})
	var names, down []string
	for _, probe := range probes {
		names = append(names, probe.Name)
		if err := probe.Check(context.Background()); err != nil {
			down = append(down, probe.Name)
		}
	}
	if !slices.Equal(names, []string{"embeddings", "docling", "pandoc", "speaches", "light_model", "qdrant"}) {
		t.Errorf("probes %v", names)
	}
	if !slices.Equal(down, []string{"speaches"}) {
		t.Errorf("down %v", down)
	}
	if !slices.Equal(asked, []string{"/embeddings/health", "/docling/health", "/pandoc/version", "/speaches/health", "/light/health"}) {
		t.Errorf("asked %v", asked)
	}
	if none := upstreamProbes(gateway.Config{}); len(none) != 0 {
		t.Errorf("probes without upstream: %d", len(none))
	}
}

// An upstream that is gone fails its probe, HTTP or TCP.
func TestAProbeFailsWhenItsUpstreamIsGone(t *testing.T) {
	upstream := httptest.NewServer(http.NotFoundHandler())
	address := upstream.URL
	upstream.Close()
	for _, probe := range upstreamProbes(gateway.Config{DoclingURL: address, QdrantURL: address}) {
		if err := probe.Check(context.Background()); err == nil {
			t.Errorf("%s: answered", probe.Name)
		}
	}
}
