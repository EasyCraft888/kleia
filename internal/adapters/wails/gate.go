package wails

import (
	"sync/atomic"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Gate is checked first by every bound method but the lock service's
// (ADR 0042): nil lets the call through, lock.locked refuses it before
// anything is read or written. Wails v3 has no per-call hook, so each method
// checks it; TestEveryBoundMethodIsGated holds every one of them to it.
type Gate func() error

// LockGate is the gate of lock: closed while it is locked. Without a lock
// (nil), it is always open.
func LockGate(lock ports.Lock) Gate {
	return func() error {
		if lock != nil && lock.State().Decision == ports.LockLocked {
			return errcode.New(errcode.LockLocked)
		}
		return nil
	}
}

// gated is embedded by every gated service; Services.Bound sets its gate.
type gated struct {
	gate atomic.Pointer[Gate]
}

func (g *gated) setGate(gate Gate) { g.gate.Store(&gate) }

// closed returns lock.locked while the gate is closed, nil otherwise.
func (g *gated) closed() error {
	if gate := g.gate.Load(); gate != nil && *gate != nil {
		return (*gate)()
	}
	return nil
}

// gatedService is a service Services.Bound gates.
type gatedService[T any] interface {
	*T
	setGate(Gate)
}
