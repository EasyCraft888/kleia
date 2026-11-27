package history

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// defaults is the copy of the user's current settings a new conversation
// gets (ADR 0069), none without Deps.Defaults.
func (h *History) defaults() ports.ConversationSettings {
	if h.d.Defaults == nil {
		return ports.ConversationSettings{}
	}
	return h.d.Defaults().Clone()
}

// settingsOf is the settings store of the normal or of the incognito
// conversations, nil when none was given.
func (h *History) settingsOf(incognito bool) ports.ConversationSettingsStore {
	if incognito {
		return h.d.MemorySettings
	}
	return h.d.PersistedSettings
}

// saveSettings saves the settings of a new conversation in the store of
// its owner: always when applied (OpenIn), otherwise only with
// Deps.Defaults. Called with h.mu held.
func (h *History) saveSettings(ctx context.Context, id ports.ConversationID, incognito bool, set ports.ConversationSettings, applied bool) error {
	if h.d.Defaults == nil && !applied {
		return nil
	}
	store := h.settingsOf(incognito)
	if store == nil {
		return errors.New("history: no conversation settings store")
	}
	if err := store.SetConversationSettings(ctx, id, set); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	return nil
}

// Settings returns the settings store that follows the conversations
// (ADR 0069): the settings of an incognito conversation stay in memory with
// it, never on disk; a discarded one has none. A conversation without
// settings (created before E26) reads the user's current defaults, with
// found false.
func (h *History) Settings() ports.ConversationSettingsStore { return settings{h: h} }

type settings struct{ h *History }

// route returns the settings store of the conversation's owner (nil when
// no store was given), or ports.ErrConversationNotFound for a discarded
// conversation.
func (s settings) route(id ports.ConversationID) (ports.ConversationSettingsStore, error) {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	switch {
	case s.h.discarded[id]:
		return nil, fmt.Errorf("history: %w", ports.ErrConversationNotFound)
	case s.h.incognito[id]:
		return s.h.d.MemorySettings, nil
	default:
		return s.h.d.PersistedSettings, nil
	}
}

func (s settings) ConversationSettings(ctx context.Context, id ports.ConversationID) (ports.ConversationSettings, bool, error) {
	store, err := s.route(id)
	if err != nil {
		return ports.ConversationSettings{}, false, err
	}
	if store != nil {
		set, found, err := store.ConversationSettings(ctx, id)
		if err != nil || found {
			return set, found, err //nolint:wrapcheck // the store's own error
		}
	}
	if s.h.d.Defaults == nil {
		return ports.ConversationSettings{}, false, nil
	}
	return s.h.d.Defaults().Clone(), false, nil
}

func (s settings) SetConversationSettings(ctx context.Context, id ports.ConversationID, set ports.ConversationSettings) error {
	store, err := s.route(id)
	if err != nil {
		return err
	}
	if store == nil {
		return errors.New("history: no conversation settings store")
	}
	return store.SetConversationSettings(ctx, id, set.Clone()) //nolint:wrapcheck // the store's own error
}

// Permissions are the rules of each conversation as the security core reads
// them (ADR 0069), through Settings: found is false for a conversation
// without settings of its own, which follows the user's current rules.
func (h *History) Permissions() ports.ConversationPermissions { return permissions{s: settings{h: h}} }

type permissions struct{ s settings }

func (p permissions) Rules(ctx context.Context, id ports.ConversationID) ([]ports.PermissionRule, bool, error) {
	set, found, err := p.s.ConversationSettings(ctx, id)
	if err != nil || !found {
		return nil, false, err
	}
	return set.Permissions, true, nil
}

// ContaminatedGrants are the dedicated grants the conversation holds (ADR
// 0079); none for a conversation without settings of its own.
func (p permissions) ContaminatedGrants(ctx context.Context, id ports.ConversationID) ([]ports.Grant, error) {
	set, found, err := p.s.ConversationSettings(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	return set.ContaminatedGrants, nil
}

// Grants saves what the user granted a conversation from a permission
// request (ADR 0079), through Settings: in kleia.db, or in memory for an
// incognito conversation. A conversation without settings of its own
// first gets the copy of the user's rules a new conversation would. A
// dedicated grant for the user's defaults goes to Deps.SaveDefaultGrant.
func (h *History) Grants() ports.PermissionGrants { return grants{s: settings{h: h}} }

type grants struct{ s settings }

func (g grants) GrantContaminated(ctx context.Context, id ports.ConversationID, grant ports.Grant, scope ports.Scope) error {
	switch scope {
	case ports.ScopeConversation:
		return g.s.UpdateConversationSettings(ctx, id, func(set *ports.ConversationSettings, _ bool) error {
			set.ContaminatedGrants = policy.WithGrant(set.ContaminatedGrants, grant)
			return nil
		})
	case ports.ScopeDefaults:
		// An incognito conversation's grants stay in its memory (ADR 0036).
		if g.s.h.IsIncognito(id) {
			return errors.New("history: an incognito conversation never saves to the user's settings")
		}
		if g.s.h.d.SaveDefaultGrant == nil {
			return errors.New("history: the user's settings cannot be saved")
		}
		return g.s.h.d.SaveDefaultGrant(ctx, grant)
	default:
		return fmt.Errorf("history: no grant for the scope %q", scope)
	}
}

// GrantProjectRule implements ports.PermissionGrants: the history keeps no
// project, so it saves none. project.Grants, over these grants, saves "this
// project" through the project service (ADR 0082).
func (g grants) GrantProjectRule(context.Context, ports.ConversationID, ports.PermissionRule) error {
	return errors.New("history: a project's rules are saved by the project service")
}

func (g grants) GrantRule(ctx context.Context, id ports.ConversationID, rule ports.PermissionRule) error {
	return g.s.UpdateConversationSettings(ctx, id, func(set *ports.ConversationSettings, _ bool) error {
		set.Permissions = policy.WithRule(set.Permissions, rule)
		return nil
	})
}

// UpdateConversationSettings implements ports.ConversationSettingsUpdater:
// one read-modify-write at a time, so a grant and a change of the user
// never lose each other's rules. A conversation without settings reads the
// user's current defaults (found false).
func (s settings) UpdateConversationSettings(ctx context.Context, id ports.ConversationID,
	change func(set *ports.ConversationSettings, found bool) error,
) error {
	s.h.settingsMu.Lock()
	defer s.h.settingsMu.Unlock()
	set, found, err := s.ConversationSettings(ctx, id)
	if err != nil {
		return err
	}
	if err := change(&set, found); err != nil {
		return err
	}
	return s.SetConversationSettings(ctx, id, set)
}

// UpdateConversationSettings implements ports.ConversationSettingsUpdater
// on the history itself, as Settings does (ADR 0082: project.Service moves
// a conversation through it).
func (h *History) UpdateConversationSettings(ctx context.Context, id ports.ConversationID,
	change func(set *ports.ConversationSettings, found bool) error,
) error {
	return settings{h: h}.UpdateConversationSettings(ctx, id, change)
}
