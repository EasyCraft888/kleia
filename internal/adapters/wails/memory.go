package wails

import (
	"context"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// MemoriesChangedEvent tells the frontend that a memory was saved, deleted
// or moved to another project, through a panel or a tool of the
// assistant: the views of the memories reload (ADR 0082).
const MemoriesChangedEvent = "memories:changed"

// NotifyingMemories is store with changed called after every successful
// save, deletion and move, whoever writes: the memory tools, the memory
// list or the panels of the projects. A function, not a method: Wails
// would bind a method.
func NotifyingMemories(store ports.MemoryStore, changed func()) ports.MemoryStore {
	return notifyingMemories{MemoryStore: store, changed: changed}
}

type notifyingMemories struct {
	ports.MemoryStore
	changed func()
}

func (s notifyingMemories) SaveMemory(ctx context.Context, m ports.Memory) (ports.MemoryID, error) {
	id, err := s.MemoryStore.SaveMemory(ctx, m)
	s.notify(err)
	return id, err //nolint:wrapcheck // a pass-through: the caller wraps
}

func (s notifyingMemories) DeleteMemory(ctx context.Context, id ports.MemoryID) error {
	err := s.MemoryStore.DeleteMemory(ctx, id)
	s.notify(err)
	return err //nolint:wrapcheck // a pass-through: the caller wraps
}

func (s notifyingMemories) MoveMemory(ctx context.Context, id ports.MemoryID, project ports.ProjectID) error {
	err := s.MemoryStore.MoveMemory(ctx, id, project)
	s.notify(err)
	return err //nolint:wrapcheck // a pass-through: the caller wraps
}

func (s notifyingMemories) notify(err error) {
	if err == nil && s.changed != nil {
		s.changed()
	}
}

// MemoryView is a row of the memory list (Settings › Modules › Memory).
type MemoryView struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// CreatedAt is when the memory was saved: an RFC 3339 date, formatted
	// by the frontend.
	CreatedAt string `json:"createdAt"`
	// Project is the project the memory is attached to, "" for none (ADR
	// 0082).
	Project string `json:"project"`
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
func (s *MemoryService) List(ctx context.Context) ([]MemoryView, error) {
	list, err := s.store.ListMemories(ctx, ports.AnyProject)
	if err != nil {
		return nil, fail(err)
	}
	out := make([]MemoryView, 0, len(list))
	for _, m := range list {
		out = append(out, MemoryView{ID: string(m.ID), Text: m.Text, CreatedAt: m.CreatedAt.UTC().Format(time.RFC3339), Project: string(m.Project)})
	}
	return out, nil
}

// Delete deletes a memory for good.
func (s *MemoryService) Delete(ctx context.Context, id string) error {
	if err := s.store.DeleteMemory(ctx, ports.MemoryID(id)); err != nil {
		if coded := Classify(err); coded.Code == errcode.MemoryNotFound {
			return errcode.Wrap(errcode.MemoryNotFound, err, "id", id)
		}
		return fail(err)
	}
	return nil
}
