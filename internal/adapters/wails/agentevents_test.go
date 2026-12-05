package wails_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestNewAgentEvent(t *testing.T) {
	cases := []struct {
		event agent.Event
		want  string
	}{
		{agent.TextDelta{Text: "Bon"}, `{"conversation":"c","kind":"text","text":"Bon"}`},
		{agent.ToolCallStarted{Call: ports.ToolCall{ID: "1", Name: "files.read", Args: json.RawMessage(`{"path":"a"}`)}},
			`{"conversation":"c","kind":"tool_call_started","toolCall":{"id":"1","name":"files.read","args":{"path":"a"}}}`},
		// A call to a tool Kleia knows reads as an action, on its object (F1-8).
		{agent.ToolCallStarted{Call: ports.ToolCall{ID: "1", Name: "files.read", Args: json.RawMessage(`{"path":"a"}`)}, Known: true, Object: "a"},
			`{"conversation":"c","kind":"tool_call_started","toolCall":{"id":"1","name":"files.read","args":{"path":"a"},"known":true,"object":"a"}}`},
		{agent.ApprovalRequested{Request: ports.ApprovalRequest{
			ID: "a1", Tool: "email.send", Reason: ports.ReasonContaminated, Scopes: []ports.Scope{ports.ScopeOnce},
			Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}, {Kind: ports.CallerSubagent, ID: "researcher"}},
		}}, `{"conversation":"c","kind":"approval_requested","approval":{"id":"a1","tool":"email.send","chain":["agent:agent","subagent:researcher"],"reason":"contaminated","scopes":["once"]}}`},
		// Details reach the window; absent above, they are omitted.
		{agent.ApprovalRequested{Request: ports.ApprovalRequest{
			ID: "a2", Tool: "email.send", View: "email", Details: map[string]string{"from": "alice@work.test"},
		}}, `{"conversation":"c","kind":"approval_requested","approval":{"id":"a2","tool":"email.send","view":"email","details":{"from":"alice@work.test"}}}`},
		// An escalated call carries Kleia's reasons as codes (ADR 0088).
		{agent.ApprovalRequested{Request: ports.ApprovalRequest{
			ID: "a4", Tool: "artifact.create", Scopes: []ports.Scope{ports.ScopeOnce}, Details: map[string]string{"script": "onclick"},
			Escalations: []string{"artifact.page_has_script", "artifact.conversation_contaminated"},
		}}, `{"conversation":"c","kind":"approval_requested","approval":{"id":"a4","tool":"artifact.create","scopes":["once"],"details":{"script":"onclick"},"escalations":["artifact.page_has_script","artifact.conversation_contaminated"]}}`},
		// A sub-agent's request carries its delegate call (E37-3).
		{agent.ApprovalRequested{Request: ports.ApprovalRequest{
			ID: "a3", Tool: "notes.create", CallID: "d1",
			Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}, {Kind: ports.CallerSubagent, ID: "minutes"}},
		}}, `{"conversation":"c","kind":"approval_requested","approval":{"id":"a3","tool":"notes.create","chain":["agent:agent","subagent:minutes"],"callId":"d1"}}`},
		{agent.SubAgentEnded{CallID: "d1", Name: "minutes", Status: command.StatusSuccess, Result: "Approved.", Untrusted: true,
			Usage: []ports.MessageUsage{{Provider: "openai", Model: "gpt", InputTokens: 3, OutputTokens: 4, Cost: 0.5, Priced: true}}},
			`{"conversation":"c","kind":"subagent_ended","subAgent":{"callId":"d1","name":"minutes","status":"success","result":"Approved.","untrusted":true,"usage":[{"inputTokens":3,"outputTokens":4,"cost":0.5,"priced":true,"local":false,"skillTokens":0,"provider":"openai","model":"gpt","callId":"d1"}]}}`},
		{agent.SubAgentEnded{CallID: "d2", Name: "research", Status: command.StatusCancelled, Code: errcode.SubagentStoppedAnswerEnded},
			`{"conversation":"c","kind":"subagent_ended","subAgent":{"callId":"d2","name":"research","status":"cancelled","untrusted":false,"error":{"code":"subagent.stopped_answer_ended"}}}`},
		// A step names the tool, then nothing once the call returned (E37-4).
		{agent.SubAgentStep{CallID: "d1", Name: "minutes", Tool: "notes.read"},
			`{"conversation":"c","kind":"subagent_step","step":{"callId":"d1","name":"minutes","tool":"notes.read"}}`},
		{agent.SubAgentStep{CallID: "d1", Name: "minutes"},
			`{"conversation":"c","kind":"subagent_step","step":{"callId":"d1","name":"minutes"}}`},
		// The next message the light model suggests (F15-4).
		{agent.Suggested{Text: "And for Porto?"}, `{"conversation":"c","kind":"suggestion","text":"And for Porto?"}`},
		{agent.ApprovalRequested{Request: ports.ApprovalRequest{ID: "a2", Tool: "demo.run"}, Explaining: true}, `{"conversation":"c","kind":"approval_requested","approval":{"id":"a2","tool":"demo.run","explaining":true}}`},
		{agent.ApprovalExplained{ID: "a1", Summary: "Lists the files."}, `{"conversation":"c","kind":"approval_explained","approval":{"id":"a1","summary":"Lists the files."}}`},
		{agent.ApprovalResolved{ID: "a1", Verdict: ports.VerdictRejected}, `{"conversation":"c","kind":"approval_resolved","approval":{"id":"a1","verdict":"rejected"}}`},
		{agent.ToolCallFinished{CallID: "1", Name: "files.read", Status: command.StatusSuccess, Decision: ports.DecisionAuto, Duration: 1500 * time.Millisecond, Result: "content"},
			`{"conversation":"c","kind":"tool_call_finished","toolCall":{"id":"1","name":"files.read","status":"success","decision":"auto","durationMs":1500,"result":"content"}}`},
		{agent.ToolCallFinished{CallID: "1", Name: "files.read", Status: command.StatusSuccess, Result: "content", Data: json.RawMessage(`{"content":"<b>x</b>"}`)},
			`{"conversation":"c","kind":"tool_call_finished","toolCall":{"id":"1","name":"files.read","status":"success","result":"content","data":{"content":"\u003cb\u003ex\u003c/b\u003e"}}}`},
		{agent.ToolCallFinished{CallID: "2", Name: "files.read", Status: command.StatusFailed, Decision: ports.DecisionAuto, Result: "failed : disque plein"},
			`{"conversation":"c","kind":"tool_call_finished","toolCall":{"id":"2","name":"files.read","status":"failed","decision":"auto","error":{"code":"tool.failed"}}}`},
		{agent.ToolCallFinished{CallID: "3", Name: "websearch.search", Status: command.StatusSuccess, Decision: ports.DecisionAuto, Result: "No results.", Data: json.RawMessage(`{"results":[]}`)},
			`{"conversation":"c","kind":"tool_call_finished","toolCall":{"id":"3","name":"websearch.search","status":"success","decision":"auto","result":"No results.","data":{"results":[]}}}`},
		// A coded failure reaches the interface with its code.
		{agent.ToolCallFinished{CallID: "4", Name: "files.read", Status: command.StatusFailed, Error: errcode.New(errcode.FilesNotFound, "path", "a.txt")},
			`{"conversation":"c","kind":"tool_call_finished","toolCall":{"id":"4","name":"files.read","status":"failed","error":{"code":"files.not_found","params":{"path":"a.txt"}}}}`},
		{agent.Contaminated{}, `{"conversation":"c","kind":"contaminated"}`},
		{agent.Notice{Code: errcode.AgentToolsUnavailable, Params: map[string]string{"model": "qwen3-8b"}},
			`{"conversation":"c","kind":"notice","notice":{"code":"agent.tools_unavailable","params":{"model":"qwen3-8b"}}}`},
		{agent.Notice{Code: errcode.AttachmentImagesOmitted, Params: map[string]string{"model": "qwen3-8b"}},
			`{"conversation":"c","kind":"notice","notice":{"code":"attachment.images_omitted","params":{"model":"qwen3-8b"}}}`},
		{agent.Finished{Usage: ports.Usage{InputTokens: 3, OutputTokens: 4}, Err: errors.New("network")},
			`{"conversation":"c","kind":"finished","usage":{"inputTokens":3,"outputTokens":4},"error":{"code":"internal"}}`},
		{agent.Finished{Err: &agent.TurnLimitError{Max: 20}},
			`{"conversation":"c","kind":"finished","usage":{"inputTokens":0,"outputTokens":0},"error":{"code":"agent.turn_limit","params":{"max":"20"}}}`},
	}
	for _, testCase := range cases {
		encoded, err := json.Marshal(wails.NewAgentEvent("c", testCase.event))
		if err != nil {
			t.Fatal(err)
		}
		if string(encoded) != testCase.want {
			t.Errorf("%T :\n%s\nattendu :\n%s", testCase.event, encoded, testCase.want)
		}
	}
}
