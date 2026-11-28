package ports

import (
	"context"
	"errors"
	"time"
)

// MemoryStore keeps the memories of the memory module (E9-4): durable facts
// the model saved, found again by full-text search. Its methods are prefixed
// because the same store also keeps the conversations.
type MemoryStore interface {
	// SaveMemory stores a memory, in its project, and returns its id,
	// assigned by the store. Saving a text already stored in the same
	// project keeps a single memory and returns its id (ADR 0082).
	SaveMemory(ctx context.Context, m Memory) (MemoryID, error)
	// SearchMemories returns at most limit memories the filter admits
	// matching every word of the query, whatever its case and accents, the
	// most relevant first.
	SearchMemories(ctx context.Context, query string, limit int, filter ProjectFilter) ([]Memory, error)
	// ListMemories returns the memories the filter admits, the most recent
	// first.
	ListMemories(ctx context.Context, filter ProjectFilter) ([]Memory, error)
	// DeleteMemory deletes a memory, or returns ErrMemoryNotFound.
	DeleteMemory(ctx context.Context, id MemoryID) error
	// MoveMemory attaches a memory to another project ("" for none), or
	// returns ErrMemoryNotFound. The same text already in that project is
	// kept once: the memory moved replaces it.
	MoveMemory(ctx context.Context, id MemoryID, project ProjectID) error
}

// ErrMemoryNotFound signals an unknown memory.
var ErrMemoryNotFound = errors.New("memory not found")

// MemoryID identifies a memory.
type MemoryID string

// Memory is a fact the model saved.
type Memory struct {
	ID        MemoryID
	Text      string
	CreatedAt time.Time
	// Project is the project the memory is attached to, "" for none (ADR
	// 0082).
	Project ProjectID
}
