package session

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// turn is the scope of the user's message being answered (ports.TurnScope,
// ADR 0061): the work a tool started in the background (a sub-agent)
// lives in it until the message ends. close cancels what still runs, waits
// for it and returns what each piece of work left, by the tool call that
// started it.
type turn struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu     sync.Mutex
	closed bool
	late   map[string]ports.LateResult
}

var _ ports.TurnScope = (*turn)(nil)

// newTurn opens the scope of a message: cancelling the message cancels it.
func newTurn(ctx context.Context) *turn {
	t := &turn{late: map[string]ports.LateResult{}}
	t.ctx, t.cancel = context.WithCancel(ctx)
	return t
}

// Go implements ports.TurnScope. Once the scope is closed, f is not run:
// nothing would wait for it nor read what it leaves.
func (t *turn) Go(ctx context.Context, callID string, f func(context.Context) ports.LateResult) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	fctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(t.ctx, cancel)
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		defer cancel()
		defer stop()
		r := f(fctx)
		t.mu.Lock()
		defer t.mu.Unlock()
		t.late[callID] = r
	}()
	return true
}

// close ends the scope: the work still running is cancelled and waited
// for; the late results are returned.
func (t *turn) close() map[string]ports.LateResult {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	t.cancel()
	t.wg.Wait()
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.late
}
