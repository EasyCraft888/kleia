package gateway_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/gateway"
)

func probe(name string, calls *atomic.Int32, err error) gateway.HealthProbe {
	return gateway.HealthProbe{Name: name, Check: func(context.Context) error {
		calls.Add(1)
		return err
	}}
}

func TestHealthTellsWhichUpstreamAnswers(t *testing.T) {
	var calls atomic.Int32
	toolkitGateway := gateway.New(gateway.Dependencies{Probes: []gateway.HealthProbe{
		probe("docling", &calls, nil), probe("speaches", &calls, errors.New("connection refused")), probe("redis", &calls, nil),
	}})
	got := toolkitGateway.Health(context.Background())
	want := []gateway.UpstreamHealth{{Name: "docling", Healthy: true}, {Name: "speaches"}, {Name: "redis", Healthy: true}}
	if got.Healthy || !slices.Equal(got.Upstreams, want) {
		t.Errorf("health %+v", got)
	}
}

func TestHealthWithEveryUpstreamUpOrNoneConfigured(t *testing.T) {
	var calls atomic.Int32
	healthy := gateway.New(gateway.Dependencies{Probes: []gateway.HealthProbe{probe("docling", &calls, nil)}}).Health(context.Background())
	if !healthy.Healthy || len(healthy.Upstreams) != 1 {
		t.Errorf("every upstream up: %+v", healthy)
	}
	if alone := gateway.New(gateway.Dependencies{}).Health(context.Background()); !alone.Healthy || len(alone.Upstreams) != 0 {
		t.Errorf("no probe: %+v", alone)
	}
}

// Asked without a key, Health probes the upstreams once per period.
func TestHealthIsServedAgainForAWhile(t *testing.T) {
	var calls atomic.Int32
	now := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)
	toolkitGateway := gateway.New(gateway.Dependencies{
		Probes: []gateway.HealthProbe{probe("docling", &calls, nil)},
		Now:    func() time.Time { return now },
	})
	for range 3 {
		toolkitGateway.Health(context.Background())
	}
	if calls.Load() != 1 {
		t.Errorf("probed %d times within the period", calls.Load())
	}
	now = now.Add(6 * time.Second)
	toolkitGateway.Health(context.Background())
	if calls.Load() != 2 {
		t.Errorf("probed %d times after the period", calls.Load())
	}
}

// A caller that leaves does not make the upstreams look down to the next.
func TestHealthOutlivesItsCaller(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	toolkitGateway := gateway.New(gateway.Dependencies{Probes: []gateway.HealthProbe{
		{Name: "docling", Check: func(ctx context.Context) error { return ctx.Err() }},
	}})
	if got := toolkitGateway.Health(ctx); !got.Healthy {
		t.Errorf("health %+v", got)
	}
}
