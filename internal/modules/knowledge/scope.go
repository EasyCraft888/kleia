package knowledge

import (
	"context"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ConversationScope is the Scope of SearchDeps that follows the
// conversation the call runs in (E26-8): the scope its settings chose
// (ADR 0069), or the default one when it chose none or the chosen scope was
// deleted (scope.ForConversation). knowledge returns the current search
// settings; settings holds each conversation's settings (the history
// switch, so an incognito conversation's choice is read from memory). A
// call outside any conversation searches the default scope. A sub-agent's
// calls carry its parent's conversation, so they follow its choice.
//
// Settings that cannot be read refuse the search, with
// command.conversation_settings_unavailable: falling back to the default
// scope could search more than the conversation was given. The security
// core already refuses the call in that case (it reads the same settings
// for the rules); this is the same refusal, should only this read fail.
func ConversationScope(knowledge func() ports.KnowledgeSettings, settings ports.ConversationSettingsStore) func(context.Context) (ports.KnowledgeScope, error) {
	return func(ctx context.Context) (ports.KnowledgeScope, error) {
		k := knowledge()
		inv, ok := command.InvocationFrom(ctx)
		if !ok || inv.Conversation == "" || settings == nil {
			return scope.Active(k), nil
		}
		set, _, err := settings.ConversationSettings(ctx, inv.Conversation)
		if err != nil {
			return ports.KnowledgeScope{}, errcode.Wrap(errcode.CommandConversationSettingsUnavailable, err)
		}
		s, _ := scope.ForConversation(k, set.Scope)
		return s, nil
	}
}
