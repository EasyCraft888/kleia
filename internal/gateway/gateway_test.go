package gateway_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

func withEmbedder(dimensions int) (*gateway.Gateway, *embeddertest.Embedder) {
	embedder := embeddertest.New(ports.EmbeddingModel{ID: "upstream", Dimensions: dimensions})
	return gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Embedder: embedder}, Version: "1.2.3"}), embedder
}

func TestInfoListsTheConfiguredCapabilities(t *testing.T) {
	toolkitGateway, _ := withEmbedder(4)
	got := toolkitGateway.Info()
	if got.Version != "1.2.3" || got.APIRevision != gateway.APIRevision || !slices.Equal(got.Capabilities, []ports.Capability{ports.CapabilityEmbedding}) {
		t.Errorf("info %+v", got)
	}
	empty := gateway.New(gateway.Dependencies{}).Info()
	if empty.Capabilities == nil || len(empty.Capabilities) != 0 {
		t.Errorf("no upstream: %+v", empty)
	}
}

func TestEmbedAcceptsTheServedModelOnly(t *testing.T) {
	toolkitGateway, embedder := withEmbedder(4)
	for _, model := range []string{"", ports.ToolkitEmbeddingModel} {
		vectors, err := toolkitGateway.Embed(context.Background(), model, ports.EmbedQuery, []string{"a", "b"})
		if err != nil || len(vectors) != 2 || len(vectors[0]) != 4 {
			t.Fatalf("%q: %v, %v", model, vectors, err)
		}
	}
	if calls := embedder.Calls(); len(calls) != 2 || calls[0].Purpose != ports.EmbedQuery {
		t.Errorf("calls %+v", calls)
	}
	_, err := toolkitGateway.Embed(context.Background(), "other", ports.EmbedQuery, []string{"a"})
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.SettingsProviderUnsupported || coded.Params["id"] != ports.KleiaToolkit || coded.Params["capability"] != "embedding" {
		t.Errorf("another model: %v", err)
	}
	if errors.Is(err, gateway.ErrNotConfigured) {
		t.Error("a refused model is not an unconfigured upstream")
	}
	if len(embedder.Calls()) != 2 {
		t.Error("a refused model was embedded")
	}
	if vectors, err := toolkitGateway.Embed(context.Background(), "", ports.EmbedQuery, nil); vectors != nil || err != nil {
		t.Errorf("empty batch: %v, %v", vectors, err)
	}
}

func TestEmbedFailures(t *testing.T) {
	toolkitGateway, embedder := withEmbedder(4)
	embedder.Fail(ports.ErrEmbeddingRateLimited)
	if _, err := toolkitGateway.Embed(context.Background(), "", ports.EmbedDocument, []string{"x"}); !errors.Is(err, ports.ErrEmbeddingRateLimited) {
		t.Errorf("upstream failure: %v", err)
	}
	none := gateway.New(gateway.Dependencies{})
	_, err := none.Embed(context.Background(), "", ports.EmbedDocument, []string{"x"})
	if coded, ok := errcode.As(err); !errors.Is(err, gateway.ErrNotConfigured) || !ok || coded.Code != errcode.SettingsProviderUnsupported {
		t.Errorf("no upstream: %v", err)
	}
	if _, err := none.EmbeddingModel(context.Background()); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("no upstream model: %v", err)
	}
}

func TestEmbeddingModelIsMeasuredOnceOnTheProbeText(t *testing.T) {
	embedder := embeddertest.New(ports.EmbeddingModel{ID: "upstream", Dimensions: 6})
	toolkitGateway := gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Embedder: embedder, EmbeddingModel: "served"}})
	embedder.Fail(ports.ErrEmbeddingUnavailable)
	if _, err := toolkitGateway.EmbeddingModel(context.Background()); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Fatalf("a failed measure: %v", err)
	}
	embedder.Fail(nil)
	for range 3 {
		model, err := toolkitGateway.EmbeddingModel(context.Background())
		if err != nil || model != (ports.EmbeddingModel{ID: "served", Dimensions: 6}) {
			t.Fatalf("model %+v, %v", model, err)
		}
	}
	// The failed measure and the one that succeeded, each on the probe
	// text alone.
	calls := embedder.Calls()
	if len(calls) != 2 {
		t.Fatalf("measured %d times, want 2: %+v", len(calls), calls)
	}
	for _, call := range calls {
		if !slices.Equal(call.Texts, []string{"kleia"}) {
			t.Errorf("measured with %+v, want the probe text", call)
		}
	}
}

// slowProbe is an upstream whose Embed waits for release once entered.
type slowProbe struct {
	*embeddertest.Embedder
	entered, release chan struct{}
}

func (probe slowProbe) Embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	probe.entered <- struct{}{}
	<-probe.release
	return probe.Embedder.Embed(ctx, purpose, texts)
}

func TestAMeasureInProgressDoesNotHoldTheOtherCallersPastTheirDeadline(t *testing.T) {
	probe := slowProbe{embeddertest.New(ports.EmbeddingModel{ID: "upstream", Dimensions: 6}), make(chan struct{}, 1), make(chan struct{})}
	toolkitGateway := gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Embedder: probe}})
	first := make(chan error, 1)
	go func() {
		_, err := toolkitGateway.EmbeddingModel(context.Background())
		first <- err
	}()
	<-probe.entered
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := toolkitGateway.EmbeddingModel(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a waiter past its deadline: %v", err)
	}
	waiter := make(chan ports.EmbeddingModel, 1)
	go func() {
		model, _ := toolkitGateway.EmbeddingModel(context.Background())
		waiter <- model
	}()
	close(probe.release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if model := <-waiter; model.Dimensions != 6 {
		t.Errorf("the waiter read %+v", model)
	}
	if calls := len(probe.Calls()); calls != 1 {
		t.Errorf("measured %d times, want 1", calls)
	}
}

type noVector struct{ ports.Embedder }

func (noVector) Embed(context.Context, ports.EmbedPurpose, []string) ([][]float32, error) {
	return [][]float32{{}}, nil
}

func TestEmbeddingModelWithoutVector(t *testing.T) {
	toolkitGateway := gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Embedder: noVector{}}})
	if _, err := toolkitGateway.EmbeddingModel(context.Background()); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("no vector: %v", err)
	}
}
