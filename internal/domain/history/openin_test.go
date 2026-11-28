package history_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// inProject is an OpenIn apply that puts the new conversation in p.
func inProject(p ports.ProjectID) func(*ports.Conversation, *ports.ConversationSettings) error {
	return func(c *ports.Conversation, set *ports.ConversationSettings) error {
		c.Title = "in " + string(p)
		set.Project = p
		return nil
	}
}

func TestOpenInAppliesBeforeSaving(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	id, err := w.h.OpenIn(ctx, inProject("p1"))
	if err != nil {
		t.Fatal(err)
	}
	if set := w.disk.m[id]; set.Project != "p1" || len(set.Permissions) != 1 {
		t.Fatalf("settings %+v", set)
	}
	if c := w.world.disk.convs[id]; c.Title != "in p1" || w.h.Current() != id {
		t.Fatalf("conversation %+v, current %s", c, w.h.Current())
	}
	boom := errors.New("archived")
	if _, err := w.h.OpenIn(ctx, func(*ports.Conversation, *ports.ConversationSettings) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("apply error: %v", err)
	}
	if len(w.world.disk.convs) != 1 || w.h.Current() != id {
		t.Fatal("a failed apply saves nothing")
	}
}

// The empty current conversation is reused only within its project.
func TestOpenInReusesTheEmptyConversationOfItsProject(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	first, _ := w.h.OpenIn(ctx, inProject("p1"))
	if again, err := w.h.OpenIn(ctx, inProject("p1")); err != nil || again != first {
		t.Fatalf("same project: %s, %v", again, err)
	}
	other, err := w.h.OpenIn(ctx, inProject("p2"))
	if err != nil || other == first || w.disk.m[first].Project != "p1" {
		t.Fatalf("another project: %s, %v; the first is in %q", other, err, w.disk.m[first].Project)
	}
	// A plain new conversation never reuses one in a project.
	plain, err := w.h.Open(ctx)
	if err != nil || plain == other || w.disk.m[other].Project != "p2" || w.disk.m[plain].Project != "" {
		t.Fatalf("plain open: %s, %v", plain, err)
	}
	// Nor does a conversation for a project reuse a plain one.
	if in, err := w.h.OpenIn(ctx, inProject("p1")); err != nil || in == plain {
		t.Fatalf("into a project: %s, %v", in, err)
	}
}

func TestOpenInFailures(t *testing.T) {
	ctx := context.Background()
	w := newSettingsWorld(t)
	first, _ := w.h.OpenIn(ctx, inProject("p1"))
	boom := errors.New("archived")
	if _, err := w.h.OpenIn(ctx, func(*ports.Conversation, *ports.ConversationSettings) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("apply error on reuse: %v", err)
	}
	w.disk.err = errors.New("disk full")
	if _, err := w.h.OpenIn(ctx, inProject("p1")); err == nil {
		t.Fatal("a failed save must fail the open")
	}
	if _, err := w.h.OpenIn(ctx, inProject("p2")); err == nil {
		t.Fatal("a failed save must fail the open")
	}
	if _, ok := w.world.disk.convs[first]; !ok || len(w.world.disk.convs) != 1 {
		t.Fatalf("conversations %v", w.world.disk.convs)
	}
}
