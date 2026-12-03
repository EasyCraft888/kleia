package memstore

import (
	"fmt"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// StagedFiles is the in-memory ports.StagedFiles: nothing of it reaches the
// disk, and it goes with the process.
type StagedFiles struct {
	mu    sync.Mutex
	files map[ports.ConversationID]map[string]ports.CodeFile
}

var _ ports.StagedFiles = (*StagedFiles)(nil)

// NewStagedFiles returns an empty store of staged files.
func NewStagedFiles() *StagedFiles {
	return &StagedFiles{files: map[ports.ConversationID]map[string]ports.CodeFile{}}
}

// Put implements ports.StagedFiles.
func (staged *StagedFiles) Put(conversation ports.ConversationID, handle string, file ports.CodeFile) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	held, ok := staged.files[conversation]
	if !ok {
		held = map[string]ports.CodeFile{}
		staged.files[conversation] = held
	}
	held[handle] = file
}

// Get implements ports.StagedFiles.
func (staged *StagedFiles) Get(conversation ports.ConversationID, handle string) (ports.CodeFile, error) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	file, ok := staged.files[conversation][handle]
	if !ok {
		return ports.CodeFile{}, fmt.Errorf("memstore: %s: %w", handle, ports.ErrStagedNotFound)
	}
	return file, nil
}

// DropConversation implements ports.StagedFiles.
func (staged *StagedFiles) DropConversation(conversation ports.ConversationID) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	delete(staged.files, conversation)
}
