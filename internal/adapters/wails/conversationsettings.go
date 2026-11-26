package wails

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// ConversationSettingsView is what the user set for one conversation
// (ADR 0069).
type ConversationSettingsView struct {
	Permissions  []PermissionView `json:"permissions"`
	Instructions string           `json:"instructions"`
	// Custom: the conversation has settings of its own; false for one
	// created before E26, which follows the user's current rules (shown in
	// Permissions).
	Custom bool `json:"custom"`
}

// ConversationSettingsDeps are the dependencies of the service.
type ConversationSettingsDeps struct {
	// Store keeps the settings of each conversation (the history switch).
	Store ports.ConversationSettingsStore
	// Ceiling is the user's current policy, the built-in defaults included:
	// no conversation rule may be looser.
	Ceiling func() *policy.Policy
	// Tools are the names of the registered tools, forbidden ones included.
	Tools func() []string
	// Defaults are the rules the user wrote, copied by "reset to my
	// defaults".
	Defaults func() []ports.PermissionRule
	// Forget forgets the session approvals of a conversation.
	Forget func(ports.ConversationID)
}

// ConversationSettingsService lets the user read and change the settings
// of one conversation. It is a user action only: no tool reaches it, and
// the model never reads nor changes these settings (ADR 0069). A change
// keeps the fields it does not touch.
type ConversationSettingsService struct {
	d  ConversationSettingsDeps
	mu sync.Mutex // one read-modify-write at a time
}

// NewConversationSettingsService creates the service.
func NewConversationSettingsService(d ConversationSettingsDeps) *ConversationSettingsService {
	return &ConversationSettingsService{d: d}
}

// Get returns the conversation's settings.
func (s *ConversationSettingsService) Get(ctx context.Context, id string) (ConversationSettingsView, error) {
	set, found, err := s.d.Store.ConversationSettings(ctx, ports.ConversationID(id))
	if err != nil {
		return ConversationSettingsView{}, fail(err)
	}
	v := ConversationSettingsView{Permissions: []PermissionView{}, Instructions: set.Instructions, Custom: found}
	for _, r := range set.Permissions {
		v.Permissions = append(v.Permissions, PermissionView{Pattern: r.Pattern, Level: string(r.Level)})
	}
	return v, nil
}

// SetPermissions replaces the conversation's rules. A rule that would make
// a registered tool looser than the user's rules is refused with
// settings.above_ceiling {pattern, tool}; an invalid one with
// settings.invalid_pattern. The conversation's session approvals are
// forgotten.
func (s *ConversationSettingsService) SetPermissions(ctx context.Context, id string, rules []PermissionView) error {
	out := make([]ports.PermissionRule, 0, len(rules))
	for _, r := range rules {
		out = append(out, ports.PermissionRule{Pattern: strings.TrimSpace(r.Pattern), Level: ports.PermissionLevel(r.Level)})
	}
	if err := policy.CheckWithin(s.d.Ceiling(), out, s.d.Tools()); err != nil {
		return fail(err)
	}
	return s.setPermissions(ctx, ports.ConversationID(id), out)
}

// ResetPermissions replaces the conversation's rules by a copy of the rules
// the user wrote now ("reset to my defaults"). The conversation's session
// approvals are forgotten.
func (s *ConversationSettingsService) ResetPermissions(ctx context.Context, id string) error {
	return s.setPermissions(ctx, ports.ConversationID(id), slices.Clone(s.d.Defaults()))
}

// SetInstructions replaces the conversation's own instructions.
func (s *ConversationSettingsService) SetInstructions(ctx context.Context, id, text string) error {
	return s.update(ctx, ports.ConversationID(id), func(set *ports.ConversationSettings) { set.Instructions = text })
}

func (s *ConversationSettingsService) setPermissions(ctx context.Context, id ports.ConversationID, rules []ports.PermissionRule) error {
	if err := s.update(ctx, id, func(set *ports.ConversationSettings) { set.Permissions = rules }); err != nil {
		return err
	}
	if s.d.Forget != nil {
		s.d.Forget(id)
	}
	return nil
}

// update reads the settings, changes them with change and saves them.
func (s *ConversationSettingsService) update(ctx context.Context, id ports.ConversationID, change func(*ports.ConversationSettings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	set, _, err := s.d.Store.ConversationSettings(ctx, id)
	if err != nil {
		return fail(err)
	}
	change(&set)
	if err := s.d.Store.SetConversationSettings(ctx, id, set); err != nil {
		return fail(err)
	}
	return nil
}
