package wails

import (
	"context"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// MemoryView is a row of the memory list (Settings › Modules › Memory).
type MemoryView struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// CreatedAt is when the memory was saved: an RFC 3339 date, formatted
	// by the frontend.
	CreatedAt string `json:"createdAt"`
}

// MemoryService exposes the memory list to the frontend. Listing and
// deleting are user actions, not tool calls: they reach the store directly,
// are not journaled, and work while the memory module is disabled.
type MemoryService struct {
	store ports.MemoryStore
}

// NewMemoryService creates the service.
func NewMemoryService(store ports.MemoryStore) *MemoryService {
	return &MemoryService{store: store}
}

// List returns every memory, the most recent first.
func (service *MemoryService) List(ctx context.Context) ([]MemoryView, error) {
	list, err := service.store.ListMemories(ctx)
	if err != nil {
		return nil, fail(err)
	}
	out := make([]MemoryView, 0, len(list))
	for _, memory := range list {
		out = append(out, MemoryView{ID: string(memory.ID), Text: memory.Text, CreatedAt: memory.CreatedAt.UTC().Format(time.RFC3339)})
	}
	return out, nil
}

// Delete deletes a memory for good.
func (service *MemoryService) Delete(ctx context.Context, id string) error {
	if err := service.store.DeleteMemory(ctx, ports.MemoryID(id)); err != nil {
		if coded := Classify(err); coded.Code == errcode.MemoryNotFound {
			return errcode.Wrap(errcode.MemoryNotFound, err, "id", id)
		}
		return fail(err)
	}
	return nil
}
