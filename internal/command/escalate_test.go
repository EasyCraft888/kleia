package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// escalatedReasons are the reasons of the escalating tool, as codes.
var escalatedReasons = []string{"page.has_script", "page.contaminated"}

// escalating is a tool that asks for its calls holding "script" to be
// confirmed one by one (ADR 0088), naming it in the details; fail (on the
// arguments failOn only, when set) and panics replace its answer.
type escalating struct {
	*commandtest.Handler
	fail   error
	failOn string
	panics bool
	// reasons replace escalatedReasons when set.
	reasons []string
}

func (h escalating) Escalate(_ context.Context, args json.RawMessage) (command.Escalation, error) {
	if h.panics {
		panic("boom")
	}
	if h.fail != nil && (h.failOn == "" || h.failOn == string(args)) {
		return command.Escalation{}, h.fail
	}
	if !strings.Contains(string(args), "script") {
		return command.Escalation{}, nil
	}
	reasons := escalatedReasons
	if h.reasons != nil {
		reasons = h.reasons
	}
	return command.Escalation{Reasons: reasons, Details: map[string]string{"script": "onclick"}}, nil
}

const (
	scripted = `{"path":"script"}`
	plain    = `{"path":"text"}`
)

// escalatingTool registers the escalating tool page.write in r.
func (r *requestEnv) escalatingTool(t *testing.T, tool escalating) (*command.Command, escalating) {
	t.Helper()
	tool.Handler = r.handler("page.write", command.SideEffect, command.Trusted)
	cmd := r.wrap(t, tool)
	r.tools["page.write"] = cmd
	return cmd, tool
}

// An escalated call asks "once" only, with its reasons and details, under
// whatever the user granted; a call that does not escalate keeps the
// ordinary path.
func TestEscalatedCallAsksWhateverTheGrants(t *testing.T) {
	approveSession := answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeSession})
	cases := []struct {
		name  string
		rule  string
		inv   command.Invocation
		grant func(t *testing.T, r *requestEnv, cmd *command.Command)
	}{
		{name: "an auto rule, contaminated", rule: "auto", inv: tainted("c")},
		{name: "an auto rule, clean", rule: "auto", inv: invIn("c")},
		{name: "a session grant", rule: "confirm", inv: invIn("c"), grant: func(t *testing.T, r *requestEnv, cmd *command.Command) {
			t.Helper()
			r.approver.Decide = approveSession
			execute(t, cmd, invIn("c"), plain)
		}},
		{name: "a once-permission", rule: "confirm", inv: invIn("c"), grant: func(t *testing.T, r *requestEnv, _ *command.Command) {
			t.Helper()
			r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce})
			if _, answer := r.ask(t, invIn("c"), `{"tool":"page.write","level":"auto","reason":"r"}`); answer.Status != command.RequestGranted {
				t.Fatalf("answer %+v", answer)
			}
		}},
		{name: "a dedicated grant of the conversation", rule: "auto", inv: tainted("c"), grant: func(_ *testing.T, r *requestEnv, _ *command.Command) {
			r.perms.SetGrants("c", ports.Grant{Tool: "page.write"})
		}},
		{name: "a dedicated grant of the user's defaults", rule: "auto", inv: tainted("c"), grant: func(_ *testing.T, r *requestEnv, _ *command.Command) {
			r.core.SetPolicy(r.core.Policy().WithGrants([]ports.Grant{{Tool: "page.write"}}))
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			r := newRequestEnv(t, true, "page.write", test.rule)
			cmd, tool := r.escalatingTool(t, escalating{})
			if test.grant != nil {
				test.grant(t, r, cmd)
			}
			before, runs := len(r.approver.Requests()), len(tool.Calls())
			r.approver.Decide = approveSession
			res := execute(t, cmd, test.inv, scripted)
			if res.Status != command.StatusSuccess || res.Decision != ports.DecisionApproved || len(tool.Calls()) != runs+1 {
				t.Fatalf("result %+v, %d runs", res, len(tool.Calls()))
			}
			requests := r.approver.Requests()
			if len(requests) != before+1 {
				t.Fatalf("%d requests, want %d", len(requests), before+1)
			}
			request := requests[before]
			if !slices.Equal(request.Scopes, []ports.Scope{ports.ScopeOnce}) || !slices.Equal(request.Escalations, escalatedReasons) ||
				request.Details["script"] != "onclick" {
				t.Fatalf("request %+v", request)
			}
			if entry := r.lastEntry(t); !slices.Equal(entry.Escalations, escalatedReasons) || entry.Grant != nil {
				t.Errorf("journal %+v", entry)
			}
			// Answered "for this session", it saved no grant: the next one asks.
			execute(t, cmd, test.inv, scripted)
			if n := len(r.approver.Requests()); n != before+2 {
				t.Errorf("%d requests: the escalated answer was kept as a grant", n)
			}
		})
	}
}

func TestEscalatedCallSavesNoGrantEvenContaminated(t *testing.T) {
	r := newRequestEnv(t, true, "page.write", "auto")
	cmd, _ := r.escalatingTool(t, escalating{})
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeDefaults, EvenContaminated: true})
	execute(t, cmd, tainted("c"), scripted)
	execute(t, cmd, tainted("c"), scripted)
	if n := len(r.approver.Requests()); n != 2 || len(r.grants.Saved) != 0 {
		t.Fatalf("%d requests, saved %+v", n, r.grants.Saved)
	}
}

func TestEscalatedCallStaysForbidden(t *testing.T) {
	r := newRequestEnv(t, true, "page.write", "forbidden")
	cmd, tool := r.escalatingTool(t, escalating{})
	res := execute(t, cmd, tainted("c"), scripted)
	if res.Status != command.StatusForbidden || len(tool.Calls()) != 0 || len(r.approver.Requests()) != 0 {
		t.Fatalf("result %+v", res)
	}
}

func TestCallWithoutEscalationFollowsThePolicy(t *testing.T) {
	r := newRequestEnv(t, true, "page.write", "auto")
	cmd, _ := r.escalatingTool(t, escalating{})
	if res := execute(t, cmd, invIn("c"), plain); res.Decision != ports.DecisionAuto {
		t.Fatalf("clean: %+v", res)
	}
	r.perms.SetGrants("c", ports.Grant{Tool: "page.write"})
	if res := execute(t, cmd, tainted("c"), plain); res.Decision != ports.DecisionGranted {
		t.Fatalf("contaminated, granted: %+v", res)
	}
	if n := len(r.approver.Requests()); n != 0 {
		t.Fatalf("%d requests", n)
	}
	if entry := r.lastEntry(t); entry.Escalations != nil {
		t.Errorf("journal %+v", entry)
	}
}

func TestEscalatedCallRefusedDoesNotRun(t *testing.T) {
	r := newRequestEnv(t, true, "page.write", "auto")
	cmd, tool := r.escalatingTool(t, escalating{})
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictRejected})
	res := execute(t, cmd, tainted("c"), scripted)
	if res.Status != command.StatusRejected || len(tool.Calls()) != 0 {
		t.Fatalf("result %+v", res)
	}
	if entry := r.lastEntry(t); entry.Outcome != ports.OutcomeNotRun || !slices.Equal(entry.Escalations, escalatedReasons) {
		t.Errorf("journal %+v", entry)
	}
}

// The arguments the user edited are escalated again: an escalated edit
// saves no grant, an edit that no longer escalates simply runs.
func TestEscalationOfEditedArguments(t *testing.T) {
	t.Run("an edit that escalates saves no grant", func(t *testing.T) {
		r := newRequestEnv(t, true, "page.write", "auto")
		cmd, tool := r.escalatingTool(t, escalating{})
		r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true,
			EditedArgs: json.RawMessage(scripted)})
		res := execute(t, cmd, tainted("c"), plain)
		if res.Status != command.StatusSuccess || len(tool.Calls()) != 1 || string(tool.Calls()[0]) != scripted {
			t.Fatalf("result %+v", res)
		}
		if request := r.approver.Requests()[0]; len(request.Escalations) != 0 || len(request.Scopes) == 1 {
			t.Fatalf("request %+v", request)
		}
		if len(r.grants.Saved) != 0 {
			t.Fatalf("saved %+v", r.grants.Saved)
		}
		if own, _ := r.perms.ContaminatedGrants(context.Background(), "c"); len(own) != 0 {
			t.Fatalf("conversation grants %+v", own)
		}
		if entry := r.lastEntry(t); !slices.Equal(entry.Escalations, escalatedReasons) || entry.Grant != nil {
			t.Errorf("journal %+v", entry)
		}
	})
	t.Run("an edit that no longer escalates runs", func(t *testing.T) {
		r := newRequestEnv(t, true, "page.write", "auto")
		cmd, tool := r.escalatingTool(t, escalating{})
		r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce, EditedArgs: json.RawMessage(plain)})
		res := execute(t, cmd, tainted("c"), scripted)
		if res.Status != command.StatusSuccess || len(tool.Calls()) != 1 || string(tool.Calls()[0]) != plain {
			t.Fatalf("result %+v", res)
		}
		if entry := r.lastEntry(t); !slices.Equal(entry.Escalations, escalatedReasons) {
			t.Errorf("journal %+v", entry)
		}
	})
}

func TestEscalateFailures(t *testing.T) {
	coded := errcode.New(errcode.FilesNotFound, "path", "a")
	cases := []struct {
		name   string
		tool   escalating
		status command.Status
	}{
		{"an error refuses the arguments", escalating{fail: coded}, command.StatusInvalidArgs},
		{"a panic fails the call", escalating{panics: true}, command.StatusFailed},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			r := newRequestEnv(t, true, "page.write", "auto")
			cmd, tool := r.escalatingTool(t, test.tool)
			res := execute(t, cmd, tainted("c"), scripted)
			if res.Status != test.status || len(tool.Calls()) != 0 || len(r.approver.Requests()) != 0 {
				t.Fatalf("result %+v", res)
			}
			if test.status == command.StatusInvalidArgs && (res.Error == nil || res.Error.Code != errcode.FilesNotFound) {
				t.Errorf("error %+v", res.Error)
			}
		})
	}
	t.Run("on edited arguments", func(t *testing.T) {
		r := newRequestEnv(t, true, "page.write", "confirm")
		cmd, tool := r.escalatingTool(t, escalating{fail: errors.New("unreadable"), failOn: scripted})
		r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce, EditedArgs: json.RawMessage(scripted)})
		res := execute(t, cmd, invIn("c"), plain)
		if res.Status != command.StatusInvalidArgs || !strings.HasPrefix(res.Note, "arguments edited by the user") || len(tool.Calls()) != 0 {
			t.Fatalf("result %+v", res)
		}
	})
}

// The journal keeps the reasons as codes, never the details.
func TestEscalationJournalsCodesOnly(t *testing.T) {
	r := newRequestEnv(t, true, "page.write", "auto")
	cmd, _ := r.escalatingTool(t, escalating{reasons: []string{"page.has_script", "The page runs <script>!"}})
	execute(t, cmd, tainted("c"), scripted)
	if request := r.approver.Requests()[0]; !slices.Equal(request.Escalations, []string{"page.has_script", command.InvalidEscalation}) {
		t.Fatalf("request %+v", request)
	}
	entry := r.lastEntry(t)
	if !slices.Equal(entry.Escalations, []string{"page.has_script", command.InvalidEscalation}) {
		t.Fatalf("journal %+v", entry)
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "onclick") {
		t.Errorf("the journal keeps a detail: %s", raw)
	}
}
