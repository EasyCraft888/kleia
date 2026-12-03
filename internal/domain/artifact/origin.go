package artifact

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

// Origins decides whether reading a file back brings external content
// because it is an artifact (ADR 0088, "Reading an artifact back"), from
// the records of the store. It implements ports.ArtifactOrigins.
type Origins struct {
	store ports.ArtifactStore
}

// NewOrigins returns the origins of the artifacts the store records.
func NewOrigins(store ports.ArtifactStore) *Origins {
	return &Origins{store: store}
}

// Contaminating implements ports.ArtifactOrigins: a file with no record is
// not concerned, and its content is not read; one whose latest record was
// written in a contaminated conversation contaminates, without reading it
// either; otherwise its content is read, and a hash that no longer matches
// the record (changed outside Kleia: unknown origin) contaminates. A record
// or a content that cannot be read contaminates too, with its error.
func (origins *Origins) Contaminating(ctx context.Context, path string, content func() ([]byte, error)) (bool, error) {
	record, err := origins.store.ArtifactByPath(ctx, path)
	if errors.Is(err, ports.ErrArtifactNotFound) {
		return false, nil
	}
	if err != nil {
		return true, fmt.Errorf("artifact: origin of %s: %w", path, err)
	}
	if record.Contaminated {
		return true, nil
	}
	data, err := content()
	if err != nil {
		return true, fmt.Errorf("artifact: content of %s: %w", path, err)
	}
	return record.Hash != Hash(data), nil
}
