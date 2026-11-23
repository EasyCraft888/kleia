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
	mu    sync.Mutex
	seq   int
	order []string
	paths map[string][]string
}

func (p *pendingDrops) add(paths []string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.paths == nil {
		p.paths = map[string][]string{}
	}
	p.seq++
	handle := "drop-" + strconv.Itoa(p.seq)
	p.paths[handle] = paths
	p.order = append(p.order, handle)
	if len(p.order) > maxPendingDrops {
		delete(p.paths, p.order[0])
		p.order = p.order[1:]
	}
	return handle
}

// take returns the paths of a drop once: a handle claimed or forgotten
// gives none.
func (p *pendingDrops) take(handle string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	paths, ok := p.paths[handle]
	if !ok {
		return nil
	}
	delete(p.paths, handle)
	for i, h := range p.order {
		if h == handle {
			p.order = append(p.order[:i], p.order[i+1:]...)
			break
		}
	}
	return paths
}

// WithFileDrops attaches the files the user drops on the chat: drops
// delivers them, emit tells the interface (DroppedEvent).
func WithFileDrops(drops FileDrops, emit func(name string, data any)) ChatOption {
	return func(s *ChatService) {
		s.dropEmit = emit
		drops.OnFilesDropped(s.dropped)
	}
}

// dropped keeps the paths of a drop on the chat and tells the interface
// their names; a drop elsewhere, or with no file, is ignored.
func (s *ChatService) dropped(d FileDrop) {
	if d.Target != DropTargetChat || len(d.Paths) == 0 || s.dropEmit == nil {
		return
	}
	names := make([]string, len(d.Paths))
	for i, p := range d.Paths {
		names[i] = filepath.Base(p)
	}
	s.dropEmit(DroppedEvent, Dropped{Drop: s.drops.add(d.Paths), Names: names})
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
func (s *ChatService) AttachDropped(ctx context.Context, drop string, accepted []string) ([]AttachResult, error) {
	if err := s.closed(); err != nil {
		return nil, err
	}
	paths := s.drops.take(drop)
	if len(paths) == 0 {
		return []AttachResult{}, nil
	}
	return s.attachPaths(ctx, paths, accepted)
}
