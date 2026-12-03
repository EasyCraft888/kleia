package ports

import (
	"context"
	"errors"
	"time"
)

// ArtifactKind is the kind of an artifact, given by the extension of its
// file (ADR 0088).
type ArtifactKind string

// The kinds of artifact.
const (
	ArtifactPage         ArtifactKind = "page"         // .html, .htm
	ArtifactSpreadsheet  ArtifactKind = "spreadsheet"  // .xlsx
	ArtifactDocument     ArtifactKind = "document"     // .docx
	ArtifactPresentation ArtifactKind = "presentation" // .pptx
)

// Artifact is Kleia's light record of a file the assistant made (ADR 0088):
// the file is the artifact, the record keeps where it is and where it came
// from. It tolerates a file missing, moved or edited.
type Artifact struct {
	ID   string
	Path string // absolute path of the file
	Kind ArtifactKind
	// Conversation is the conversation that wrote the file.
	Conversation ConversationID
	// Hash is the hex SHA-256 of the content Kleia last wrote.
	Hash string
	// Contaminated: the file was written or changed in a contaminated
	// conversation; once set, it stays.
	Contaminated bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ErrArtifactNotFound means no record has this id or this path.
var ErrArtifactNotFound = errors.New("artifact not found")

// ArtifactStore keeps the records of the artifacts. The records of a
// conversation go with it; their files stay.
type ArtifactStore interface {
	// SaveArtifact adds a record.
	SaveArtifact(ctx context.Context, artifact Artifact) error
	// UpdateArtifact replaces the hash, the contamination and the update
	// time of the record of artifact.ID: ErrArtifactNotFound if none.
	UpdateArtifact(ctx context.Context, artifact Artifact) error
	// Artifact returns the record of an id: ErrArtifactNotFound if none.
	Artifact(ctx context.Context, id string) (Artifact, error)
	// ArtifactByPath returns the record of a path: ErrArtifactNotFound if
	// none.
	ArtifactByPath(ctx context.Context, path string) (Artifact, error)
}

// ArtifactOrigins tells whether reading a file brings external content
// because it is an artifact (ADR 0088, "Reading an artifact back"): the
// readers of files (the files tools, the attachments) ask it.
type ArtifactOrigins interface {
	// Contaminating reports whether the file at path has a record written
	// in a contaminated conversation, or one whose hash no longer matches
	// its content (unknown origin). content reads the file's whole content;
	// it is called only when the file has a record, so a file with no
	// record (false) costs no read. An error is returned with true: an
	// origin or a content that cannot be read contaminates.
	Contaminating(ctx context.Context, path string, content func() ([]byte, error)) (bool, error)
}

// ArtifactHostStore keeps the hosts a page may read from without asking
// (ADR 0088, "A page reads data through a brokered request"): an approval
// is bound to the page's content hash, so a changed page asks again.
type ArtifactHostStore interface {
	// ApproveArtifactHost remembers that the page of hash may read from
	// host; approving it again changes nothing.
	ApproveArtifactHost(ctx context.Context, hash, host string, at time.Time) error
	// ArtifactHosts returns the hosts the page of hash may read from, in
	// alphabetical order; none: an empty list.
	ArtifactHosts(ctx context.Context, hash string) ([]string, error)
	// RevokeArtifactHost forgets an approval; one that is not there is no
	// error.
	RevokeArtifactHost(ctx context.Context, hash, host string) error
}
