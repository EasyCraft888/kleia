package project_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// store is an in-memory ports.ProjectStore over the settings of
// conversations; err fails every call.
type store struct {
	projects map[ports.ProjectID]ports.Project
	settings *settings
	err      error
}

func (s *store) Projects(context.Context) ([]ports.Project, error) {
	var out []ports.Project
	for _, p := range s.projects {
		out = append(out, p)
	}
	return out, s.err
}

func (s *store) Project(_ context.Context, id ports.ProjectID) (ports.Project, error) {
	if s.err != nil {
		return ports.Project{}, s.err
	}
	p, ok := s.projects[id]
	if !ok {
		return p, ports.ErrProjectNotFound
	}
	return p, nil
}

func (s *store) CreateProject(_ context.Context, p ports.Project) error {
	s.projects[p.ID] = p
	return s.err
}

func (s *store) UpdateProject(_ context.Context, id ports.ProjectID, change func(*ports.Project) error) (ports.Project, error) {
	p, ok := s.projects[id]
	if !ok {
		return p, ports.ErrProjectNotFound
	}
	if err := change(&p); err != nil {
		return ports.Project{}, err
	}
	s.projects[id] = p
	return p, nil
}

func (s *store) DeleteProject(ctx context.Context, id ports.ProjectID) error {
	if ids, _ := s.ConversationsOf(ctx, id); len(ids) > 0 {
		return ports.ErrProjectNotEmpty
	}
	delete(s.projects, id)
	return nil
}

func (s *store) ConversationsOf(_ context.Context, id ports.ProjectID) ([]ports.ConversationID, error) {
	var out []ports.ConversationID
	for c, set := range s.settings.m {
		if set.Project == id {
			out = append(out, c)
		}
	}
	return out, s.err
}

// settings is an in-memory settings updater and store.
type settings struct {
	m   map[ports.ConversationID]ports.ConversationSettings
	err error
}

func (s *settings) UpdateConversationSettings(_ context.Context, id ports.ConversationID,
	change func(*ports.ConversationSettings, bool) error,
) error {
	if s.err != nil {
		return s.err
	}
	set, found := s.m[id]
	if err := change(&set, found); err != nil {
		return err
	}
	s.m[id] = set
	return nil
}

func (s *settings) ConversationSettings(_ context.Context, id ports.ConversationID) (ports.ConversationSettings, bool, error) {
	set, ok := s.m[id]
	if s.err != nil {
		return set, false, s.err
	}
	if id == "gone" {
		return set, false, ports.ErrConversationNotFound
	}
	return set, ok, nil
}

func (s *settings) SetConversationSettings(context.Context, ports.ConversationID, ports.ConversationSettings) error {
	return nil
}

type fixture struct {
	svc       *project.Service
	store     *store
	settings  *settings
	incognito bool
	// opening, if set, runs as the history takes its lock to open.
	opening   func()
	deleted   []ports.ConversationID
	deleteErr error
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{settings: &settings{m: map[ports.ConversationID]ports.ConversationSettings{}}}
	f.store = &store{projects: map[ports.ProjectID]ports.Project{}, settings: f.settings}
	n := 0
	svc, err := project.New(project.Deps{
		Store: f.store, Settings: f.settings,
		Open: func(_ context.Context, apply func(*ports.Conversation, *ports.ConversationSettings) error) (ports.ConversationID, error) {
			if f.opening != nil {
				f.opening()
			}
			var set ports.ConversationSettings
			if err := apply(&ports.Conversation{}, &set); err != nil {
				return "", err
			}
			f.settings.m["new"] = set
			return "new", nil
		},
		DeleteConversation: func(_ context.Context, id ports.ConversationID) error {
			f.deleted = append(f.deleted, id)
			delete(f.settings.m, id)
			return f.deleteErr
		},
		Ceiling:     func() *policy.Policy { return nil },
		Tools:       func() []string { return []string{"files.read"} },
		IsIncognito: func(id ports.ConversationID) bool { return id == "secret" },
		Incognito:   func() bool { return f.incognito },
		NewID:       func() ports.ProjectID { n++; return ports.ProjectID(strings.Repeat("p", n)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	return f
}

func code(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	return ""
}

func TestNewRequiresItsDeps(t *testing.T) {
	if _, err := project.New(project.Deps{}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestNames(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	acme, err := f.svc.Create(ctx, "  Acme ")
	if err != nil || acme.Name != "Acme" || acme.CreatedAt.IsZero() {
		t.Fatalf("create %+v, %v", acme, err)
	}
	if _, err := f.svc.Create(ctx, "Globex"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]errcode.Code{
		" ":                      errcode.ProjectNameEmpty,
		"two\nlines":             errcode.ProjectNameTooLong,
		strings.Repeat("é", 101): errcode.ProjectNameTooLong,
		"GLOBEX":                 errcode.ProjectNameTaken,
	} {
		if _, err := f.svc.Rename(ctx, acme.ID, name); code(err) != want {
			t.Errorf("rename to %q: %v, want %s", name, err, want)
		}
	}
	if p, err := f.svc.Rename(ctx, acme.ID, "ACME"); err != nil || p.Name != "ACME" {
		t.Fatalf("a project may change its own case: %+v, %v", p, err)
	}
	if _, err := f.svc.Rename(ctx, "nope", "Other"); code(err) != errcode.ProjectNotFound {
		t.Fatalf("rename unknown: %v", err)
	}
	f.store.err = errors.New("disk")
	if _, err := f.svc.Create(ctx, "Initech"); err == nil {
		t.Fatal("a failed read fails the creation")
	}
	if _, err := f.svc.List(ctx); err == nil {
		t.Fatal("a failed read fails the list")
	}
}

func TestCreateConversation(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	acme, _ := f.svc.Create(ctx, "Acme")
	if _, err := f.svc.CreateConversation(ctx, "nope"); code(err) != errcode.ProjectNotFound {
		t.Fatalf("unknown: %v", err)
	}
	f.incognito = true
	if _, err := f.svc.CreateConversation(ctx, acme.ID); code(err) != errcode.ProjectIncognito {
		t.Fatalf("incognito: %v", err)
	}
	// Incognito turned on between the check and the opening, under the
	// history's lock: still refused, nothing saved.
	f.incognito = false
	f.opening = func() { f.incognito = true }
	if _, err := f.svc.CreateConversation(ctx, acme.ID); code(err) != errcode.ProjectIncognito {
		t.Fatalf("incognito turned on meanwhile: %v", err)
	}
	if _, saved := f.settings.m["new"]; saved {
		t.Fatal("a refused conversation was saved")
	}
	f.incognito, f.opening = false, nil
	id, err := f.svc.CreateConversation(ctx, acme.ID)
	if err != nil || f.settings.m[id].Project != acme.ID {
		t.Fatalf("created %s, %v: %+v", id, err, f.settings.m[id])
	}
}

func TestMove(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	acme, _ := f.svc.Create(ctx, "Acme")
	f.settings.m["c1"] = ports.ConversationSettings{Scope: "s1"}
	if _, err := f.svc.Move(ctx, "secret", &acme.ID); code(err) != errcode.ProjectIncognito {
		t.Fatalf("incognito: %v", err)
	}
	unknown := ports.ProjectID("nope")
	if _, err := f.svc.Move(ctx, "c1", &unknown); code(err) != errcode.ProjectNotFound {
		t.Fatalf("unknown project: %v", err)
	}
	if _, err := f.svc.Move(ctx, "c1", &acme.ID); err != nil || f.settings.m["c1"].Project != acme.ID || f.settings.m["c1"].Scope != "s1" {
		t.Fatalf("move: %v, %+v", err, f.settings.m["c1"])
	}
	f.settings.m["c1"] = ports.ConversationSettings{Project: acme.ID, Scope: "kept"}
	if _, err := f.svc.Move(ctx, "c1", &acme.ID); err != nil || f.settings.m["c1"].Scope != "kept" {
		t.Fatalf("the same project is a no-op: %v, %+v", err, f.settings.m["c1"])
	}
	if _, err := f.svc.SetArchived(ctx, acme.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Move(ctx, "c2", &acme.ID); code(err) != errcode.ProjectArchived {
		t.Fatalf("archived: %v", err)
	}
	if _, err := f.svc.CreateConversation(ctx, acme.ID); code(err) != errcode.ProjectArchived {
		t.Fatalf("create in archived: %v", err)
	}
	if _, err := f.svc.Move(ctx, "c1", nil); err != nil || f.settings.m["c1"].Project != "" {
		t.Fatalf("out of an archived project: %v", err)
	}
	f.settings.err = errors.New("disk")
	if _, err := f.svc.Move(ctx, "c1", nil); err == nil {
		t.Fatal("a failed save fails the move")
	}
}

func TestDelete(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	acme, _ := f.svc.Create(ctx, "Acme")
	f.settings.m["c1"] = ports.ConversationSettings{Project: acme.ID}
	if err := f.svc.Delete(ctx, acme.ID, "elsewhere"); code(err) != errcode.ProjectNotEmpty {
		t.Fatalf("unknown mode: %v", err)
	}
	f.deleteErr = errors.New("busy")
	if err := f.svc.Delete(ctx, acme.ID, project.DeleteConversations); err == nil {
		t.Fatal("a failed conversation delete fails")
	}
	f.settings.m["c1"] = ports.ConversationSettings{Project: acme.ID}
	f.deleteErr = nil
	if err := f.svc.Delete(ctx, acme.ID, project.DeleteConversations); err != nil || len(f.deleted) != 2 {
		t.Fatalf("delete: %v, %v", err, f.deleted)
	}
	if err := f.svc.Delete(ctx, acme.ID, project.DeleteIfEmpty); code(err) != errcode.ProjectNotFound {
		t.Fatalf("gone: %v", err)
	}
	globex, _ := f.svc.Create(ctx, "Globex")
	if err := f.svc.Delete(ctx, globex.ID, project.DeleteIfEmpty); err != nil {
		t.Fatalf("empty: %v", err)
	}
}

func TestResolver(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	acme, _ := f.svc.Create(ctx, "Acme")
	r := project.NewResolver(f.settings, f.store)
	f.settings.m["in"] = ports.ConversationSettings{Project: acme.ID}
	f.settings.m["dangling"] = ports.ConversationSettings{Project: "deleted"}
	f.settings.m["none"] = ports.ConversationSettings{}
	if p, found, err := r.ProjectOf(ctx, "in"); err != nil || !found || p.Name != "Acme" {
		t.Fatalf("in: %+v, %v, %v", p, found, err)
	}
	for _, id := range []ports.ConversationID{"dangling", "none", "unsaved", "gone"} {
		if _, found, err := r.ProjectOf(ctx, id); err != nil || found {
			t.Errorf("%s: found %v, %v", id, found, err)
		}
	}
	f.store.err = errors.New("disk")
	if _, _, err := r.ProjectOf(ctx, "in"); err == nil {
		t.Fatal("a failed project read is an error, never no project")
	}
	f.settings.err = errors.New("disk")
	if _, _, err := r.ProjectOf(ctx, "in"); err == nil {
		t.Fatal("a failed settings read is an error, never no project")
	}
}

func TestConversationsOfAnUnknownProject(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.Conversations(context.Background(), "nope"); code(err) != errcode.ProjectNotFound {
		t.Fatalf("unknown: %v", err)
	}
}
