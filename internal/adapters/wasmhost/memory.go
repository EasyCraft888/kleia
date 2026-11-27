package wasmhost

import (
	"context"
	"math"
	"sync/atomic"

	"github.com/tetratelabs/wazero/experimental"
)

// limitAllocator rejects guest growth past a byte ceiling. Wasm memory.grow
// returns -1 to the guest when Reallocate fails; the instance records that
// and Call returns ports.ErrWasmMemoryLimit.
type limitAllocator struct {
	limit    uint64
	exceeded *atomic.Bool
}

func withMemoryLimit(ctx context.Context, limit uint64, exceeded *atomic.Bool) context.Context {
	return experimental.WithMemoryAllocator(ctx, &limitAllocator{limit: limit, exceeded: exceeded})
}

// Allocate implements experimental.MemoryAllocator.
func (a *limitAllocator) Allocate(capBytes, maxBytes uint64) experimental.LinearMemory {
	_, _ = capBytes, maxBytes
	return &cappedMemory{limit: a.limit, exceeded: a.exceeded, initial: true}
}

// cappedMemory is the guest linear memory. The first Reallocate is the
// module's minimum; a later one is memory.grow.
type cappedMemory struct {
	buf      []byte
	limit    uint64
	exceeded *atomic.Bool
	initial  bool
}

// Reallocate implements experimental.LinearMemory.
func (m *cappedMemory) Reallocate(size uint64) []byte {
	if size > m.limit {
		m.exceeded.Store(true)
		// The initial minimum has to exist or wazero panics while
		// instantiating. Callers reject the instance when exceeded is set.
		// A later grow past the ceiling fails and leaves the old memory.
		if !m.initial {
			return nil
		}
	}
	m.initial = false
	if size > uint64(math.MaxInt) {
		m.exceeded.Store(true)
		return nil
	}
	n := int(size)
	if cap(m.buf) >= n {
		m.buf = m.buf[:n]
		return m.buf
	}
	// Room for the next grows, up to the ceiling: a guest that grows page
	// by page (CPython) does not copy its whole memory each time.
	next := make([]byte, n, max(n, min(2*cap(m.buf), int(min(m.limit, uint64(math.MaxInt))))))
	copy(next, m.buf)
	m.buf = next
	return next
}

// Free implements experimental.LinearMemory.
func (m *cappedMemory) Free() {
	m.buf = nil
}
