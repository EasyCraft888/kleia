package ports

import (
	"context"
	"errors"
	"time"
)

// ConversationStore est le port de persistance des conversations.
type ConversationStore interface {
	Save(ctx context.Context, c Conversation) error
	// Load renvoie ErrConversationNotFound si la conversation n'existe pas.
	Load(ctx context.Context, id ConversationID) (Conversation, error)
	// List renvoie les conversations, épinglées d'abord, puis les plus
	// récentes.
	List(ctx context.Context) ([]ConversationSummary, error)
	// Search cherche dans les titres et les messages ; les résultats sont
	// triés par pertinence.
	Search(ctx context.Context, query string) ([]ConversationSummary, error)
	// SetPinned épingle ou désépingle une conversation.
	SetPinned(ctx context.Context, id ConversationID, pinned bool) error
	// Delete removes a conversation and its messages. It returns the ids of
	// the attachments the conversation referenced that no remaining message
	// references, whose blobs can go. ErrConversationNotFound if the
	// conversation does not exist.
	Delete(ctx context.Context, id ConversationID) (orphans []string, err error)
	// AttachmentIDs returns the distinct ids of the attachments the saved
	// messages reference, in no particular order (the sweep of unreferenced
	// blobs).
	AttachmentIDs(ctx context.Context) ([]string, error)
	// SavedSummary returns a summary a saved message sent of the attachment
	// id (AttachmentPart.Derived of mode DerivedSummary), nil if none: the
	// same file attached again is not summarized, nor billed, again.
	SavedSummary(ctx context.Context, id string) (*AttachmentDerived, error)
	// SavedTranscript returns the transcript a saved message keeps of the
	// audio or video attachment id (AttachmentPart.Transcript), nil if
	// none: the same file attached again is not transcribed again.
	SavedTranscript(ctx context.Context, id string) (*AttachmentTranscript, error)
}

// ErrConversationNotFound signale une conversation inconnue.
var ErrConversationNotFound = errors.New("conversation introuvable")

// ConversationID identifie une conversation.
type ConversationID string

// Conversation est une conversation complète. L'état contaminé est persisté :
// une conversation rouverte reste contaminée.
type Conversation struct {
	ID           ConversationID
	Title        string
	Messages     []Message
	Summary      *Summary
	Contaminated bool
	Provider     string
	Model        string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Summary est le résumé des anciens messages d'une longue conversation.
type Summary struct {
	Text      string
	Covers    int // nombre de messages résumés, depuis le début
	CreatedAt time.Time
}

// ConversationSummary est une entrée de liste ou de résultat de recherche.
type ConversationSummary struct {
	ID           ConversationID
	Title        string
	Snippet      string
	Pinned       bool
	Contaminated bool
	UpdatedAt    time.Time
}
