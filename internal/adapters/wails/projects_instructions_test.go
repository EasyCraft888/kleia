package wails_test

import (
	"context"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
)

func TestProjectServiceInstructionsAndModel(t *testing.T) {
	ctx := context.Background()
	s, events := newProjectService(t)
	p, err := s.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	*events = nil
	if err := s.SetInstructions(ctx, p.ID, "Write for Acme."); err != nil || !slices.Equal(*events, []string{wails.ProjectsChangedEvent}) {
		t.Fatalf("instructions: %v, events %v", err, *events)
	}
	if v, err := s.Get(ctx, p.ID); err != nil || v.Instructions != "Write for Acme." {
		t.Fatalf("get %+v, %v", v, err)
	}
	if c, ok := errcode.As(s.SetInstructions(ctx, "nope", "x")); !ok || c.Code != errcode.ProjectNotFound {
		t.Fatalf("unknown project: %v", c)
	}
	if err := s.SetModel(ctx, p.ID, "", ""); err != nil {
		t.Fatalf("no model: %v", err)
	}
	// The service of the tests has no models: none can be named.
	if c, ok := errcode.As(s.SetModel(ctx, p.ID, "anthropic", "opus")); !ok || c.Code != errcode.ModelNotConfigured {
		t.Fatalf("unknown model: %v", c)
	}
}
