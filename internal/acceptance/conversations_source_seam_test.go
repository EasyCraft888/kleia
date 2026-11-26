package acceptance_test

import (
	"time"

	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// E25-4 seam: the only place the steps reach what E25-4 creates — the
// conversations feed of the knowledge module, the ConversationStore
// decorator and the exclusion of the current conversation from a search
// (ADR 0066):
//
//	withConversationsSource: d with the conversations feed over
//	  conversations (ref = the conversation's id, a section per exchange
//	  holding the user's text and the assistant's text only — no tool
//	  result, attachment or summary —, Meta.Date = the user message's At,
//	  fingerprint = SHA-256 of the indexed text), listing only the
//	  conversations quiet for one rescan interval (d.Rescan) at now(),
//	  registered as cmd/assistant registers it: only while a scope of
//	  settings() includes the conversations.
//	conversationsThroughKleia: the ConversationStore decorator cmd/assistant
//	  gives the application — Delete calls index.Forget({conversation, id})
//	  before it returns (Indexer.Deleted first, as for the notes). Save does
//	  not nudge: the periodic pass picks a conversation up once it is quiet.
//	searchExceptingCurrent: the SearchDeps cmd/assistant gives
//	  knowledge.search, if excluding the conversation a search runs in
//	  (KnowledgeClause.ExceptRefs, filled from command.InvocationFrom) needs
//	  one; d as it is when the handler does it alone.
//
// Nothing else in the steps names these declarations.

// withConversationsSource adds the conversations feed to the indexer's
// dependencies.
func withConversationsSource(d knowledge.Deps, conversations ports.ConversationStore, settings func() ports.KnowledgeSettings, now func() time.Time) knowledge.Deps {
	d.Content = append(d.Content, knowledge.Conversations(conversations, d.Rescan, now))
	if d.Scopes == nil {
		d.Scopes = func() []ports.KnowledgeScope { return settings().Scopes }
	}
	return d
}

// conversationsThroughKleia is the ConversationStore as Kleia writes to it:
// a deletion leaves the index at once.
func conversationsThroughKleia(conversations ports.ConversationStore, ix *knowledge.Indexer, index ports.KnowledgeIndex) ports.ConversationStore {
	return knowledge.IndexedConversations(conversations, ix, index)
}

// searchExceptingCurrent is the dependencies of knowledge.search as
// cmd/assistant builds them.
func searchExceptingCurrent(d knowledge.SearchDeps) knowledge.SearchDeps {
	return d
}
