package wails

import (
	"sync"
	"time"
)

// providerCheck is the result of a provider's connection test: when it ran,
// the models the server listed and, for a failed listing, its cause,
// classified once when it is recorded.
type providerCheck struct {
	at      time.Time
	models  []string
	failure *ErrorPayload
}

// providerChecks are the last connection tests of the providers, kept in
// memory for the session only (F1-4): never written to the configuration
// file. A provider's generation moves when its address or key changes, so
// a test that started before the change cannot record its result after it.
type providerChecks struct {
	mu         sync.Mutex
	last       map[string]providerCheck
	generation map[string]uint64
}

func newProviderChecks() *providerChecks {
	return &providerChecks{last: map[string]providerCheck{}, generation: map[string]uint64{}}
}

// generationOf is the current generation of a provider, read before its test
// starts.
func (checks *providerChecks) generationOf(id string) uint64 {
	checks.mu.Lock()
	defer checks.mu.Unlock()
	return checks.generation[id]
}

// record keeps the result of a test started at the given generation; a
// result older than the provider's last change is ignored.
func (checks *providerChecks) record(id string, generation uint64, check providerCheck) {
	checks.mu.Lock()
	defer checks.mu.Unlock()
	if checks.generation[id] != generation {
		return
	}
	checks.last[id] = check
}

// forget drops a provider's last test, and any test still running for it.
func (checks *providerChecks) forget(id string) {
	checks.mu.Lock()
	defer checks.mu.Unlock()
	delete(checks.last, id)
	checks.generation[id]++
}

// lastOf is a provider's last test, if it ran this session.
func (checks *providerChecks) lastOf(id string) (providerCheck, bool) {
	checks.mu.Lock()
	defer checks.mu.Unlock()
	check, ok := checks.last[id]
	return check, ok
}
