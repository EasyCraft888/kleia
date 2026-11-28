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

func withEmbedder(dims int) (*gateway.Gateway, *embeddertest.Embedder) {
	e := embeddertest.New(ports.EmbeddingModel{ID: "upstream", Dimensions: dims})
	return gateway.New(gateway.Deps{Upstreams: gateway.Upstreams{Embedder: e}, Version: "1.2.3"}), e
}

func TestInfoListsTheConfiguredCapabilities(t *testing.T) {
	g, _ := withEmbedder(4)
	got := g.Info()
	if got.Version != "1.2.3" || got.APIRevision != gateway.APIRevision || !slices.Equal(got.Capabilities, []ports.Capability{ports.CapabilityEmbedding}) {
		t.Errorf("info %+v", got)
	}
	empty := gateway.New(gateway.Deps{}).Info()
	if empty.Capabilities == nil || len(empty.Capabilities) != 0 {
		t.Errorf("no upstream: %+v", empty)
	}
}

func TestEmbedAcceptsTheServedModelOnly(t *testing.T) {
	g, e := withEmbedder(4)
	for _, model := range []string{"", ports.ToolkitEmbeddingModel} {
		v, err := g.Embed(context.Background(), model, ports.EmbedQuery, []string{"a", "b"})
		if err != nil || len(v) != 2 || len(v[0]) != 4 {
			t.Fatalf("%q: %v, %v", model, v, err)
		}
	}
	if calls := e.Calls(); len(calls) != 2 || calls[0].Purpose != ports.EmbedQuery {
		t.Errorf("calls %+v", calls)
	}
	_, err := g.Embed(context.Background(), "other", ports.EmbedQuery, []string{"a"})
	c, ok := errcode.As(err)
	if !ok || c.Code != errcode.SettingsProviderUnsupported || c.Params["id"] != ports.KleiaToolkit || c.Params["capability"] != "embedding" {
		t.Errorf("another model: %v", err)
	}
	if errors.Is(err, gateway.ErrNotConfigured) {
		t.Error("a refused model is not an unconfigured upstream")
	}
	if len(e.Calls()) != 2 {
		t.Error("a refused model was embedded")
	}
	if v, err := g.Embed(context.Background(), "", ports.EmbedQuery, nil); v != nil || err != nil {
		t.Errorf("empty batch: %v, %v", v, err)
	}
}

func TestEmbedFailures(t *testing.T) {
	g, e := withEmbedder(4)
	e.Fail(ports.ErrEmbeddingRateLimited)
	if _, err := g.Embed(context.Background(), "", ports.EmbedDocument, []string{"x"}); !errors.Is(err, ports.ErrEmbeddingRateLimited) {
		t.Errorf("upstream failure: %v", err)
	}
	none := gateway.New(gateway.Deps{})
	_, err := none.Embed(context.Background(), "", ports.EmbedDocument, []string{"x"})
	if c, ok := errcode.As(err); !errors.Is(err, gateway.ErrNotConfigured) || !ok || c.Code != errcode.SettingsProviderUnsupported {
		t.Errorf("no upstream: %v", err)
	}
	if _, err := none.EmbeddingModel(context.Background()); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("no upstream model: %v", err)
	}
}

func TestEmbeddingModelIsMeasuredOnceOnTheProbeText(t *testing.T) {
	e := embeddertest.New(ports.EmbeddingModel{ID: "upstream", Dimensions: 6})
	g := gateway.New(gateway.Deps{Upstreams: gateway.Upstreams{Embedder: e, EmbeddingModel: "served"}})
	e.Fail(ports.ErrEmbeddingUnavailable)
	if _, err := g.EmbeddingModel(context.Background()); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Fatalf("a failed measure: %v", err)
	}
	e.Fail(nil)
	for range 3 {
		m, err := g.EmbeddingModel(context.Background())
		if err != nil || m != (ports.EmbeddingModel{ID: "served", Dimensions: 6}) {
			t.Fatalf("model %+v, %v", m, err)
		}
	}
	// The failed measure and the one that succeeded, each on the probe
	// text alone.
	calls := e.Calls()
	if len(calls) != 2 {
		t.Fatalf("measured %d times, want 2: %+v", len(calls), calls)
	}
	for _, c := range calls {
		if !slices.Equal(c.Texts, []string{"kleia"}) {
			t.Errorf("measured with %+v, want the probe text", c)
		}
	}
}

// slowProbe is an upstream whose Embed waits for release once entered.
type slowProbe struct {
	*embeddertest.Embedder
	entered, release chan struct{}
}

func (s slowProbe) Embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	s.entered <- struct{}{}
	<-s.release
	return s.Embedder.Embed(ctx, purpose, texts)
}

func TestAMeasureInProgressDoesNotHoldTheOtherCallersPastTheirDeadline(t *testing.T) {
	e := slowProbe{embeddertest.New(ports.EmbeddingModel{ID: "upstream", Dimensions: 6}), make(chan struct{}, 1), make(chan struct{})}
	g := gateway.New(gateway.Deps{Upstreams: gateway.Upstreams{Embedder: e}})
	first := make(chan error, 1)
	go func() {
		_, err := g.EmbeddingModel(context.Background())
		first <- err
	}()
	<-e.entered
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := g.EmbeddingModel(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a waiter past its deadline: %v", err)
	}
	waiter := make(chan ports.EmbeddingModel, 1)
	go func() {
		m, _ := g.EmbeddingModel(context.Background())
		waiter <- m
	}()
	close(e.release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if m := <-waiter; m.Dimensions != 6 {
		t.Errorf("the waiter read %+v", m)
	}
	if n := len(e.Calls()); n != 1 {
		t.Errorf("measured %d times, want 1", n)
	}
}

type noVector struct{ ports.Embedder }

func (noVector) Embed(context.Context, ports.EmbedPurpose, []string) ([][]float32, error) {
	return [][]float32{{}}, nil
}

func TestEmbeddingModelWithoutVector(t *testing.T) {
	g := gateway.New(gateway.Deps{Upstreams: gateway.Upstreams{Embedder: noVector{}}})
	if _, err := g.EmbeddingModel(context.Background()); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("no vector: %v", err)
	}
}
