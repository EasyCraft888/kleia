package memstore

import (
	"container/list"
	"fmt"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// StagedBudget is the bytes of staged files all conversations keep together
// (ADR 0087): past it, the oldest go first.
const StagedBudget = 200 << 20

// StagedFiles is the in-memory ports.StagedFiles: nothing of it reaches the
// disk, and it goes with the process. It keeps at most a budget of bytes of
// file data across conversations; a Put that would go over it drops the
// oldest files first, whose handles then answer ports.ErrStagedExpired.
type StagedFiles struct {
	mu     sync.Mutex
	budget int
	total  int
	files  map[ports.ConversationID]map[string]*list.Element
	// order holds the *stagedEntry, oldest Put first.
	order   *list.List
	expired map[ports.ConversationID]map[string]struct{}
}

// stagedEntry is a staged file and where it is kept.
type stagedEntry struct {
	conversation ports.ConversationID
	handle       string
	file         ports.CodeFile
}

var _ ports.StagedFiles = (*StagedFiles)(nil)

// NewStagedFiles returns an empty store of staged files keeping at most
// budget bytes of them. A single file over the budget is kept anyway, alone.
func NewStagedFiles(budget int) *StagedFiles {
	return &StagedFiles{
		budget:  budget,
		files:   map[ports.ConversationID]map[string]*list.Element{},
		order:   list.New(),
		expired: map[ports.ConversationID]map[string]struct{}{},
	}
}

// Put implements ports.StagedFiles.
func (staged *StagedFiles) Put(conversation ports.ConversationID, handle string, file ports.CodeFile) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	if element, ok := staged.files[conversation][handle]; ok {
		staged.remove(element)
	}
	delete(staged.expired[conversation], handle)
	for staged.order.Len() > 0 && staged.total+len(file.Data) > staged.budget {
		staged.evict(staged.order.Front())
	}
	held, ok := staged.files[conversation]
	if !ok {
		held = map[string]*list.Element{}
		staged.files[conversation] = held
	}
	held[handle] = staged.order.PushBack(&stagedEntry{conversation: conversation, handle: handle, file: file})
	staged.total += len(file.Data)
}

// Get implements ports.StagedFiles.
func (staged *StagedFiles) Get(conversation ports.ConversationID, handle string) (ports.CodeFile, error) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	if element, ok := staged.files[conversation][handle]; ok {
		return entryOf(element).file, nil
	}
	if _, ok := staged.expired[conversation][handle]; ok {
		return ports.CodeFile{}, fmt.Errorf("memstore: %s: %w", handle, ports.ErrStagedExpired)
	}
	return ports.CodeFile{}, fmt.Errorf("memstore: %s: %w", handle, ports.ErrStagedNotFound)
}

// DropConversation implements ports.StagedFiles.
func (staged *StagedFiles) DropConversation(conversation ports.ConversationID) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	for _, element := range staged.files[conversation] {
		staged.remove(element)
	}
	delete(staged.files, conversation)
	delete(staged.expired, conversation)
}

// evict drops the file of element and remembers its handle as expired.
func (staged *StagedFiles) evict(element *list.Element) {
	entry := entryOf(element)
	staged.remove(element)
	delete(staged.files[entry.conversation], entry.handle)
	if len(staged.files[entry.conversation]) == 0 {
		delete(staged.files, entry.conversation)
	}
	handles, ok := staged.expired[entry.conversation]
	if !ok {
		handles = map[string]struct{}{}
		staged.expired[entry.conversation] = handles
	}
	handles[entry.handle] = struct{}{}
}

// remove takes element out of the order and frees its bytes.
func (staged *StagedFiles) remove(element *list.Element) {
	staged.total -= len(entryOf(element).file.Data)
	staged.order.Remove(element)
}

func entryOf(element *list.Element) *stagedEntry {
	entry, _ := element.Value.(*stagedEntry)
	return entry
}
