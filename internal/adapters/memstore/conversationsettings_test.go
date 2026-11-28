package memstore

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestConversationSettingsGoWithTheConversation(t *testing.T) {
	ctx := context.Background()
	s := New()
	if err := s.SetConversationSettings(ctx, "c1", ports.ConversationSettings{}); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("unknown conversation: %v", err)
	}
	_ = s.Save(ctx, ports.Conversation{ID: "c1"})
	if _, found, err := s.ConversationSettings(ctx, "c1"); err != nil || found {
		t.Fatalf("before any write: %v, %v", found, err)
	}
	rules := []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelConfirm}}
	if err := s.SetConversationSettings(ctx, "c1", ports.ConversationSettings{Permissions: rules, Instructions: "terse", Scope: "s-project", Project: "p1"}); err != nil {
		t.Fatal(err)
	}
	rules[0].Level = ports.LevelAuto // the caller's slice is not shared
	set, found, err := s.ConversationSettings(ctx, "c1")
	if err != nil || !found || set.Instructions != "terse" || set.Scope != "s-project" || set.Project != "p1" || set.Permissions[0].Level != ports.LevelConfirm {
		t.Fatalf("read = %+v, %v, %v", set, found, err)
	}
	set.Permissions[0].Level = ports.LevelAuto // nor is the reader's
	// A save of the conversation keeps its settings.
	_ = s.Save(ctx, ports.Conversation{ID: "c1", Title: "t"})
	if again, _, _ := s.ConversationSettings(ctx, "c1"); again.Permissions[0].Level != ports.LevelConfirm {
		t.Fatalf("after save: %+v", again)
	}
	s.Forget("c1")
	if _, found, _ := s.ConversationSettings(ctx, "c1"); found {
		t.Fatal("forgotten with its conversation")
	}
}

// TestConversationSettingsCopyConstraints: neither the writer nor the
// reader shares a rule's constraints with the store (ADR 0079).
func TestConversationSettingsCopyConstraints(t *testing.T) {
	ctx := context.Background()
	s := New()
	_ = s.Save(ctx, ports.Conversation{ID: "c1"})
	rules := []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelAuto, Constraints: &ports.Constraints{Folders: []string{"/p"}, Outside: ports.LevelConfirm}}}
	if err := s.SetConversationSettings(ctx, "c1", ports.ConversationSettings{Permissions: rules}); err != nil {
		t.Fatal(err)
	}
	rules[0].Constraints.Folders[0] = "/changed"
	set, _, _ := s.ConversationSettings(ctx, "c1")
	set.Permissions[0].Constraints.Outside = ports.LevelForbidden
	again, _, _ := s.ConversationSettings(ctx, "c1")
	if c := again.Permissions[0].Constraints; c == nil || c.Folders[0] != "/p" || c.Outside != ports.LevelConfirm {
		t.Fatalf("constraints shared: %+v", c)
	}
}
