package agent_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

type recorder struct {
	mu     sync.Mutex
	events []agent.Event
}

func (r *recorder) sink(conv ports.ConversationID, e agent.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if conv != "c" {
		panic(fmt.Sprintf("conversation inattendue %q", conv))
	}
	r.events = append(r.events, e)
}

func (r *recorder) kinds() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.events))
	for _, e := range r.events {
		switch e := e.(type) {
		case agent.TextDelta:
			out = append(out, "text:"+e.Text)
		case agent.ToolCallStarted:
			out = append(out, "call:"+e.Call.Name)
		case agent.ApprovalRequested:
			out = append(out, "approval:"+e.Request.Tool)
		case agent.ApprovalExplained:
			out = append(out, "explained:"+e.Summary)
		case agent.ApprovalResolved:
			out = append(out, "resolved:"+string(e.Verdict))
		case agent.ToolCallFinished:
			out = append(out, "finished:"+e.Name+":"+string(e.Status))
		case agent.Contaminated:
			out = append(out, "contaminated")
		case agent.Finished:
			if e.Err != nil {
				out = append(out, "done:error")
			} else {
				out = append(out, fmt.Sprintf("done:%d", e.Usage.OutputTokens))
			}
		}
	}
	return out
}

// streamEnv wires the Hub between the core and a scripted Approver.
func streamEnv(t *testing.T, rules []string, handlers ...*commandtest.Handler) (*registry.Registry, *agent.Hub, *recorder, *commandtest.Approver) {
	t.Helper()
	rec := &recorder{}
	hub := agent.NewHub(rec.sink)
	approver := &commandtest.Approver{}
	p, err := policy.New(commandtest.Rules(rules...))
	if err != nil {
		t.Fatal(err)
	}
	core, err := command.NewCore(command.Deps{Policy: p, Approver: hub.Approver(approver), Journal: &commandtest.Journal{}})
	if err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			t.Fatal(err)
		}
		if err := reg.Register(cmd); err != nil {
			t.Fatal(err)
		}
	}
	return reg, hub, rec, approver
}

func TestEventsAreEmittedInOrder(t *testing.T) {
	reg, hub, rec, _ := streamEnv(t, []string{"files.read", "auto", "files.delete", "confirm"},
		handler("email.read", command.ReadOnly, command.Untrusted, "mail"),
		handler("files.delete", command.SideEffect, command.Trusted, "deleted"))
	llm := llmtest.New(
		llmtest.Calls("Je ", llmtest.Call("1", "email.read", `{}`), llmtest.Call("2", "files.delete", `{}`)),
		llmtest.Text("C'est ", "fait."),
	)
	a, _ := agent.New(llm, reg, agent.Config{}, agent.WithHub(hub))
	if err := a.Send(context.Background(), &ports.Conversation{ID: "c"}, "go"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"text:Je ",
		"call:email.read", "approval:email.read", "resolved:approved", "finished:email.read:success",
		"contaminated",
		"call:files.delete", "approval:files.delete", "resolved:approved", "finished:files.delete:success",
		"text:C'est ", "text:fait.",
		"done:10",
	}
	if got := rec.kinds(); !slices.Equal(got, want) {
		t.Errorf("events:\n%v\nwant:\n%v", got, want)
	}
}

func TestRejectedApprovalAndFailureEvents(t *testing.T) {
	reg, hub, rec, approver := streamEnv(t, []string{"files.delete", "confirm"},
		handler("files.delete", command.SideEffect, command.Trusted, "deleted"))
	approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{}, errors.New("window closed")
	}
	boom := errors.New("network")
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("1", "files.delete", `{}`)), llmtest.Fail(boom, true))
	a, _ := agent.New(llm, reg, agent.Config{}, agent.WithHub(hub))
	if err := a.Send(context.Background(), &ports.Conversation{ID: "c"}, "go"); !errors.Is(err, boom) {
		t.Fatalf("erreur = %v", err)
	}
	want := []string{"call:files.delete", "approval:files.delete", "resolved:rejected", "finished:files.delete:rejected", "done:error"}
	if got := rec.kinds(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestNilHubEmitsNothing(t *testing.T) {
	a, _ := agent.New(llmtest.New(llmtest.Text("ok")), nil, agent.Config{}, agent.WithHub(nil))
	if err := a.Send(context.Background(), &ports.Conversation{}, "?"); err != nil {
		t.Fatal(err)
	}
}
