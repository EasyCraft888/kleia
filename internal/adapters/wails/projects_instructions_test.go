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
	service, events := newProjectService(t)
	project, err := service.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	*events = nil
	if err := service.SetInstructions(ctx, project.ID, "Write for Acme."); err != nil || !slices.Equal(*events, []string{wails.ProjectsChangedEvent}) {
		t.Fatalf("instructions: %v, events %v", err, *events)
	}
	if view, err := service.Get(ctx, project.ID); err != nil || view.Instructions != "Write for Acme." {
		t.Fatalf("get %+v, %v", view, err)
	}
	if coded, ok := errcode.As(service.SetInstructions(ctx, "nope", "x")); !ok || coded.Code != errcode.ProjectNotFound {
		t.Fatalf("unknown project: %v", coded)
	}
	if err := service.SetModel(ctx, project.ID, "", ""); err != nil {
		t.Fatalf("no model: %v", err)
	}
	// The service of the tests has no models: none can be named.
	if coded, ok := errcode.As(service.SetModel(ctx, project.ID, "anthropic", "opus")); !ok || coded.Code != errcode.ModelNotConfigured {
		t.Fatalf("unknown model: %v", coded)
	}
}
