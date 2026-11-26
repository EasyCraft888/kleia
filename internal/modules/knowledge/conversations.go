package knowledge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Conversations is the feed of Kleia's past conversations (E25-4, ADR
// 0066, 0068): a conversation is one item, its id the reference, with a section
// per exchange — the user's text and the assistant's text only, never a tool
// result, an attachment or a summary —, dated by the user's message.
//
// A conversation updated less than quiet ago at now() is still going on: it
// is left as it is indexed until a later pass, so a live conversation is
// not embedded again at each turn. An incognito conversation is never
// listed, even when the History switch kept it.
func Conversations(store ports.ConversationStore, quiet time.Duration, now func() time.Time) ports.KnowledgeFeed {
	c := conversations{store: store, quiet: quiet, now: now}
	return own{kind: ports.KnowledgeConversation, list: c.list, read: c.read}
}

type conversations struct {
	store ports.ConversationStore
	quiet time.Duration
	now   func() time.Time
}

func (c conversations) list(ctx context.Context) ([]ports.KnowledgeItem, error) {
	all, err := c.store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("knowledge: conversations: %w", err)
	}
	now := c.now()
	out := make([]ports.KnowledgeItem, 0, len(all))
	for _, s := range all {
		if s.Incognito {
			continue
		}
		ref := string(s.ID)
		if now.Sub(s.UpdatedAt) < c.quiet {
			out = append(out, ports.KnowledgeItem{Ref: ref, Later: true})
			continue
		}
		sections, err := c.read(ctx, ref)
		switch {
		case errors.Is(err, ports.ErrConversationNotFound):
			continue // deleted since the listing: forgotten
		case err != nil:
			// Left as it is indexed: a read that fails is not a deletion.
			slog.Warn("knowledge: conversation", "id", ref, "err", err)
			out = append(out, ports.KnowledgeItem{Ref: ref, Later: true})
			continue
		}
		if len(sections) == 0 {
			continue // nothing said yet
		}
		out = append(out, ports.KnowledgeItem{Ref: ref, Fingerprint: Fingerprint(sectionsText(sections))})
	}
	return out, nil
}

func (c conversations) read(ctx context.Context, ref string) ([]ports.KnowledgeSection, error) {
	conv, err := c.store.Load(ctx, ports.ConversationID(ref))
	if err != nil {
		return nil, fmt.Errorf("knowledge: conversation %s: %w", ref, err)
	}
	if conv.Incognito {
		return nil, nil
	}
	return exchanges(conv.Messages), nil
}

// exchanges are the sections of a conversation: from a message of the user
// to the next one, what the user wrote and what the assistant answered, in
// text. The messages before the first one of the user are left out.
func exchanges(messages []ports.Message) []ports.KnowledgeSection {
	var out []ports.KnowledgeSection
	var user, assistant []string
	var at time.Time
	started := false
	flush := func() {
		if started && (len(user) > 0 || len(assistant) > 0) {
			text := strings.Join(append(user, assistant...), "\n\n")
			out = append(out, ports.KnowledgeSection{Text: text, Meta: ports.KnowledgeMeta{Date: at}})
		}
		user, assistant = nil, nil
	}
	for _, m := range messages {
		if m.Origin == ports.OriginTool || m.Origin == ports.OriginExternal {
			continue
		}
		switch m.Role {
		case ports.RoleUser:
			flush()
			started, at = true, m.At
			user = append(user, texts(m)...)
		case ports.RoleAssistant:
			assistant = append(assistant, texts(m)...)
		default: // tool results and anything else are not the exchange
		}
	}
	flush()
	return out
}

// texts are the non-blank text parts of a message.
func texts(m ports.Message) []string {
	var out []string
	for _, p := range m.Parts {
		if t, ok := p.(ports.TextPart); ok && strings.TrimSpace(t.Text) != "" {
			out = append(out, t.Text)
		}
	}
	return out
}

// sectionsText is the text the sections index.
func sectionsText(sections []ports.KnowledgeSection) string {
	all := make([]string, len(sections))
	for i, s := range sections {
		all[i] = s.Text
	}
	return strings.Join(all, "\n\n")
}

// IndexedConversations is store as Kleia writes to it, keeping the index in
// step (ADR 0066): a conversation deleted leaves index before Delete
// returns. A save does not ask for a pass: the periodic pass indexes a
// conversation once it is quiet.
func IndexedConversations(store ports.ConversationStore, ix *Indexer, index ports.KnowledgeIndex) ports.ConversationStore {
	return indexedConversations{ConversationStore: store, ix: ix, index: index}
}

type indexedConversations struct {
	ports.ConversationStore
	ix    *Indexer
	index ports.KnowledgeIndex
}

// Delete forgets the conversation's chunks once it is deleted. Forgetting
// failing does not fail the deletion: the next pass, which no longer lists
// the conversation, forgets it.
func (s indexedConversations) Delete(ctx context.Context, id ports.ConversationID) ([]string, error) {
	orphans, err := s.ConversationStore.Delete(ctx, id)
	if err != nil {
		return orphans, err //nolint:wrapcheck // a pass-through: the caller wraps
	}
	ref := ports.KnowledgeRef{Kind: ports.KnowledgeConversation, Ref: string(id)}
	s.ix.Deleted(ref)
	if err := s.index.Forget(ctx, ref); err != nil {
		slog.Warn("knowledge: forget a deleted conversation", "id", id, "err", err)
	}
	return orphans, nil
}
