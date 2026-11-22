// Package incognito is the in-memory incognito mode (ADR 0036). It writes
// nothing anywhere: no settings file, database, journal or log.
package incognito

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.Incognito = (*Mode)(nil)

// Mode is the incognito state. It always starts off.
type Mode struct {
	settings func() ports.Settings

	mu     sync.Mutex
	state  ports.IncognitoState
	nextID int
	subs   map[int]chan ports.IncognitoState
}

// New creates the mode, off. settings gives the current settings; it is read
// once per activation.
func New(settings func() ports.Settings) *Mode {
	return &Mode{settings: settings, subs: map[int]chan ports.IncognitoState{}}
}

// State returns the current state.
func (m *Mode) State() ports.IncognitoState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Activate turns incognito on and freezes the switches of the settings until
// Deactivate. Activating while on changes nothing.
func (m *Mode) Activate(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.Active {
		return nil
	}
	m.set(ports.IncognitoState{Active: true, Switches: m.settings().Incognito})
	return nil
}

// Deactivate turns incognito off. Deactivating while off changes nothing.
func (m *Mode) Deactivate(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.state.Active {
		return nil
	}
	m.set(ports.IncognitoState{})
	return nil
}

// set stores the state and notifies; the caller holds the lock.
func (m *Mode) set(st ports.IncognitoState) {
	m.state = st
	for _, ch := range m.subs {
		// The channel holds the latest state: drop a stale one.
		select {
		case <-ch:
		default:
		}
		ch <- st
	}
}

// Subscribe returns a channel that receives the state after every change
// (it keeps the latest one for a slow reader) and the function that ends it.
func (m *Mode) Subscribe() (<-chan ports.IncognitoState, func()) {
	ch := make(chan ports.IncognitoState, 1)
	m.mu.Lock()
	id := m.nextID
	m.nextID++
	m.subs[id] = ch
	m.mu.Unlock()
	return ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := m.subs[id]; ok {
			delete(m.subs, id)
			close(ch)
		}
	}
}
