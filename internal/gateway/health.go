package gateway

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// HealthProbe checks that one upstream of the gateway answers. The
// composition root builds one per configured upstream and store.
type HealthProbe struct {
	// Name names the upstream in the answer (docling, redis…).
	Name string
	// Check returns nil when the upstream answers before ctx ends.
	Check func(ctx context.Context) error
}

// UpstreamHealth is what one probe found.
type UpstreamHealth struct {
	Name    string
	Healthy bool
}

// Health is the gateway's health: its own and its upstreams', in the
// probes' order. It carries no detail of a failure: it is read without a
// key, and the reason goes to the gateway's log.
type Health struct {
	// Healthy tells that every upstream answered.
	Healthy   bool
	Upstreams []UpstreamHealth
}

// healthProbeTimeout bounds one round of probes.
const healthProbeTimeout = 3 * time.Second

// healthFreshness is how long a round's answer is served again: however
// often Health is asked, without a key, the upstreams are probed once per
// period.
const healthFreshness = 5 * time.Second

// healthState is the gateway's probes and their last round.
type healthState struct {
	probes []HealthProbe
	now    func() time.Time
	log    *slog.Logger

	mu      sync.Mutex
	last    Health
	checked time.Time // zero: never
}

func newHealthState(dependencies Dependencies) *healthState {
	state := &healthState{probes: dependencies.Probes, now: dependencies.Now, log: dependencies.Log}
	if state.now == nil {
		state.now = time.Now
	}
	if state.log == nil {
		state.log = slog.Default()
	}
	return state
}

// Health probes every upstream at once and tells which answered. A round
// lasts healthProbeTimeout at most, outlives its caller (a caller that
// leaves fails no probe) and is served again for healthFreshness; callers
// arriving during a round wait for it. Without probes, the gateway alone
// is healthy.
func (gateway *Gateway) Health(ctx context.Context) Health {
	state := gateway.health
	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.checked.IsZero() && state.now().Sub(state.checked) < healthFreshness {
		return state.last
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), healthProbeTimeout)
	defer cancel()
	upstreams := make([]UpstreamHealth, len(state.probes))
	var wg sync.WaitGroup
	for i, probe := range state.probes {
		wg.Go(func() {
			err := probe.Check(ctx)
			if err != nil {
				state.log.Warn("toolkit health: upstream down", "upstream", probe.Name, "error", err.Error())
			}
			upstreams[i] = UpstreamHealth{Name: probe.Name, Healthy: err == nil}
		})
	}
	wg.Wait()
	health := Health{Healthy: true, Upstreams: upstreams}
	for _, upstream := range upstreams {
		health.Healthy = health.Healthy && upstream.Healthy
	}
	state.last, state.checked = health, state.now()
	return health
}
