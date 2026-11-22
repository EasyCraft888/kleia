// Package incognitotest provides a switchable fake ports.Incognito for tests.
package incognitotest

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.Incognito = (*Incognito)(nil)

// Incognito is a fake ports.Incognito, safe for concurrent use. Set switches
// it directly; Activate and Deactivate behave as the real ones, with the
// switches given to New or Set.
type Incognito struct {
	mu       sync.Mutex
	state    ports.IncognitoState
	switches ports.IncognitoSettings
	subs     []chan ports.IncognitoState
}

// New returns a fake that is off and would activate with every switch set.
func New() *Incognito {
	return &Incognito{switches: ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}}
}

// Set forces the state, notifying subscribers.
func (f *Incognito) Set(active bool, switches ports.IncognitoSettings) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.switches = switches
	f.apply(ports.IncognitoState{Active: active, Switches: switches})
}

// State returns the current state.
func (f *Incognito) State() ports.IncognitoState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

// Activate turns the fake on with the switches last given.
func (f *Incognito) Activate(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.apply(ports.IncognitoState{Active: true, Switches: f.switches})
	return nil
}

// Deactivate turns the fake off.
func (f *Incognito) Deactivate(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.apply(ports.IncognitoState{})
	return nil
}

// Subscribe returns a channel of the states after each change.
func (f *Incognito) Subscribe() (<-chan ports.IncognitoState, func()) {
	ch := make(chan ports.IncognitoState, 8)
	f.mu.Lock()
	f.subs = append(f.subs, ch)
	f.mu.Unlock()
	return ch, func() {}
}

func (f *Incognito) apply(st ports.IncognitoState) {
	f.state = st
	for _, ch := range f.subs {
		select {
		case ch <- st:
		default:
		}
	}
}
