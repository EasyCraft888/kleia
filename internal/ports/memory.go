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
	// SaveMemory stores a memory and returns its id, assigned by the store.
	// Saving a text already stored keeps a single memory and returns its id.
	SaveMemory(ctx context.Context, m Memory) (MemoryID, error)
	// SearchMemories returns at most limit memories matching every word of
	// the query, whatever its case and accents, the most relevant first.
	SearchMemories(ctx context.Context, query string, limit int) ([]Memory, error)
	// ListMemories returns every memory, the most recent first.
	ListMemories(ctx context.Context) ([]Memory, error)
	// DeleteMemory deletes a memory, or returns ErrMemoryNotFound.
	DeleteMemory(ctx context.Context, id MemoryID) error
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
}
