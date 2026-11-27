package knowledge

import (
	"context"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ConversationScope is the Scope of SearchDeps that follows the
// conversation the call runs in: in a project conversation, the scope the
// project names (E30-4, ADR 0082), read at each search; elsewhere the scope
// its settings chose (E26-8, ADR 0069); the default one when either names
// none or the scope named was deleted (scope.ForConversation). knowledge returns the current search
// settings; settings holds each conversation's settings (the history
// switch, so an incognito conversation's choice is read from memory). A
// call outside any conversation searches the default scope. A sub-agent's
// calls carry its parent's conversation, so they follow its choice.
//
// Settings that cannot be read refuse the search, with
// command.conversation_settings_unavailable: falling back to the default
// scope could search more than the conversation was given. The security
// core already refuses the call in that case (it reads the same settings
// for the rules); this is the same refusal, should only this read fail. A
// project that cannot be looked up refuses it too, with
// command.project_unavailable: the project's scope may be narrower.
// projects nil: no projects.
func ConversationScope(knowledge func() ports.KnowledgeSettings, settings ports.ConversationSettingsStore,
	projects ports.ConversationProjects,
) func(context.Context) (ports.KnowledgeScope, error) {
	return func(ctx context.Context) (ports.KnowledgeScope, error) {
		k := knowledge()
		inv, ok := command.InvocationFrom(ctx)
		if !ok || inv.Conversation == "" || settings == nil {
			return scope.Active(k), nil
		}
		if projects != nil {
			p, found, err := projects.ProjectOf(ctx, inv.Conversation)
			if err != nil {
				return ports.KnowledgeScope{}, errcode.Wrap(errcode.CommandProjectUnavailable, err)
			}
			if found {
				s, _ := scope.ForConversation(k, p.Scope)
				return s, nil
			}
		}
		set, _, err := settings.ConversationSettings(ctx, inv.Conversation)
		if err != nil {
			return ports.KnowledgeScope{}, errcode.Wrap(errcode.CommandConversationSettingsUnavailable, err)
		}
		s, _ := scope.ForConversation(k, set.Scope)
		return s, nil
	}
}
