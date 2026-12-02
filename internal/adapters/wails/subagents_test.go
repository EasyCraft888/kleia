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

func (cancels *cancels) Cancel(conversation ports.ConversationID, callID string) bool {
	cancels.asked = append(cancels.asked, string(conversation)+"/"+callID)
	return callID == "d1"
}

// The chat service cancels a sub-agent by its delegate call; without the
// sub-agents, it cancels nothing.
func TestCancelSubAgent(t *testing.T) {
	if wails.NewChatService(nil, nil, nil, nil, nil).CancelSubAgent("c", "d1") {
		t.Fatal("cancelled without sub-agents")
	}
	subAgents := &cancels{}
	service := wails.NewChatService(nil, nil, nil, nil, nil, wails.WithSubAgents(subAgents))
	if !service.CancelSubAgent("c", "d1") || service.CancelSubAgent("c", "d2") {
		t.Fatal("cancel")
	}
	if len(subAgents.asked) != 2 || subAgents.asked[0] != "c/d1" || subAgents.asked[1] != "c/d2" {
		t.Fatalf("asked %q", subAgents.asked)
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
	service, store, _, applied := newSettings(t)
	if view := service.Get(context.Background()).SubAgents; len(view.Agents) != 0 {
		t.Fatalf("no catalog: %+v", view)
	}
	service = wails.WithStandardAgents(service, standardAgents{})
	settings := store.Current()
	settings.SubAgents = ports.SubAgentSettings{MaxParallel: 5, Agents: map[string]bool{"translator": false}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	if err := service.SetSubAgentEnabled("review", false); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"review": false, "translator": false}
	if current := store.Current().SubAgents; current.MaxParallel != 5 || !maps.Equal(current.Agents, want) || len(*applied) != 1 {
		t.Fatalf("saved %+v, applied %d", current, len(*applied))
	}
	view := service.Get(context.Background()).SubAgents
	if len(view.Agents) != 2 || !reflect.DeepEqual(view.Agents[0], wails.AgentView{Name: "research", Description: "Searches.", Standard: true, Enabled: true}) ||
		view.Agents[1].Name != "review" || view.Agents[1].Enabled {
		t.Fatalf("view %+v", view.Agents)
	}
	if err := service.SetSubAgentEnabled("review", true); err != nil {
		t.Fatal(err)
	}
	if current := store.Current().SubAgents; !maps.Equal(current.Agents, map[string]bool{"translator": false}) {
		t.Fatalf("turned back on %+v", current)
	}
	err := service.SetSubAgentEnabled("translator", true)
	if coded := wails.Classify(err); coded == nil || coded.Code != errcode.SubagentUnknownAgent || coded.Params["agent"] != "translator" {
		t.Errorf("outside the catalog: %v", err)
	}
	if err := service.SaveSubAgents(wails.SubAgentsView{MaxParallel: 2}); err != nil {
		t.Fatal(err)
	}
	if current := store.Current().SubAgents; current.MaxParallel != 2 || !maps.Equal(current.Agents, map[string]bool{"translator": false}) {
		t.Errorf("the number at once dropped the switches: %+v", current)
	}
}

// The last switch turned back on leaves no switch at all.
func TestSetSubAgentEnabledLastSwitch(t *testing.T) {
	service, store, _, _ := newSettings(t)
	service = wails.WithStandardAgents(service, standardAgents{})
	if err := service.SetSubAgentEnabled("research", false); err != nil {
		t.Fatal(err)
	}
	if err := service.SetSubAgentEnabled("research", true); err != nil {
		t.Fatal(err)
	}
	if current := store.Current().SubAgents; current.Agents != nil {
		t.Errorf("switches %+v", current.Agents)
	}
}

// userSettings is a settings service with the two standard agents and the
// user's agents of a temporary folder; the assistant has notes.read and
// memory.save, never given to a sub-agent.
func userSettings(t *testing.T) (*wails.SettingsService, *yamlconfig.Store, string) {
	t.Helper()
	service, store, _, _ := newSettings(t)
	directory := t.TempDir()
	tools := func() []ports.ToolSpec {
		return []ports.ToolSpec{{Name: "notes.read", Description: "Reads a note."}, {Name: "memory.save", Description: "Saves."}}
	}
	return wails.WithUserAgents(wails.WithStandardAgents(service, standardAgents{}), agentfiles.New(directory, []string{"memory.save"}),
		tools, []string{"memory.save"}), store, directory
}

func profile(name string) wails.AgentProfileView {
	return wails.AgentProfileView{Name: name, Description: "Digests.", Tools: []string{"notes.read"}, Prompt: "Go."}
}

// The user's agents follow the standard ones; a file in error or named as
// a standard agent is listed in error; the editor offers the tools now
// minus the forbidden ones.
func TestUserAgentsView(t *testing.T) {
	service, _, directory := userSettings(t)
	if err := service.CreateSubAgent(profile("digest")); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"broken.md":   "no front matter",
		"research.md": "---\nname: research\ndescription: Mine.\ntools: [notes.read]\n---\nGo.\n",
	} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	view := service.Get(context.Background()).SubAgents
	var got []string
	for _, agent := range view.Agents {
		failure := ""
		if agent.Error != nil {
			failure = string(agent.Error.Code)
		}
		got = append(got, agent.Name+":"+failure)
	}
	want := []string{"research:", "review:", "broken:agent_profile.invalid_format", "digest:", "research:agent_profile.duplicate_name"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("listed %v", got)
	}
	if agent := view.Agents[3]; agent.Standard || !agent.Enabled || agent.Description != "Digests." || agent.Prompt != "Go." || agent.Model != "" {
		t.Errorf("digest %+v", agent)
	}
	if !reflect.DeepEqual(view.Tools, []wails.ToolView{{Name: "notes.read", Description: "Reads a note."}}) {
		t.Errorf("tools %+v", view.Tools)
	}
}

// Saving refuses a standard agent's name, a taken one on update, a tool
// the assistant lacks or never delegates; without the user's agents
// nothing is saved.
func TestUserAgentRefusals(t *testing.T) {
	service, _, _ := userSettings(t)
	for _, name := range []string{"a", "b"} {
		if err := service.CreateSubAgent(profile(name)); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(err error, want errcode.Code, param string) {
		t.Helper()
		coded := wails.Classify(err)
		if coded == nil || coded.Code != want || (param != "" && coded.Params["name"] != param && coded.Params["tool"] != param) {
			t.Errorf("got %v, expected %s %s", err, want, param)
		}
	}
	refused(service.CreateSubAgent(profile("research")), errcode.AgentProfileDuplicateName, "research")
	refused(service.UpdateSubAgent("a", profile("b")), errcode.AgentProfileDuplicateName, "b")
	refused(service.UpdateSubAgent("a", profile("review")), errcode.AgentProfileDuplicateName, "review")
	typo := profile("c")
	typo.Tools = []string{"notes.raed"}
	refused(service.CreateSubAgent(typo), errcode.AgentProfileUnknownTool, "notes.raed")
	typo.Tools = []string{"memory.save"}
	refused(service.CreateSubAgent(typo), errcode.AgentProfileForbiddenTool, "memory.save")
	refused(service.DeleteSubAgent("nobody"), errcode.AgentProfileNotFound, "nobody")

	bare, _, _, _ := newSettings(t)
	refused(bare.CreateSubAgent(profile("c")), errcode.AgentProfileNotFound, "c")
	refused(bare.UpdateSubAgent("c", profile("c")), errcode.AgentProfileNotFound, "c")
	refused(bare.DeleteSubAgent("c"), errcode.AgentProfileNotFound, "c")
}

// A user's agent is switched like a standard one; renamed, its switch
// follows it (turned off, it stays off); deleted, its switch is gone.
func TestUserAgentSwitchFollowsIt(t *testing.T) {
	service, store, _ := userSettings(t)
	if err := service.CreateSubAgent(profile("weekly")); err != nil {
		t.Fatal(err)
	}
	if err := service.SetSubAgentEnabled("weekly", false); err != nil {
		t.Fatal(err)
	}
	if err := service.UpdateSubAgent("weekly", profile("weekly")); err != nil {
		t.Fatal(err)
	}
	if err := service.UpdateSubAgent("weekly", profile("monday")); err != nil {
		t.Fatal(err)
	}
	if current := store.Current().SubAgents.Agents; !maps.Equal(current, map[string]bool{"monday": false}) {
		t.Fatalf("after the rename %v", current)
	}
	if err := service.UpdateSubAgent("monday", profile("tuesday")); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteSubAgent("tuesday"); err != nil {
		t.Fatal(err)
	}
	if current := store.Current().SubAgents.Agents; current != nil {
		t.Fatalf("after the deletion %v", current)
	}
	if err := service.CreateSubAgent(profile("on")); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteSubAgent("on"); err != nil {
		t.Fatal(err)
	}
}

// drafter answers its profile, or its error.
type drafter struct {
	profile agentprofile.Profile
	err     error
}

func (fake drafter) Draft(context.Context, string) (agentprofile.Profile, error) {
	return fake.profile, fake.err
}

// "Write with help" returns the drafter's profile as the editor's view,
// tools never null; with no drafter or a refusal, the coded error (E39-4).
func TestDraftSubAgent(t *testing.T) {
	service, _, _, _ := newSettings(t)
	if _, err := service.DraftSubAgent(context.Background(), "x"); wails.Classify(err).Code != errcode.ModelNotConfigured {
		t.Fatalf("no drafter: %v", err)
	}
	wails.WithAgentDrafter(service, drafter{err: errcode.New(errcode.SubagentDraftFailed)})
	if _, err := service.DraftSubAgent(context.Background(), "x"); wails.Classify(err).Code != errcode.SubagentDraftFailed {
		t.Fatalf("refusal: %v", err)
	}
	wails.WithAgentDrafter(service, drafter{profile: agentprofile.Profile{Name: "a", Description: "b", Prompt: "c"}})
	view, err := service.DraftSubAgent(context.Background(), "x")
	if err != nil || view.Name != "a" || view.Description != "b" || view.Prompt != "c" || view.Tools == nil {
		t.Fatalf("draft %+v %v", view, err)
	}
}
