package wails

import (
	"encoding/json"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// AgentEventName is the name of the Wails event that carries the stream of
// the agent loop to the frontend.
const AgentEventName = "agent:event"

func init() {
	// Registered so that the bindings generator produces the TypeScript type.
	application.RegisterEvent[AgentEvent](AgentEventName)
}

// AgentEvent is the serialized form of a loop event.
type AgentEvent struct {
	Conversation string         `json:"conversation"`
	Kind         string         `json:"kind"` // text, tool_call_started, approval_requested, approval_resolved, tool_call_finished, contaminated, tools_unavailable, notice, finished
	Text         string         `json:"text,omitempty"`
	ToolCall     *ToolCallEvent `json:"toolCall,omitempty"`
	Approval     *ApprovalEvent `json:"approval,omitempty"`
	Usage        *UsageEvent    `json:"usage,omitempty"`
	Error        *ErrorPayload  `json:"error,omitempty"`
	// Notice is the code and parameters of a notice (kind notice): the
	// frontend maps the code to the locale key errors.<code>.
	Notice *ErrorPayload `json:"notice,omitempty"`
}

// ToolCallEvent describes a tool call.
type ToolCallEvent struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Args       json.RawMessage `json:"args,omitempty"`
	Status     string          `json:"status,omitempty"`
	Decision   string          `json:"decision,omitempty"`
	Untrusted  bool            `json:"untrusted,omitempty"`
	DurationMs int64           `json:"durationMs,omitempty"`
	Result     string          `json:"result,omitempty"`
	// Error is the code of a failed call (status other than success or a
	// refusal), never the handler's text.
	Error *ErrorPayload `json:"error,omitempty"`
	// Data is the structured data of a successful result for its view
	// (ADR 0011).
	Data json.RawMessage `json:"data,omitempty"`
	// Progress is how far a running call is, from 0 to 100
	// (tool_call_progress).
	Progress *int `json:"progress,omitempty"`
}

// ApprovalEvent describes an approval request or its answer.
type ApprovalEvent struct {
	ID      string          `json:"id"`
	Tool    string          `json:"tool,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
	View    string          `json:"view,omitempty"`
	Chain   []string        `json:"chain,omitempty"`
	Reason  string          `json:"reason,omitempty"`
	Scopes  []string        `json:"scopes,omitempty"`
	Verdict string          `json:"verdict,omitempty"`
	// Contaminated: the conversation holds untrusted content, whatever the
	// reason; approving for the session asks for a second confirmation
	// (ADR 0048).
	Contaminated bool `json:"contaminated,omitempty"`
	// Schema is the tool's InputSchema, for the generated form of a tool
	// without a dedicated view.
	Schema json.RawMessage `json:"schema,omitempty"`
	// Details are what the tool resolved for the user to see (the sender
	// address of an email draft).
	Details map[string]string `json:"details,omitempty"`
}

// UsageEvent is the token consumption of a message.
type UsageEvent struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

// NewAgentEvent converts a loop event.
func NewAgentEvent(conv ports.ConversationID, e agent.Event) AgentEvent {
	out := AgentEvent{Conversation: string(conv)}
	switch e := e.(type) {
	case agent.TextDelta:
		out.Kind, out.Text = "text", e.Text
	case agent.ToolCallStarted:
		out.Kind = "tool_call_started"
		out.ToolCall = &ToolCallEvent{ID: e.Call.ID, Name: e.Call.Name, Args: e.Call.Args}
	case agent.ApprovalRequested:
		out.Kind = "approval_requested"
		a := approvalEvent(e.Request)
		out.Approval = &a
	case agent.ApprovalResolved:
		out.Kind = "approval_resolved"
		out.Approval = &ApprovalEvent{ID: string(e.ID), Verdict: string(e.Verdict)}
	case agent.ToolCallFinished:
		out.Kind = "tool_call_finished"
		out.ToolCall = &ToolCallEvent{
			ID: e.CallID, Name: e.Name, Status: string(e.Status), Decision: string(e.Decision),
			Untrusted: e.Untrusted, DurationMs: e.Duration.Milliseconds(),
		}
		if code, failed := ToolErrorCode(e.Status); failed {
			out.ToolCall.Error = &ErrorPayload{Code: code}
			if e.Error != nil {
				out.ToolCall.Error = payload(e.Error)
			}
		} else {
			out.ToolCall.Result = e.Result
			out.ToolCall.Data = e.Data
		}
	case agent.ToolCallProgress:
		percent := e.Percent
		out.Kind = "tool_call_progress"
		out.ToolCall = &ToolCallEvent{ID: e.CallID, Progress: &percent}
	case agent.Contaminated:
		out.Kind = "contaminated"
	case agent.ToolsUnavailable:
		out.Kind = "tools_unavailable"
	case agent.Notice:
		out.Kind = "notice"
		out.Notice = &ErrorPayload{Code: e.Code, Params: e.Params}
	case agent.Finished:
		out.Kind = "finished"
		out.Usage = &UsageEvent{InputTokens: e.Usage.InputTokens, OutputTokens: e.Usage.OutputTokens}
		out.Error = payload(e.Err)
	}
	return out
}

// AgentSink returns the Sink that emits the loop stream to the frontend.
func (d *Desktop) AgentSink() agent.Sink {
	return func(conv ports.ConversationID, e agent.Event) {
		d.app.Event.Emit(AgentEventName, NewAgentEvent(conv, e))
	}
}

// ToolErrorCode gives the error code of a failed tool call. A success or a
// refusal (rejected, forbidden) is not an error.
func ToolErrorCode(s command.Status) (errcode.Code, bool) {
	switch s {
	case command.StatusSuccess, command.StatusRejected, command.StatusForbidden:
		return "", false
	case command.StatusInvalidArgs:
		return errcode.CommandInvalidArguments, true
	case command.StatusTimeout:
		return errcode.ToolTimeout, true
	case command.StatusCancelled:
		return errcode.Cancelled, true
	case command.StatusUnknownTool:
		return errcode.ToolUnknown, true
	default:
		return errcode.ToolFailed, true
	}
}

// approvalEvent describes a validation request for the interface: codes and
// data only; the frontend builds the sentences.
func approvalEvent(r ports.ApprovalRequest) ApprovalEvent {
	a := ApprovalEvent{ID: string(r.ID), Tool: r.Tool, Args: r.Args, View: string(r.View), Reason: string(r.Reason), Contaminated: r.Contaminated, Schema: r.Schema, Details: r.Details}
	for _, c := range r.Chain {
		a.Chain = append(a.Chain, string(c.Kind)+":"+c.ID)
	}
	for _, s := range r.Scopes {
		a.Scopes = append(a.Scopes, string(s))
	}
	return a
}
