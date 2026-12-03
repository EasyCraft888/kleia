package wails

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// WithArtifactOrigins lets the files the user picks or drops be checked as
// artifacts read back (ADR 0088, "Reading an artifact back"): one whose
// reading contaminates, sent, marks its conversation contaminated. Without
// it, no attached file is one.
func WithArtifactOrigins(origins ports.ArtifactOrigins) ChatOption {
	return func(service *ChatService) { service.origins = origins }
}

// externalAttachments are the ids of the attachments registered from an
// artifact whose reading contaminates. An id names its bytes: the same
// bytes attached again, from anywhere, are the same content, so an id
// stays marked for the life of the process.
type externalAttachments struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (external *externalAttachments) mark(id string) {
	external.mu.Lock()
	defer external.mu.Unlock()
	if external.ids == nil {
		external.ids = map[string]bool{}
	}
	external.ids[id] = true
}

func (external *externalAttachments) marked(id string) bool {
	external.mu.Lock()
	defer external.mu.Unlock()
	return external.ids[id]
}

// checkOrigin marks the attachment id registered from the file at path,
// resolved, of this content, when it is an artifact whose reading
// contaminates; an origin that cannot be read contaminates.
func (service *ChatService) checkOrigin(ctx context.Context, id, path string, content []byte) {
	if service.origins == nil {
		return
	}
	read := func() ([]byte, error) { return content, nil }
	if contaminating, err := service.origins.Contaminating(ctx, path, read); contaminating || err != nil {
		service.external.mark(id)
	}
}
