package wails

import (
	"context"
	"path/filepath"
	"strconv"
	"sync"
)

// FileDrop is files the user dropped on the window (E17-5): their paths,
// and the drop target the interface marked under the pointer, the value of
// its DropTargetAttribute ("" for none).
type FileDrop struct {
	Paths  []string
	Target string
}

// FileDrops delivers the files the user drops on the window: listen is
// called once per drop, with the paths the platform gives.
type FileDrops interface {
	OnFilesDropped(listen func(FileDrop))
}

// DropTargetAttribute marks the element of the interface where files may
// be dropped (Wails' native file drop); its value names the target.
const DropTargetAttribute = "data-file-drop-target"

// DropTargetChat is the target the chat screen marks: the only one that
// attaches files. A drop elsewhere, the settings for one, is ignored. It is
// a filter for the user, not a boundary: the page reports the target.
const DropTargetChat = "chat"

// DroppedEvent is emitted when files are dropped on the chat, before they
// are registered: the composer shows them loading and claims them with
// AttachDropped.
const DroppedEvent = "attachments:dropped"

// Dropped is the data of DroppedEvent: the drop's handle and its files'
// names, in order. Kleia does not hand the paths back to the composer.
type Dropped struct {
	Drop  string   `json:"drop"`
	Names []string `json:"names"`
}

// maxPendingDrops bounds the drops no composer has claimed: the oldest is
// forgotten. A pending drop holds paths only, nothing registered.
const maxPendingDrops = 8

// pendingDrops holds the paths of the drops until the composer claims
// them, by handle, oldest first.
type pendingDrops struct {
	mu       sync.Mutex
	sequence int
	order    []string
	paths    map[string][]string
}

func (drops *pendingDrops) add(paths []string) string {
	drops.mu.Lock()
	defer drops.mu.Unlock()
	if drops.paths == nil {
		drops.paths = map[string][]string{}
	}
	drops.sequence++
	handle := "drop-" + strconv.Itoa(drops.sequence)
	drops.paths[handle] = paths
	drops.order = append(drops.order, handle)
	if len(drops.order) > maxPendingDrops {
		delete(drops.paths, drops.order[0])
		drops.order = drops.order[1:]
	}
	return handle
}

// take returns the paths of a drop once: a handle claimed or forgotten
// gives none.
func (drops *pendingDrops) take(handle string) []string {
	drops.mu.Lock()
	defer drops.mu.Unlock()
	paths, ok := drops.paths[handle]
	if !ok {
		return nil
	}
	delete(drops.paths, handle)
	for i, queued := range drops.order {
		if queued == handle {
			drops.order = append(drops.order[:i], drops.order[i+1:]...)
			break
		}
	}
	return paths
}

// WithFileDrops attaches the files the user drops on the chat: drops
// delivers them, emit tells the interface (DroppedEvent).
func WithFileDrops(drops FileDrops, emit func(name string, data any)) ChatOption {
	return func(service *ChatService) {
		service.dropEmit = emit
		drops.OnFilesDropped(service.dropped)
	}
}

// dropped keeps the paths of a drop on the chat and tells the interface
// their names; a drop elsewhere, or with no file, is ignored.
func (service *ChatService) dropped(drops FileDrop) {
	if drops.Target != DropTargetChat || len(drops.Paths) == 0 || service.dropEmit == nil {
		return
	}
	names := make([]string, len(drops.Paths))
	for i, path := range drops.Paths {
		names[i] = filepath.Base(path)
	}
	service.dropEmit(DroppedEvent, Dropped{Drop: service.drops.add(drops.Paths), Names: names})
}

// AttachDropped registers the files of a drop on the chat, named by the
// handle of its DroppedEvent, as PickFiles does: one by one, in order,
// against the accepted ids; a folder is refused with
// attachment.is_directory and the other files are kept. Nothing is
// registered before the claim. The paths came through the page (Wails'
// runtime reports the drop), so a forged drop is possible: it gets the same
// protected-zone refusal and limits as any registration by path; the drop
// target only filters where the user may drop. A drop is claimed once: a
// handle claimed already, or unknown, gives no result.
func (service *ChatService) AttachDropped(ctx context.Context, drop string, accepted []string) ([]AttachResult, error) {
	paths := service.drops.take(drop)
	if len(paths) == 0 {
		return []AttachResult{}, nil
	}
	return service.attachPaths(ctx, paths, accepted)
}
