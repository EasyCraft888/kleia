package project_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// models is a fake project.Models: offered models usable, plus the
// default one; Switch records its calls.
type models struct {
	offered  map[string]bool
	def      string
	switched []string
	err      error
}

func (m *models) Offered(provider, model string) bool { return m.offered[provider+"/"+model] }
func (m *models) Usable(provider, model string) bool {
	return m.Offered(provider, model) || provider+"/"+model == m.def
}

func (m *models) Switch(_ context.Context, conv ports.ConversationID, provider, model string) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	m.switched = append(m.switched, string(conv)+" "+provider+"/"+model)
	return true, nil
}

type modelFixture struct {
	svc       *project.Service
	models    *models
	created   ports.Conversation
	set       *settings
	forgotten []ports.ConversationID
}

func newModelFixture(t *testing.T, withModels bool) *modelFixture {
	t.Helper()
	f := &modelFixture{
		models: &models{offered: map[string]bool{"anthropic/opus": true}, def: "anthropic/sonnet"},
		set:    &settings{m: map[ports.ConversationID]ports.ConversationSettings{}},
	}
	d := project.Deps{
		Store: &store{projects: map[ports.ProjectID]ports.Project{}, settings: f.set}, Settings: f.set,
		Open: func(_ context.Context, apply func(*ports.Conversation, *ports.ConversationSettings) error) (ports.ConversationID, error) {
			c := ports.Conversation{ID: "new"}
			var set ports.ConversationSettings
			if err := apply(&c, &set); err != nil {
				return "", err
			}
			f.created, f.set.m["new"] = c, set
			return "new", nil
		},
		DeleteConversation: func(context.Context, ports.ConversationID) error { return nil },
		Ceiling:            func() *policy.Policy { return nil },
		Tools:              func() []string { return nil },
		Forget:             func(id ports.ConversationID) { f.forgotten = append(f.forgotten, id) },
	}
	if withModels {
		d.Models = f.models
	}
	svc, err := project.New(d)
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	return f
}

// The project's instructions are stored as written (E30-6).
func TestSetInstructions(t *testing.T) {
	ctx := context.Background()
	f := newModelFixture(t, true)
	acme, _ := f.svc.Create(ctx, "Acme")
	if p, err := f.svc.SetInstructions(ctx, acme.ID, "Write for Acme."); err != nil || p.Instructions != "Write for Acme." {
		t.Fatalf("set %+v, %v", p, err)
	}
	if _, err := f.svc.SetInstructions(ctx, "nope", "x"); code(err) != errcode.ProjectNotFound {
		t.Fatalf("unknown project: %v", err)
	}
}

// A project names an offered model, or none (E30-6).
func TestSetModel(t *testing.T) {
	ctx := context.Background()
	f := newModelFixture(t, true)
	acme, _ := f.svc.Create(ctx, "Acme")
	if p, err := f.svc.SetModel(ctx, acme.ID, " anthropic ", "opus"); err != nil || p.Provider != "anthropic" || p.Model != "opus" {
		t.Fatalf("set %+v, %v", p, err)
	}
	for _, m := range [][2]string{{"anthropic", "gone"}, {"", "opus"}, {"anthropic", ""}} {
		if _, err := f.svc.SetModel(ctx, acme.ID, m[0], m[1]); code(err) != errcode.ModelNotConfigured {
			t.Errorf("%v: %v", m, err)
		}
	}
	if p, err := f.svc.SetModel(ctx, acme.ID, "", ""); err != nil || p.Provider != "" || p.Model != "" {
		t.Fatalf("back to the default: %+v, %v", p, err)
	}
	// Without models, a project names none.
	g := newModelFixture(t, false)
	other, _ := g.svc.Create(ctx, "Globex")
	if _, err := g.svc.SetModel(ctx, other.ID, "anthropic", "opus"); code(err) != errcode.ModelNotConfigured {
		t.Fatalf("no models: %v", err)
	}
}

// A conversation created in the project starts on its usable model, else
// on the default.
func TestCreateConversationOnTheProjectsModel(t *testing.T) {
	ctx := context.Background()
	f := newModelFixture(t, true)
	acme, _ := f.svc.Create(ctx, "Acme")
	if _, err := f.svc.CreateConversation(ctx, acme.ID); err != nil || f.created.Model != "" {
		t.Fatalf("no project model: %+v, %v", f.created, err)
	}
	_, _ = f.svc.SetModel(ctx, acme.ID, "anthropic", "opus")
	if _, err := f.svc.CreateConversation(ctx, acme.ID); err != nil || f.created.Provider != "anthropic" || f.created.Model != "opus" {
		t.Fatalf("project model: %+v, %v", f.created, err)
	}
	delete(f.models.offered, "anthropic/opus")
	if _, err := f.svc.CreateConversation(ctx, acme.ID); err != nil || f.created.Model != "" {
		t.Fatalf("an unusable model falls back: %+v, %v", f.created, err)
	}
}

// Moving into a project with a model switches the conversation; moving
// out leaves it.
func TestMoveSwitchesTheModel(t *testing.T) {
	ctx := context.Background()
	f := newModelFixture(t, true)
	acme, _ := f.svc.Create(ctx, "Acme")
	globex, _ := f.svc.Create(ctx, "Globex")
	_, _ = f.svc.SetModel(ctx, acme.ID, "anthropic", "opus")
	f.set.m["c1"] = ports.ConversationSettings{}
	if r, err := f.svc.Move(ctx, "c1", &globex.ID); err != nil || r.ModelChanged || len(f.models.switched) != 0 {
		t.Fatalf("a project without a model: %+v, %v", r, err)
	}
	if r, err := f.svc.Move(ctx, "c1", &acme.ID); err != nil || !r.ModelChanged || len(f.models.switched) != 1 || f.models.switched[0] != "c1 anthropic/opus" {
		t.Fatalf("into the project: %+v, %v, %v", r, err, f.models.switched)
	}
	if r, err := f.svc.Move(ctx, "c1", nil); err != nil || r.ModelChanged || len(f.models.switched) != 1 {
		t.Fatalf("out of the project: %+v, %v", r, err)
	}
	// The project's model no longer offered, only the default: the switch,
	// a conversation's model change, would refuse it; the move leaves the
	// model.
	_, _ = f.svc.SetModel(ctx, globex.ID, "anthropic", "opus")
	f.models.offered["anthropic/sonnet"] = true
	_, _ = f.svc.SetModel(ctx, globex.ID, "anthropic", "sonnet")
	delete(f.models.offered, "anthropic/sonnet")
	if r, err := f.svc.Move(ctx, "c1", &globex.ID); err != nil || r.ModelChanged || r.ModelErr != nil || len(f.models.switched) != 1 {
		t.Fatalf("the default model only: %+v, %v, %v", r, err, f.models.switched)
	}
	// A failed switch does not undo the move: it is reported, and the old
	// project's session approvals are forgotten all the same.
	f.models.err = errors.New("disk")
	forgotten := len(f.forgotten)
	r, err := f.svc.Move(ctx, "c1", &acme.ID)
	if err != nil || r.ModelChanged || !errors.Is(r.ModelErr, f.models.err) {
		t.Fatalf("a failed switch: %+v, %v", r, err)
	}
	if f.set.m["c1"].Project != acme.ID || len(f.forgotten) != forgotten+1 {
		t.Fatalf("the move stands: %+v, forgotten %v", f.set.m["c1"], f.forgotten)
	}
}
