package wails

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
)

// ChatToolCall is a tool call of an assistant turn, with its result once
// known.
type ChatToolCall struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Args   json.RawMessage `json:"args,omitempty"`
	Status string          `json:"status,omitempty"` // command.Status; empty: no result
	Result string          `json:"result,omitempty"`
	Error  *ErrorPayload   `json:"error,omitempty"`
}

// ChatMessage is a turn of the conversation as the interface shows it.
type ChatMessage struct {
	Role string `json:"role"` // user, assistant
	Text string `json:"text"`
	// At is an RFC 3339 date, empty if unknown.
	At        string         `json:"at,omitempty"`
	ToolCalls []ChatToolCall `json:"toolCalls,omitempty"`
}

// ChatState is a conversation opened in the interface.
type ChatState struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Tainted  bool          `json:"tainted"`
	Running  bool          `json:"running"`
	Provider string        `json:"provider,omitempty"`
	Model    string        `json:"model,omitempty"`
	Messages []ChatMessage `json:"messages"`
}

// ChatService sends messages to the agent and stops it.
type ChatService struct {
	sessions *session.Manager
	store    ports.ConversationStore
}

// NewChatService creates the service.
func NewChatService(sessions *session.Manager, store ports.ConversationStore) *ChatService {
	return &ChatService{sessions: sessions, store: store}
}

// Open returns a conversation with its messages.
func (s *ChatService) Open(ctx context.Context, id string) (ChatState, error) {
	c, err := s.store.Load(ctx, ports.ConversationID(id))
	if err != nil {
		return ChatState{}, fail(withID(err, id))
	}
	return ChatState{
		ID: id, Title: c.Title, Tainted: c.Contaminated, Running: s.sessions.Running(c.ID),
		Provider: c.Provider, Model: c.Model, Messages: Transcript(c.Messages),
	}, nil
}

// Send sends the user's message; the answer streams through agent:event.
// It returns as soon as the request has started.
func (s *ChatService) Send(ctx context.Context, id, text string) error {
	if _, err := s.sessions.Start(ctx, ports.ConversationID(id), text); err != nil {
		return fail(withID(err, id))
	}
	return nil
}

// Cancel stops the running request of the conversation, immediately.
func (s *ChatService) Cancel(id string) bool {
	return s.sessions.Cancel(ports.ConversationID(id))
}

// Transcript turns the history into turns: tool results are attached to
// their calls, tool messages are not shown on their own.
func Transcript(msgs []ports.Message) []ChatMessage {
	out := make([]ChatMessage, 0, len(msgs))
	calls := map[string]*ChatToolCall{}
	for _, m := range msgs {
		switch m.Role {
		case ports.RoleUser, ports.RoleAssistant:
			cm := ChatMessage{Role: string(m.Role)}
			if !m.At.IsZero() {
				cm.At = m.At.Format(time.RFC3339)
			}
			var text strings.Builder
			for _, p := range m.Parts {
				switch p := p.(type) {
				case ports.TextPart:
					text.WriteString(p.Text)
				case ports.ToolCallPart:
					cm.ToolCalls = append(cm.ToolCalls, ChatToolCall{ID: p.ID, Name: p.Name, Args: p.Args})
				}
			}
			cm.Text = text.String()
			out = append(out, cm)
			last := &out[len(out)-1]
			for i := range last.ToolCalls {
				calls[last.ToolCalls[i].ID] = &last.ToolCalls[i]
			}
		case ports.RoleTool:
			for _, p := range m.Parts {
				if r, ok := p.(ports.ToolResultPart); ok {
					if call := calls[r.CallID]; call != nil {
						call.Status = resultStatus(r)
						if code, failed := ToolErrorCode(command.Status(call.Status)); failed {
							call.Error = &ErrorPayload{Code: code}
						} else {
							call.Result = r.Content
						}
					}
				}
			}
		}
	}
	return out
}

// resultStatus recovers the status of a stored result: a failed call's
// content starts with its status (command.Result.Text).
func resultStatus(r ports.ToolResultPart) string {
	if !r.IsError {
		return string(command.StatusSuccess)
	}
	for _, s := range []command.Status{
		command.StatusRejected, command.StatusForbidden, command.StatusInvalidArgs, command.StatusTimeout,
		command.StatusCancelled, command.StatusUnknownTool, command.StatusFailed,
	} {
		if strings.HasPrefix(r.Content, string(s)) {
			return string(s)
		}
	}
	return string(command.StatusFailed)
}
