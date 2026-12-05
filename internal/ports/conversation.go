package ports

import (
	"context"
	"errors"
	"time"
)

// ConversationStore is the conversation persistence port.
type ConversationStore interface {
	// Save stores the conversation. The title is written only while the
	// stored one is empty (a new conversation, its first message): once
	// set, it changes through SetTitle and ReplaceTitle alone, so a request
	// saving its messages never brings back a title renamed meanwhile.
	Save(ctx context.Context, c Conversation) error
	// Load returns ErrConversationNotFound if the conversation does not exist.
	Load(ctx context.Context, id ConversationID) (Conversation, error)
	// List returns the conversations, pinned first, then the most
	// recent.
	List(ctx context.Context) ([]ConversationSummary, error)
	// Search looks in titles and messages; results are
	// sorted by relevance.
	Search(ctx context.Context, query string) ([]ConversationSummary, error)
	// SetPinned pins or unpins a conversation.
	SetPinned(ctx context.Context, id ConversationID, pinned bool) error
	// SetTitle sets the title the user chose (Conversation.TitleByUser): a
	// generated title never replaces it. ErrConversationNotFound if the
	// conversation does not exist.
	SetTitle(ctx context.Context, id ConversationID, title string) error
	// ReplaceTitle replaces the title with title only while the user did
	// not choose it and it is still from (a generated title, F15-5); it
	// tells whether it did. ErrConversationNotFound if the conversation
	// does not exist.
	ReplaceTitle(ctx context.Context, id ConversationID, from, title string) (bool, error)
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

// ErrConversationNotFound signals an unknown conversation.
var ErrConversationNotFound = errors.New("conversation introuvable")

// ConversationID identifies a conversation.
type ConversationID string

// Conversation is a complete conversation. The contaminated state is persisted:
// a reopened conversation stays contaminated.
type Conversation struct {
	ID           ConversationID
	Title        string
	Messages     []Message
	Summary      *Summary
	Contaminated bool
	// TitleByUser: the user chose the title (renamed, or named a fork); a
	// generated title never replaces it (F15-5).
	TitleByUser bool
	// Incognito: the conversation was created with incognito on. It is
	// persisted when the History switch is off, and stays incognito: it is
	// never indexed (ADR 0066).
	Incognito bool
	Provider  string
	Model     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Summary is the summary of the older messages of a long conversation.
type Summary struct {
	Text      string
	Covers    int // number of summarized messages, from the start
	CreatedAt time.Time
}

// ConversationSummary is an entry of a list or search result.
type ConversationSummary struct {
	ID           ConversationID
	Title        string
	Snippet      string
	Pinned       bool
	Contaminated bool
	Incognito    bool
	UpdatedAt    time.Time
}
