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
func (allocator *limitAllocator) Allocate(capBytes, maxBytes uint64) experimental.LinearMemory {
	_, _ = capBytes, maxBytes
	return &cappedMemory{limit: allocator.limit, exceeded: allocator.exceeded, initial: true}
}

// cappedMemory is the guest linear memory. The first Reallocate is the
// module's minimum; a later one is memory.grow.
type cappedMemory struct {
	buffer   []byte
	limit    uint64
	exceeded *atomic.Bool
	initial  bool
}

// Reallocate implements experimental.LinearMemory.
func (memory *cappedMemory) Reallocate(size uint64) []byte {
	if size > memory.limit {
		memory.exceeded.Store(true)
		// The initial minimum has to exist or wazero panics while
		// instantiating. Callers reject the instance when exceeded is set.
		// A later grow past the ceiling fails and leaves the old memory.
		if !memory.initial {
			return nil
		}
	}
	memory.initial = false
	if size > uint64(math.MaxInt) {
		memory.exceeded.Store(true)
		return nil
	}
	length := int(size)
	if cap(memory.buffer) >= length {
		memory.buffer = memory.buffer[:length]
		return memory.buffer
	}
	next := make([]byte, length)
	copy(next, memory.buffer)
	memory.buffer = next
	return next
}

// Free implements experimental.LinearMemory.
func (memory *cappedMemory) Free() {
	memory.buffer = nil
}
