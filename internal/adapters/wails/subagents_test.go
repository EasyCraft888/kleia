package wails_test

import (
	"context"
	"maps"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// cancels records the cancels it is asked, and accepts the call "d1".
type cancels struct{ asked []string }

func (c *cancels) Cancel(conv ports.ConversationID, callID string) bool {
	c.asked = append(c.asked, string(conv)+"/"+callID)
	return callID == "d1"
}

// The chat service cancels a sub-agent by its delegate call; without the
// sub-agents, it cancels nothing.
func TestCancelSubAgent(t *testing.T) {
	if wails.NewChatService(nil, nil, nil, nil, nil).CancelSubAgent("c", "d1") {
		t.Fatal("cancelled without sub-agents")
	}
	c := &cancels{}
	svc := wails.NewChatService(nil, nil, nil, nil, nil, wails.WithSubAgents(c))
	if !svc.CancelSubAgent("c", "d1") || svc.CancelSubAgent("c", "d2") {
		t.Fatal("cancel")
	}
	if len(c.asked) != 2 || c.asked[0] != "c/d1" || c.asked[1] != "c/d2" {
		t.Fatalf("asked %q", c.asked)
	}
}

// standardAgents is a catalog of two standard agents.
type standardAgents struct{}

func (standardAgents) Agents() []agentprofile.Profile {
	return []agentprofile.Profile{
		{Name: "research", Description: "Searches."},
		{Name: "review", Description: "Reviews."},
	}
}

// The Sub-agents section lists the standard agents, on until the user
// turns one off; only a switch off is kept, a switch outside the catalog
// stays as it is, an unknown agent is refused and the number at once is
// kept (E39-2).
func TestSetSubAgentEnabled(t *testing.T) {
	svc, store, _, applied := newSettings(t)
	if v := svc.Get(context.Background()).SubAgents; len(v.Agents) != 0 {
		t.Fatalf("no catalog: %+v", v)
	}
	svc = wails.WithStandardAgents(svc, standardAgents{})
	settings := store.Current()
	settings.SubAgents = ports.SubAgentSettings{MaxParallel: 5, Agents: map[string]bool{"translator": false}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSubAgentEnabled("review", false); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"review": false, "translator": false}
	if cur := store.Current().SubAgents; cur.MaxParallel != 5 || !maps.Equal(cur.Agents, want) || len(*applied) != 1 {
		t.Fatalf("saved %+v, applied %d", cur, len(*applied))
	}
	v := svc.Get(context.Background()).SubAgents
	if len(v.Agents) != 2 || v.Agents[0] != (wails.AgentView{Name: "research", Description: "Searches.", Standard: true, Enabled: true}) ||
		v.Agents[1].Name != "review" || v.Agents[1].Enabled {
		t.Fatalf("view %+v", v.Agents)
	}
	if err := svc.SetSubAgentEnabled("review", true); err != nil {
		t.Fatal(err)
	}
	if cur := store.Current().SubAgents; !maps.Equal(cur.Agents, map[string]bool{"translator": false}) {
		t.Fatalf("turned back on %+v", cur)
	}
	err := svc.SetSubAgentEnabled("translator", true)
	if c := wails.Classify(err); c == nil || c.Code != errcode.SubagentUnknownAgent || c.Params["agent"] != "translator" {
		t.Errorf("outside the catalog: %v", err)
	}
	if err := svc.SaveSubAgents(wails.SubAgentsView{MaxParallel: 2}); err != nil {
		t.Fatal(err)
	}
	if cur := store.Current().SubAgents; cur.MaxParallel != 2 || !maps.Equal(cur.Agents, map[string]bool{"translator": false}) {
		t.Errorf("the number at once dropped the switches: %+v", cur)
	}
}

// The last switch turned back on leaves no switch at all.
func TestSetSubAgentEnabledLastSwitch(t *testing.T) {
	svc, store, _, _ := newSettings(t)
	svc = wails.WithStandardAgents(svc, standardAgents{})
	if err := svc.SetSubAgentEnabled("research", false); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSubAgentEnabled("research", true); err != nil {
		t.Fatal(err)
	}
	if cur := store.Current().SubAgents; cur.Agents != nil {
		t.Errorf("switches %+v", cur.Agents)
	}
}
