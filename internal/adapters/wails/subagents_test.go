package wails_test

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/agentfiles"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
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
	if len(v.Agents) != 2 || !reflect.DeepEqual(v.Agents[0], wails.AgentView{Name: "research", Description: "Searches.", Standard: true, Enabled: true}) ||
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

// userSettings is a settings service with the two standard agents and the
// user's agents of a temporary folder; the assistant has notes.read and
// memory.save, never given to a sub-agent.
func userSettings(t *testing.T) (*wails.SettingsService, *yamlconfig.Store, string) {
	t.Helper()
	svc, store, _, _ := newSettings(t)
	dir := t.TempDir()
	tools := func() []ports.ToolSpec {
		return []ports.ToolSpec{{Name: "notes.read", Description: "Reads a note."}, {Name: "memory.save", Description: "Saves."}}
	}
	return wails.WithUserAgents(wails.WithStandardAgents(svc, standardAgents{}), agentfiles.New(dir, []string{"memory.save"}),
		tools, []string{"memory.save"}), store, dir
}

func profile(name string) wails.AgentProfileView {
	return wails.AgentProfileView{Name: name, Description: "Digests.", Tools: []string{"notes.read"}, Prompt: "Go."}
}

// The user's agents follow the standard ones; a file in error or named as
// a standard agent is listed in error; the editor offers the tools now
// minus the forbidden ones.
func TestUserAgentsView(t *testing.T) {
	svc, _, dir := userSettings(t)
	if err := svc.CreateSubAgent(profile("digest")); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"broken.md":   "no front matter",
		"research.md": "---\nname: research\ndescription: Mine.\ntools: [notes.read]\n---\nGo.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	v := svc.Get(context.Background()).SubAgents
	var got []string
	for _, a := range v.Agents {
		e := ""
		if a.Error != nil {
			e = string(a.Error.Code)
		}
		got = append(got, a.Name+":"+e)
	}
	want := []string{"research:", "review:", "broken:agent_profile.invalid_format", "digest:", "research:agent_profile.duplicate_name"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("listed %v", got)
	}
	if d := v.Agents[3]; d.Standard || !d.Enabled || d.Description != "Digests." || d.Prompt != "Go." || d.Model != "" {
		t.Errorf("digest %+v", d)
	}
	if !reflect.DeepEqual(v.Tools, []wails.ToolView{{Name: "notes.read", Description: "Reads a note."}}) {
		t.Errorf("tools %+v", v.Tools)
	}
}

// Saving refuses a standard agent's name, a taken one on update, a tool
// the assistant lacks or never delegates; without the user's agents
// nothing is saved.
func TestUserAgentRefusals(t *testing.T) {
	svc, _, _ := userSettings(t)
	for _, name := range []string{"a", "b"} {
		if err := svc.CreateSubAgent(profile(name)); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(err error, want errcode.Code, param string) {
		t.Helper()
		c := wails.Classify(err)
		if c == nil || c.Code != want || (param != "" && c.Params["name"] != param && c.Params["tool"] != param) {
			t.Errorf("got %v, expected %s %s", err, want, param)
		}
	}
	refused(svc.CreateSubAgent(profile("research")), errcode.AgentProfileDuplicateName, "research")
	refused(svc.UpdateSubAgent("a", profile("b")), errcode.AgentProfileDuplicateName, "b")
	refused(svc.UpdateSubAgent("a", profile("review")), errcode.AgentProfileDuplicateName, "review")
	typo := profile("c")
	typo.Tools = []string{"notes.raed"}
	refused(svc.CreateSubAgent(typo), errcode.AgentProfileUnknownTool, "notes.raed")
	typo.Tools = []string{"memory.save"}
	refused(svc.CreateSubAgent(typo), errcode.AgentProfileForbiddenTool, "memory.save")
	refused(svc.DeleteSubAgent("nobody"), errcode.AgentProfileNotFound, "nobody")

	bare, _, _, _ := newSettings(t)
	refused(bare.CreateSubAgent(profile("c")), errcode.AgentProfileNotFound, "c")
	refused(bare.UpdateSubAgent("c", profile("c")), errcode.AgentProfileNotFound, "c")
	refused(bare.DeleteSubAgent("c"), errcode.AgentProfileNotFound, "c")
}

// A user's agent is switched like a standard one; renamed, its switch
// follows it (turned off, it stays off); deleted, its switch is gone.
func TestUserAgentSwitchFollowsIt(t *testing.T) {
	svc, store, _ := userSettings(t)
	if err := svc.CreateSubAgent(profile("weekly")); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSubAgentEnabled("weekly", false); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateSubAgent("weekly", profile("weekly")); err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateSubAgent("weekly", profile("monday")); err != nil {
		t.Fatal(err)
	}
	if cur := store.Current().SubAgents.Agents; !maps.Equal(cur, map[string]bool{"monday": false}) {
		t.Fatalf("after the rename %v", cur)
	}
	if err := svc.UpdateSubAgent("monday", profile("tuesday")); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSubAgent("tuesday"); err != nil {
		t.Fatal(err)
	}
	if cur := store.Current().SubAgents.Agents; cur != nil {
		t.Fatalf("after the deletion %v", cur)
	}
	if err := svc.CreateSubAgent(profile("on")); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSubAgent("on"); err != nil {
		t.Fatal(err)
	}
}

// drafter answers its profile, or its error.
type drafter struct {
	profile agentprofile.Profile
	err     error
}

func (d drafter) Draft(context.Context, string) (agentprofile.Profile, error) {
	return d.profile, d.err
}

// "Write with help" returns the drafter's profile as the editor's view,
// tools never null; with no drafter or a refusal, the coded error (E39-4).
func TestDraftSubAgent(t *testing.T) {
	svc, _, _, _ := newSettings(t)
	if _, err := svc.DraftSubAgent(context.Background(), "x"); wails.Classify(err).Code != errcode.ModelNotConfigured {
		t.Fatalf("no drafter: %v", err)
	}
	wails.WithAgentDrafter(svc, drafter{err: errcode.New(errcode.SubagentDraftFailed)})
	if _, err := svc.DraftSubAgent(context.Background(), "x"); wails.Classify(err).Code != errcode.SubagentDraftFailed {
		t.Fatalf("refusal: %v", err)
	}
	wails.WithAgentDrafter(svc, drafter{profile: agentprofile.Profile{Name: "a", Description: "b", Prompt: "c"}})
	v, err := svc.DraftSubAgent(context.Background(), "x")
	if err != nil || v.Name != "a" || v.Description != "b" || v.Prompt != "c" || v.Tools == nil {
		t.Fatalf("draft %+v %v", v, err)
	}
}
