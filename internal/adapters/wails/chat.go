package wails

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/conversation"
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
	// sub-agent, ADR 0060); empty for the assistant's own calls.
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
	// Failure is the error an assistant turn ended on (ADR 0089): its code,
	// never human text; nil for a turn that did not fail.
	Failure *ErrorPayload `json:"failure,omitempty"`
	// Index is the position, in the stored history, of the message that
	// opened the turn: what Edit names a user's message by (ADR 0090).
	Index int `json:"index"`
	// Forkable: the turn is a final answer of the model, which "Fork from
	// here" copies the conversation up to (ADR 0091).
	Forkable bool `json:"forkable,omitempty"`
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
	// origins tells the artifacts whose reading contaminates, and external
	// the attachments registered from one (ADR 0088).
	origins  ports.ArtifactOrigins
	external externalAttachments
}

// SubAgents are the sub-agents working in the background
// (subagent.Handler): the user cancels one by its delegate call.
type SubAgents interface {
	Cancel(conversation ports.ConversationID, callID string) bool
}

// WithSubAgents lets CancelSubAgent reach the running sub-agents; without
// it, CancelSubAgent cancels nothing.
func WithSubAgents(subAgents SubAgents) ChatOption {
	return func(service *ChatService) { service.subAgents = subAgents }
}

// ChatOption completes a ChatService.
type ChatOption func(*ChatService)

// WithFilePicker gives PickFiles its native dialog, and emit the events of
// the interface (PickingEvent); without it, PickFiles fails.
func WithFilePicker(picker FilePicker, emit func(name string, data any)) ChatOption {
	return func(service *ChatService) { service.picker, service.emit = picker, emit }
}

// WithTextExtractor reads the text of the PDFs the user attaches: their
// chip says when the text is over the text budget, or when there is none.
func WithTextExtractor(extractor ports.TextExtractor) ChatOption {
	return func(service *ChatService) { service.extractor = extractor }
}

// NewChatService creates the service; attachments registers the attached
// files (nil: attaching fails), never from the protected zones
// (appdirs.Dirs.Protected); settings gives the budget currency and the
// attachment limits (nil: USD, the default limits).
func NewChatService(sessions *session.Manager, store ports.ConversationStore, attachments Registrar, protected []string, settings func() ports.Settings, options ...ChatOption) *ChatService {
	service := &ChatService{sessions: sessions, store: store, attachments: attachments, protected: protected, settings: settings}
	for _, option := range options {
		option(service)
	}
	return service
}

func (service *ChatService) currency() string {
	if service.settings != nil {
		if budget := service.settings().Budget; budget != nil && budget.Currency != "" {
			return budget.Currency
		}
	}
	return DefaultCurrency
}

// Open returns a conversation with its messages; each attachment says
// whether its bytes are still stored.
func (service *ChatService) Open(ctx context.Context, id string) (ChatState, error) {
	conversation, err := service.store.Load(ctx, ports.ConversationID(id))
	if err != nil {
		return ChatState{}, fail(withID(err, id))
	}
	messages := Transcript(conversation.Messages)
	service.markAvailable(ctx, messages)
	return ChatState{
		ID: id, Title: conversation.Title, Tainted: conversation.Contaminated, Running: service.sessions.Running(conversation.ID),
		Provider: conversation.Provider, Model: conversation.Model, Messages: messages, Currency: service.currency(),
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
// called. An attachment registered from an artifact whose reading
// contaminates marks the conversation contaminated (ADR 0088). The answer
// streams through agent:event. It returns as soon as the request has
// started.
func (service *ChatService) Send(ctx context.Context, id, text, skill string, attachments []AttachmentRef) error {
	references := make([]ports.AttachmentRef, len(attachments))
	for i, reference := range attachments {
		choice, ok := overflowChoices[reference.Overflow]
		if !ok {
			return fail(errcode.New(errcode.CommandInvalidArguments))
		}
		references[i] = ports.AttachmentRef{
			ID: reference.ID, Name: reference.Name, Overflow: choice, External: service.external.marked(reference.ID),
		}
	}
	if _, err := service.sessions.StartWithSkill(ctx, ports.ConversationID(id), text, skill, references...); err != nil {
		return fail(withID(err, id))
	}
	return nil
}

// Resume resumes the failed turn of the conversation (ADR 0089): Retry, or
// Continue after the turn limit. The steps already done are kept and the
// answer streams again through agent:event. A conversation without a failed
// last turn is agent.not_resumable, one already running agent.busy. It
// returns as soon as the request has started.
func (service *ChatService) Resume(ctx context.Context, id string) error {
	if _, err := service.sessions.Resume(ctx, ports.ConversationID(id)); err != nil {
		return fail(withID(err, id))
	}
	return nil
}

// Edit sends again the user's message at index, the position Open gives it
// (ChatMessage.Index), with a new text (ADR 0090): everything after it is
// removed and the answer streams again through agent:event; its attachments
// stay. Tools that ran after it are not undone. A position that names no
// message the user wrote, or a blank text with no attachment, is
// command.invalid_arguments; a conversation already running agent.busy. It
// returns as soon as the request has started.
func (service *ChatService) Edit(ctx context.Context, id string, index int, text string) error {
	if _, err := service.sessions.Edit(ctx, ports.ConversationID(id), index, text); err != nil {
		return fail(withID(err, id))
	}
	return nil
}

// Cancel stops the running request of the conversation, immediately.
func (service *ChatService) Cancel(id string) bool {
	return service.sessions.Cancel(ports.ConversationID(id))
}

// CancelSubAgent cancels the sub-agent the delegate call callID started in
// the conversation, alone: the request and the other sub-agents go on. It
// returns false when no such sub-agent is working (already ended).
func (service *ChatService) CancelSubAgent(conversation, callID string) bool {
	if service.subAgents == nil {
		return false
	}
	return service.subAgents.Cancel(ports.ConversationID(conversation), callID)
}

// Transcript turns the history into turns: tool results are attached to
// their calls, tool messages are not shown on their own.
func Transcript(messages []ports.Message) []ChatMessage {
	out := make([]ChatMessage, 0, len(messages))
	calls := map[string]*ChatToolCall{}
	for index, stored := range messages {
		switch stored.Role {
		case ports.RoleAssistant:
			// The model calls of one answer form one turn.
			if count := len(out); count > 0 && out[count-1].Role == string(ports.RoleAssistant) {
				appendAssistant(&out[count-1], stored, calls)
				continue
			}
			fallthrough
		case ports.RoleUser:
			message := ChatMessage{Role: string(stored.Role), Index: index}
			if !stored.At.IsZero() {
				message.At = stored.At.Format(time.RFC3339)
			}
			var text strings.Builder
			for _, part := range stored.Parts {
				switch typed := part.(type) {
				case ports.TextPart:
					text.WriteString(typed.Text)
				case ports.ToolCallPart:
					message.ToolCalls = append(message.ToolCalls, ChatToolCall{ID: typed.ID, Name: typed.Name, Args: typed.Args})
				case ports.AttachmentPart:
					message.Attachments = append(message.Attachments, attachmentInfo(typed))
				case ports.TurnFailurePart:
					message.Failure = failurePayload(typed)
				}
			}
			message.Text = text.String()
			if usage := stored.Usage; usage != nil {
				message.Usage = []CallUsage{callUsage(usage)}
			}
			out = append(out, message)
			last := &out[len(out)-1]
			for i := range last.ToolCalls {
				calls[last.ToolCalls[i].ID] = &last.ToolCalls[i]
			}
		case ports.RoleTool:
			appendToolUsage(out, stored)
			for _, part := range stored.Parts {
				if result, ok := part.(ports.ToolResultPart); ok {
					if call := calls[result.CallID]; call != nil {
						call.Status = resultStatus(result)
						if code, failed := ToolErrorCode(command.Status(call.Status)); failed {
							call.Error = &ErrorPayload{Code: code}
						} else {
							call.Result = result.Content
							call.Data = result.Data
						}
					}
				}
			}
		}
	}
	for i := range out {
		_, out[i].Forkable = conversation.ForkEnd(messages, out[i].Index)
	}
	return out
}

// resultStatus recovers the status of a stored result: a failed call's
// content starts with its status (command.Result.Text).
func resultStatus(result ports.ToolResultPart) string {
	if !result.IsError {
		return string(command.StatusSuccess)
	}
	for _, status := range []command.Status{
		command.StatusRejected, command.StatusForbidden, command.StatusInvalidArgs, command.StatusTimeout,
		command.StatusCancelled, command.StatusUnknownTool, command.StatusFailed,
	} {
		if strings.HasPrefix(result.Content, string(status)) {
			return string(status)
		}
	}
	return string(command.StatusFailed)
}

func callUsage(usage *ports.MessageUsage) CallUsage {
	return CallUsage{
		InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, Cost: usage.Cost, Priced: usage.Priced, Local: usage.Local,
		SkillTokens: usage.SkillTokens, Provider: usage.Provider, Model: usage.Model,
	}
}

// appendToolUsage adds the model calls the tools of a message made (a
// sub-agent's) to the answer being built, tagged with their tool call.
func appendToolUsage(out []ChatMessage, message ports.Message) {
	count := len(out)
	if count == 0 || out[count-1].Role != string(ports.RoleAssistant) {
		return
	}
	for _, part := range message.Parts {
		result, ok := part.(ports.ToolResultPart)
		if !ok {
			continue
		}
		for _, usage := range result.Usage {
			usage := callUsage(&usage)
			usage.CallID = result.CallID
			out[count-1].Usage = append(out[count-1].Usage, usage)
		}
	}
}

// failurePayload is the error of a failure marker, for the interface.
func failurePayload(part ports.TurnFailurePart) *ErrorPayload {
	return &ErrorPayload{Code: errcode.Code(part.Code), Params: part.Params}
}

// appendAssistant adds a following model call to an assistant turn.
func appendAssistant(turn *ChatMessage, message ports.Message, calls map[string]*ChatToolCall) {
	var text strings.Builder
	for _, part := range message.Parts {
		switch typed := part.(type) {
		case ports.TextPart:
			text.WriteString(typed.Text)
		case ports.ToolCallPart:
			turn.ToolCalls = append(turn.ToolCalls, ChatToolCall{ID: typed.ID, Name: typed.Name, Args: typed.Args})
		case ports.TurnFailurePart:
			turn.Failure = failurePayload(typed)
		}
	}
	if value := text.String(); value != "" {
		if turn.Text != "" {
			turn.Text += "\n\n"
		}
		turn.Text += value
	}
	for i := range turn.ToolCalls {
		calls[turn.ToolCalls[i].ID] = &turn.ToolCalls[i]
	}
	if usage := message.Usage; usage != nil {
		turn.Usage = append(turn.Usage, callUsage(usage))
	}
}
