package wails

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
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
	// Data is the structured data of a successful result for its view
	// (ADR 0011).
	Data json.RawMessage `json:"data,omitempty"`
}

// CallUsage is the usage and cost of one model call of an answer, computed
// at the time of the exchange.
type CallUsage struct {
	InputTokens  int     `json:"inputTokens"`
	OutputTokens int     `json:"outputTokens"`
	Cost         float64 `json:"cost"`
	// Priced: false for a remote model missing from the price grid.
	Priced bool `json:"priced"`
	Local  bool `json:"local"`
	// SkillTokens estimates the tokens of skills in the call (E18-9).
	SkillTokens int `json:"skillTokens"`
	// Provider and Model are the model called, empty for an answer saved
	// before they were stamped.
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	// CallID is the tool call that made the model call (a delegation's
	// sub-agent, ADR 0058); empty for the assistant's own calls.
	CallID string `json:"callId,omitempty"`
}

// ChatMessage is a turn of the conversation as the interface shows it. An
// assistant turn gathers the model calls of one answer (tool loop).
type ChatMessage struct {
	Role string `json:"role"` // user, assistant
	Text string `json:"text"`
	// At is an RFC 3339 date, empty if unknown.
	At        string         `json:"at,omitempty"`
	ToolCalls []ChatToolCall `json:"toolCalls,omitempty"`
	// Usage lists the model calls of an assistant turn; empty for messages
	// recorded before per-message usage.
	Usage []CallUsage `json:"usage,omitempty"`
	// Attachments of a user turn, in the order the user attached them.
	Attachments []AttachmentInfo `json:"attachments,omitempty"`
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
	// Currency of the costs (ISO 4217): the budget's, USD by default.
	Currency string `json:"currency"`
}

// ChatService sends messages to the agent and stops it, and registers the
// attachments of the messages.
type ChatService struct {
	sessions    *session.Manager
	store       ports.ConversationStore
	attachments Registrar
	protected   []string
	settings    func() ports.Settings
	picker      FilePicker
	emit        func(name string, data any)
	blobs       AttachmentBlobs
	opener      FileOpener
	copies      *AttachmentCopies
	saveDialog  SaveDialog
	// The files dropped on the chat, until the composer claims them (E17-5).
	drops    pendingDrops
	dropEmit func(name string, data any)
	// extractor reads the text of a PDF just attached (E17-10).
	extractor ports.TextExtractor
	// subAgents cancels a running sub-agent (E37-4).
	subAgents SubAgents
}

// SubAgents are the sub-agents working in the background
// (subagent.Handler): the user cancels one by its delegate call.
type SubAgents interface {
	Cancel(conv ports.ConversationID, callID string) bool
}

// WithSubAgents lets CancelSubAgent reach the running sub-agents; without
// it, CancelSubAgent cancels nothing.
func WithSubAgents(s SubAgents) ChatOption {
	return func(c *ChatService) { c.subAgents = s }
}

// ChatOption completes a ChatService.
type ChatOption func(*ChatService)

// WithFilePicker gives PickFiles its native dialog, and emit the events of
// the interface (PickingEvent); without it, PickFiles fails.
func WithFilePicker(picker FilePicker, emit func(name string, data any)) ChatOption {
	return func(s *ChatService) { s.picker, s.emit = picker, emit }
}

// WithTextExtractor reads the text of the PDFs the user attaches: their
// chip says when the text is over the text budget, or when there is none.
func WithTextExtractor(x ports.TextExtractor) ChatOption {
	return func(s *ChatService) { s.extractor = x }
}

// NewChatService creates the service; attachments registers the attached
// files (nil: attaching fails), never from the protected zones
// (appdirs.Dirs.Protected); settings gives the budget currency and the
// attachment limits (nil: USD, the default limits).
func NewChatService(sessions *session.Manager, store ports.ConversationStore, attachments Registrar, protected []string, settings func() ports.Settings, opts ...ChatOption) *ChatService {
	s := &ChatService{sessions: sessions, store: store, attachments: attachments, protected: protected, settings: settings}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *ChatService) currency() string {
	if s.settings != nil {
		if b := s.settings().Budget; b != nil && b.Currency != "" {
			return b.Currency
		}
	}
	return DefaultCurrency
}

// Open returns a conversation with its messages; each attachment says
// whether its bytes are still stored.
func (s *ChatService) Open(ctx context.Context, id string) (ChatState, error) {
	c, err := s.store.Load(ctx, ports.ConversationID(id))
	if err != nil {
		return ChatState{}, fail(withID(err, id))
	}
	msgs := Transcript(c.Messages)
	s.markAvailable(ctx, msgs)
	return ChatState{
		ID: id, Title: c.Title, Tainted: c.Contaminated, Running: s.sessions.Running(c.ID),
		Provider: c.Provider, Model: c.Model, Messages: msgs, Currency: s.currency(),
	}, nil
}

// AttachmentRef names an attachment of the message to send: the id of its
// bytes and the name of the file, as registered. The same bytes attached as
// two files are two refs with one id.
type AttachmentRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Overflow is the user's choice for a text over the text budget:
	// "truncate" (its head) or "summary" (its summary, made by Summarize);
	// empty: none.
	Overflow string `json:"overflow,omitempty"`
}

// overflowChoices are the values AttachmentRef.Overflow takes.
var overflowChoices = map[string]ports.OverflowChoice{
	"": "", "truncate": ports.OverflowTruncate, "summary": ports.OverflowSummarize,
}

// Send sends the user's message with the attachments registered
// (PickFiles, AttachDropped, AttachBytes), named by attachments in the order
// the user attached them; the text may be empty when there is at least one
// attachment. A text over the text budget needs its Overflow choice, or the
// send fails at once with attachment.over_budget; an unknown choice is
// command.invalid_arguments. skill, unless "", is a skill the user invoked
// from the composer (E18-8), loaded for this message before the model is
// called. The answer streams through agent:event. It returns as soon as the
// request has started.
func (s *ChatService) Send(ctx context.Context, id, text, skill string, attachments []AttachmentRef) error {
	refs := make([]ports.AttachmentRef, len(attachments))
	for i, a := range attachments {
		choice, ok := overflowChoices[a.Overflow]
		if !ok {
			return fail(errcode.New(errcode.CommandInvalidArguments))
		}
		refs[i] = ports.AttachmentRef{ID: a.ID, Name: a.Name, Overflow: choice}
	}
	if _, err := s.sessions.StartWithSkill(ctx, ports.ConversationID(id), text, skill, refs...); err != nil {
		return fail(withID(err, id))
	}
	return nil
}

// Cancel stops the running request of the conversation, immediately.
func (s *ChatService) Cancel(id string) bool {
	return s.sessions.Cancel(ports.ConversationID(id))
}

// CancelSubAgent cancels the sub-agent the delegate call callID started in
// the conversation, alone: the request and the other sub-agents go on. It
// returns false when no such sub-agent is working (already ended).
func (s *ChatService) CancelSubAgent(conversation, callID string) bool {
	if s.subAgents == nil {
		return false
	}
	return s.subAgents.Cancel(ports.ConversationID(conversation), callID)
}

// Transcript turns the history into turns: tool results are attached to
// their calls, tool messages are not shown on their own.
func Transcript(msgs []ports.Message) []ChatMessage {
	out := make([]ChatMessage, 0, len(msgs))
	calls := map[string]*ChatToolCall{}
	for _, m := range msgs {
		switch m.Role {
		case ports.RoleAssistant:
			// The model calls of one answer form one turn.
			if n := len(out); n > 0 && out[n-1].Role == string(ports.RoleAssistant) {
				appendAssistant(&out[n-1], m, calls)
				continue
			}
			fallthrough
		case ports.RoleUser:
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
				case ports.AttachmentPart:
					cm.Attachments = append(cm.Attachments, attachmentInfo(p))
				}
			}
			cm.Text = text.String()
			if u := m.Usage; u != nil {
				cm.Usage = []CallUsage{callUsage(u)}
			}
			out = append(out, cm)
			last := &out[len(out)-1]
			for i := range last.ToolCalls {
				calls[last.ToolCalls[i].ID] = &last.ToolCalls[i]
			}
		case ports.RoleTool:
			appendToolUsage(out, m)
			for _, p := range m.Parts {
				if r, ok := p.(ports.ToolResultPart); ok {
					if call := calls[r.CallID]; call != nil {
						call.Status = resultStatus(r)
						if code, failed := ToolErrorCode(command.Status(call.Status)); failed {
							call.Error = &ErrorPayload{Code: code}
						} else {
							call.Result = r.Content
							call.Data = r.Data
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

func callUsage(u *ports.MessageUsage) CallUsage {
	return CallUsage{
		InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, Cost: u.Cost, Priced: u.Priced, Local: u.Local,
		SkillTokens: u.SkillTokens, Provider: u.Provider, Model: u.Model,
	}
}

// appendToolUsage adds the model calls the tools of a message made (a
// sub-agent's) to the answer being built, tagged with their tool call.
func appendToolUsage(out []ChatMessage, m ports.Message) {
	n := len(out)
	if n == 0 || out[n-1].Role != string(ports.RoleAssistant) {
		return
	}
	for _, p := range m.Parts {
		r, ok := p.(ports.ToolResultPart)
		if !ok {
			continue
		}
		for _, u := range r.Usage {
			c := callUsage(&u)
			c.CallID = r.CallID
			out[n-1].Usage = append(out[n-1].Usage, c)
		}
	}
}

// appendAssistant adds a following model call to an assistant turn.
func appendAssistant(turn *ChatMessage, m ports.Message, calls map[string]*ChatToolCall) {
	var text strings.Builder
	for _, p := range m.Parts {
		switch p := p.(type) {
		case ports.TextPart:
			text.WriteString(p.Text)
		case ports.ToolCallPart:
			turn.ToolCalls = append(turn.ToolCalls, ChatToolCall{ID: p.ID, Name: p.Name, Args: p.Args})
		}
	}
	if t := text.String(); t != "" {
		if turn.Text != "" {
			turn.Text += "\n\n"
		}
		turn.Text += t
	}
	for i := range turn.ToolCalls {
		calls[turn.ToolCalls[i].ID] = &turn.ToolCalls[i]
	}
	if u := m.Usage; u != nil {
		turn.Usage = append(turn.Usage, callUsage(u))
	}
}
