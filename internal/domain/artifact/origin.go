package artifact

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

// Origin is where a file's content comes from, as far as Kleia's records
// tell (ADR 0088, "Reading an artifact back").
type Origin int

// The origins of a file.
const (
	// OriginNotArtifact: no record of the path; Kleia did not write it (or
	// wrote it in incognito).
	OriginNotArtifact Origin = iota
	// OriginClean: Kleia wrote it in a clean conversation, and the file is
	// as it wrote it.
	OriginClean
	// OriginContaminated: Kleia wrote it in a conversation that read
	// external content, and the file is as it wrote it.
	OriginContaminated
	// OriginUnknown: a record that cannot be read, or a file changed
	// outside Kleia since its record.
	OriginUnknown
)

// Contaminating tells whether reading a file of this origin brings
// external content: anything but a clean artifact or a file that is not
// one.
func (origin Origin) Contaminating() bool {
	return origin == OriginContaminated || origin == OriginUnknown
}

// OriginOf is the one decision of a file's origin, from the lookup of its
// record (the record and the lookup's error) and its content's hash: no
// record is not an artifact; an unreadable record, or a hash that differs
// from the record's (changed outside Kleia), is unknown; otherwise the
// record tells whether its conversation was contaminated.
func OriginOf(record ports.Artifact, lookupErr error, hash string) Origin {
	switch {
	case errors.Is(lookupErr, ports.ErrArtifactNotFound):
		return OriginNotArtifact
	case lookupErr != nil, record.Hash != hash:
		return OriginUnknown
	case record.Contaminated:
		return OriginContaminated
	default:
		return OriginClean
	}
}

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

// Contaminating implements ports.ArtifactOrigins, reading OriginOf: a file
// with no record is not concerned, and its content is not read; one whose
// latest record was written in a contaminated conversation contaminates,
// without reading it either; otherwise its content is read, and a hash
// that no longer matches the record (changed outside Kleia: unknown
// origin) contaminates. A record or a content that cannot be read
// contaminates too, with its error.
func (origins *Origins) Contaminating(ctx context.Context, path string, content func() ([]byte, error)) (bool, error) {
	record, err := origins.store.ArtifactByPath(ctx, path)
	if err != nil || record.Contaminated {
		// The content cannot change the answer: a contaminated record is
		// contaminated or of unknown origin, whatever the hash, and both
		// contaminate. So it is not read.
		origin := OriginOf(record, err, record.Hash)
		if origin == OriginUnknown {
			return true, fmt.Errorf("artifact: origin of %s: %w", path, err)
		}
		return origin.Contaminating(), nil
	}
	data, err := content()
	if err != nil {
		return true, fmt.Errorf("artifact: content of %s: %w", path, err)
	}
	return OriginOf(record, nil, Hash(data)).Contaminating(), nil
}
