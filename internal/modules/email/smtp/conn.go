package smtp

import (
	"context"
	"net"
	"sync"
	"time"
)

// sessionConn bounds every deadline by ctx: the SMTP client sets its own
// per-command timeouts, which must not outlive the caller's deadline, and a
// cancelled ctx interrupts any blocked read or write. Same rule as the IMAP
// adapter's connection.
type sessionConn struct {
	net.Conn
	deadline time.Time // ctx's deadline, zero when it has none
	stop     func() bool

	mu   sync.Mutex
	done bool // ctx ended: every deadline is expired
}

// expired is a deadline in the past: it fails pending and future I/O.
var expired = time.Unix(1, 0)

func newSessionConn(ctx context.Context, raw net.Conn) *sessionConn {
	c := &sessionConn{Conn: raw}
	c.deadline, _ = ctx.Deadline()
	_ = c.SetDeadline(time.Time{})
	c.stop = context.AfterFunc(ctx, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.done = true
		_ = raw.SetDeadline(expired)
	})
	return c
}

// set applies t, bounded by ctx, under the lock that orders it with the
// cancellation.
func (c *sessionConn) set(t time.Time, apply func(time.Time) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.done:
		t = expired
	case !c.deadline.IsZero() && (t.IsZero() || c.deadline.Before(t)):
		t = c.deadline
	}
	return apply(t)
}

func (c *sessionConn) SetDeadline(t time.Time) error {
	return c.set(t, c.Conn.SetDeadline)
}

func (c *sessionConn) SetReadDeadline(t time.Time) error {
	return c.set(t, c.Conn.SetReadDeadline)
}

func (c *sessionConn) SetWriteDeadline(t time.Time) error {
	return c.set(t, c.Conn.SetWriteDeadline)
}

// Close releases the ctx watch.
func (c *sessionConn) Close() error {
	if c.stop != nil {
		c.stop()
	}
	return c.Conn.Close() //nolint:wrapcheck // net.Conn contract
}
