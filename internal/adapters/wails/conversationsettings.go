package wails

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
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
	// Scope is the id of the search scope the conversation chose, "" for
	// the default one. The scopes a conversation may choose are in
	// Scopes.
	Scope string `json:"scope"`
	// ScopeMissing: the chosen scope no longer exists (deleted since), the
	// default scope applies instead.
	ScopeMissing bool `json:"scopeMissing"`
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
	// Knowledge returns the current search settings: the named scopes a
	// conversation may choose.
	Knowledge func() ports.KnowledgeSettings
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
	v := ConversationSettingsView{Permissions: []PermissionView{}, Instructions: set.Instructions, Custom: found, Scope: set.Scope}
	if set.Scope != "" && s.d.Knowledge != nil {
		_, v.ScopeMissing = scope.ForConversation(s.d.Knowledge(), set.Scope)
	}
	for _, r := range set.Permissions {
		v.Permissions = append(v.Permissions, permissionView(r))
	}
	return v, nil
}

// SetPermissions replaces the conversation's rules. A rule that would make
// a registered tool looser than the user's rules is refused with
// settings.above_ceiling {pattern, tool}; an invalid one with
// settings.invalid_pattern. The conversation's session approvals are
// forgotten.
func (s *ConversationSettingsService) SetPermissions(ctx context.Context, id string, rules []PermissionView) error {
	out := permissionRules(rules)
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

// SetScope chooses the search scope of the conversation's knowledge search
// (E26-8): a scope id, or "" for the user's default scope. An id no scope
// has is refused with knowledge.scope_not_found {id}. The model never
// reads nor changes this choice.
func (s *ConversationSettingsService) SetScope(ctx context.Context, id, scopeID string) error {
	scopeID = strings.TrimSpace(scopeID)
	if scopeID != "" {
		var k ports.KnowledgeSettings
		if s.d.Knowledge != nil {
			k = s.d.Knowledge()
		}
		if _, ok := scope.Find(k, scopeID); !ok {
			return fail(errcode.New(errcode.KnowledgeScopeNotFound, "id", scopeID))
		}
	}
	return s.update(ctx, ports.ConversationID(id), func(set *ports.ConversationSettings) { set.Scope = scopeID })
}

// ConversationToolView is one registered tool as the Permissions tab of
// the conversation panel shows it (E26-4).
type ConversationToolView struct {
	Tool string `json:"tool"`
	// Module groups the tools: the prefix before the first dot, "" for a
	// tool without one (ask_user).
	Module string `json:"module"`
	// Level is the tool's level in this conversation.
	Level string `json:"level"`
	// DefaultLevel is its level under the user's current defaults, the
	// built-in ones included.
	DefaultLevel string `json:"defaultLevel"`
	// Differs: Level is not DefaultLevel.
	Differs bool `json:"differs"`
	// Allowed are the levels the user may choose, from the loosest: never
	// looser than DefaultLevel.
	Allowed []string `json:"allowed"`
}

// Tools lists every registered tool, forbidden ones included, with its
// level in the conversation and under the user's current defaults (ADR
// 0069). A conversation without settings of its own follows the defaults.
func (s *ConversationSettingsService) Tools(ctx context.Context, id string) ([]ConversationToolView, error) {
	set, found, err := s.d.Store.ConversationSettings(ctx, ports.ConversationID(id))
	if err != nil {
		return nil, fail(err)
	}
	levels, err := s.d.Ceiling().ToolLevels(set.Permissions, found, s.d.Tools())
	if err != nil {
		return nil, fail(errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", ""))
	}
	out := make([]ConversationToolView, 0, len(levels))
	for _, l := range levels {
		module, _, ok := strings.Cut(l.Tool, ".")
		if !ok {
			module = ""
		}
		allowed := make([]string, 0, len(l.Allowed))
		for _, a := range l.Allowed {
			allowed = append(allowed, string(a))
		}
		out = append(out, ConversationToolView{
			Tool: l.Tool, Module: module, Level: string(l.Level), DefaultLevel: string(l.Default),
			Differs: l.Differs(), Allowed: allowed,
		})
	}
	return out, nil
}

// SetToolLevel gives one tool a level in the conversation: an exact rule
// for it, added to the conversation's rules or replacing the one it had
// (a conversation without settings starts from a copy of the user's
// rules). It is checked like SetPermissions: a level looser than the
// user's is refused with settings.above_ceiling {pattern, tool}. The
// conversation's session approvals are forgotten.
func (s *ConversationSettingsService) SetToolLevel(ctx context.Context, id, tool, level string) error {
	conv := ports.ConversationID(id)
	err := s.change(ctx, conv, func(set *ports.ConversationSettings, found bool) error {
		base := set.Permissions
		if !found {
			base = slices.Clone(s.d.Defaults())
		}
		rules := policy.WithLevel(base, strings.TrimSpace(tool), ports.PermissionLevel(level))
		if err := policy.CheckWithin(s.d.Ceiling(), rules, s.d.Tools()); err != nil {
			return err //nolint:wrapcheck // a coded error, wrapped by fail
		}
		set.Permissions = rules
		return nil
	})
	if err != nil {
		return fail(err)
	}
	if s.d.Forget != nil {
		s.d.Forget(conv)
	}
	return nil
}

// ConversationScopeView is a named search scope a conversation may choose.
type ConversationScopeView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Default: the user's default scope, used when the conversation
	// chooses none.
	Default bool `json:"default"`
}

// Scopes lists the named search scopes a conversation may choose (E26-8),
// the default one flagged.
func (s *ConversationSettingsService) Scopes() []ConversationScopeView {
	out := []ConversationScopeView{}
	if s.d.Knowledge == nil {
		return out
	}
	k := s.d.Knowledge()
	for _, sc := range k.Scopes {
		out = append(out, ConversationScopeView{ID: sc.ID, Name: sc.Name, Default: sc.ID == k.DefaultScope})
	}
	return out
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
	if err := s.change(ctx, id, func(set *ports.ConversationSettings, _ bool) error { change(set); return nil }); err != nil {
		return fail(err)
	}
	return nil
}

// change is one read-modify-write of the settings: through the store's
// own serialisation when it has one (the history switch, shared with the
// permissions the user grants from a request, ADR 0079), under this
// service's lock otherwise.
func (s *ConversationSettingsService) change(ctx context.Context, id ports.ConversationID,
	change func(set *ports.ConversationSettings, found bool) error,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, ok := s.d.Store.(ports.ConversationSettingsUpdater); ok {
		return u.UpdateConversationSettings(ctx, id, change) //nolint:wrapcheck // wrapped by the callers
	}
	set, found, err := s.d.Store.ConversationSettings(ctx, id)
	if err != nil {
		return err //nolint:wrapcheck // wrapped by the callers
	}
	if err := change(&set, found); err != nil {
		return err
	}
	return s.d.Store.SetConversationSettings(ctx, id, set) //nolint:wrapcheck // wrapped by the callers
}
