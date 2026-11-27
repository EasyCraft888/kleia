package ports

import "context"

// ConversationSettings is what the user set for one conversation (ADR 0069).
// The model never reads nor changes it. The provider and the model are not
// here: they are saved with the conversation itself.
type ConversationSettings struct {
	// Permissions is a copy of the rules the user wrote (Settings.Permissions),
	// without the built-in defaults of the core tools nor the contamination
	// settings, which both stay user-level.
	Permissions []PermissionRule
	// ContaminatedGrants are the tools the user trusts in this conversation
	// even once it is contaminated (ADR 0079).
	ContaminatedGrants []Grant
	// Instructions are the conversation's own instructions.
	Instructions string
	// Scope is the id of the search scope the conversation's knowledge
	// search runs in (ADR 0064); "" uses the default scope, and so does an
	// id no scope has any more.
	Scope string
	// Project is the project the conversation belongs to, "" for none
	// (ADR 0082). Only project.Service sets it; every other writer of the
	// settings keeps it.
	Project ProjectID
}

// Clone returns a copy that shares no slice with s.
func (s ConversationSettings) Clone() ConversationSettings {
	s.Permissions = ClonePermissions(s.Permissions)
	s.ContaminatedGrants = CloneGrants(s.ContaminatedGrants)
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

// ConversationSettingsUpdater is a ConversationSettingsStore that changes
// a conversation's settings in one read-modify-write, serialised with the
// others (the history switch): change gets the settings read (the user's
// defaults with found false when the conversation has none) and changes
// them in place; an error from it saves nothing.
type ConversationSettingsUpdater interface {
	UpdateConversationSettings(ctx context.Context, id ConversationID, change func(set *ConversationSettings, found bool) error) error
}

// ConversationPermissions is where the security core finds the permission
// rules of a conversation (ADR 0069). The core looks them up itself, on
// each call; no caller passes them.
type ConversationPermissions interface {
	// Rules returns the conversation's own rules; found is false when it
	// has none (created before E26): the user's current rules apply.
	Rules(ctx context.Context, id ConversationID) (rules []PermissionRule, found bool, err error)
	// ContaminatedGrants returns the dedicated grants the conversation holds
	// (ADR 0079); none for a conversation without settings of its own.
	ContaminatedGrants(ctx context.Context, id ConversationID) ([]Grant, error)
}

// PermissionGrants is where the security core saves what the user granted
// in an approval dialog (ADR 0079). The adapter hides where a
// conversation's settings live (kleia.db, or memory when incognito).
type PermissionGrants interface {
	// GrantRule saves the rule in the conversation's settings ("this
	// conversation"), in place of the exact rule of its pattern. A
	// conversation without settings first gets the copy of the user's rules
	// a new conversation would.
	GrantRule(ctx context.Context, id ConversationID, rule PermissionRule) error
	// GrantContaminated saves a dedicated grant ("yes, always, even in
	// contaminated conversations"), in place of the one of its tool: in the
	// conversation's settings (ScopeConversation), in its project's
	// (ScopeProject, ADR 0082) or in the user's (ScopeDefaults), whose
	// change applies at once. Any other scope is an error, so is
	// ScopeProject for a conversation in no project.
	GrantContaminated(ctx context.Context, id ConversationID, grant Grant, scope Scope) error
	// GrantProjectRule saves the rule in the rules of the conversation's
	// project ("this project", ADR 0082), in place of the exact rule of its
	// pattern, and forgets the session approvals of the project's
	// conversations. A conversation in no project is an error.
	GrantProjectRule(ctx context.Context, id ConversationID, rule PermissionRule) error
}
