package ports

import (
	"context"
	"time"
)

// ConversationStore est le port de persistance des conversations.
type ConversationStore interface {
	Save(ctx context.Context, c Conversation) error
	Load(ctx context.Context, id ConversationID) (Conversation, error)
	Search(ctx context.Context, query string) ([]ConversationSummary, error)
}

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
	ID        ConversationID
	Title     string
	Snippet   string
	Pinned    bool
	UpdatedAt time.Time
}
