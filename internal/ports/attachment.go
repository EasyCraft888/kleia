package ports

import (
	"context"
	"errors"
)

// AttachmentStore keeps the bytes of the attachments, content-addressed: the
// id of a blob is the hex SHA-256 of its bytes (ADR 0014). Storing the same
// bytes twice keeps one blob and returns the same id.
type AttachmentStore interface {
	// Put stores the bytes and returns their id.
	Put(ctx context.Context, data []byte) (string, error)
	// Get returns the bytes of a blob; ErrAttachmentNotFound if there is
	// none with that id.
	Get(ctx context.Context, id string) ([]byte, error)
	// Delete removes a blob; deleting a missing blob is not an error.
	Delete(ctx context.Context, id string) error
	// List returns the ids of every stored blob, in no particular order (the
	// sweep of unreferenced blobs).
	List(ctx context.Context) ([]string, error)
}

// ErrAttachmentNotFound reports an unknown attachment id.
var ErrAttachmentNotFound = errors.New("attachment not found")

// AttachmentLimits are the limits on attachments, in the settings. A zero
// field takes its default value.
type AttachmentLimits struct {
	MaxFileBytes    int64 // per file
	MaxCount        int   // per message
	MaxMessageBytes int64 // all the files of a message together
}
