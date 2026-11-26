package ports

import (
	"context"
	"slices"
)

// ConversationSettings is what the user set for one conversation (ADR 0069).
// The model never reads nor changes it. The provider and the model are not
// here: they are saved with the conversation itself.
type ConversationSettings struct {
	// Permissions is a copy of the rules the user wrote (Settings.Permissions),
	// without the built-in defaults of the core tools nor the contamination
	// settings, which both stay user-level.
	Permissions []PermissionRule
	// Instructions are the conversation's own instructions.
	Instructions string
}

// Clone returns a copy that shares no slice with s.
func (s ConversationSettings) Clone() ConversationSettings {
	s.Permissions = slices.Clone(s.Permissions)
	return s
}

// ConversationSettingsStore keeps the settings of each conversation. They
// live with the conversation and go with it.
type ConversationSettingsStore interface {
	// ConversationSettings returns the conversation's settings; found is
	// false when none were saved.
	ConversationSettings(ctx context.Context, id ConversationID) (s ConversationSettings, found bool, err error)
	// SetConversationSettings replaces them. ErrConversationNotFound if the
	// conversation does not exist.
	SetConversationSettings(ctx context.Context, id ConversationID, s ConversationSettings) error
}
