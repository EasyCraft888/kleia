package memstore

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestConversationSettingsGoWithTheConversation(t *testing.T) {
	ctx := context.Background()
	store := New()
	if err := store.SetConversationSettings(ctx, "c1", ports.ConversationSettings{}); !errors.Is(err, ports.ErrConversationNotFound) {
		t.Fatalf("unknown conversation: %v", err)
	}
	_ = store.Save(ctx, ports.Conversation{ID: "c1"})
	if _, found, err := store.ConversationSettings(ctx, "c1"); err != nil || found {
		t.Fatalf("before any write: %v, %v", found, err)
	}
	rules := []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelConfirm}}
	if err := store.SetConversationSettings(ctx, "c1", ports.ConversationSettings{Permissions: rules, Instructions: "terse", Scope: "s-project", Project: "p1"}); err != nil {
		t.Fatal(err)
	}
	rules[0].Level = ports.LevelAuto // the caller's slice is not shared
	set, found, err := store.ConversationSettings(ctx, "c1")
	if err != nil || !found || set.Instructions != "terse" || set.Scope != "s-project" || set.Project != "p1" || set.Permissions[0].Level != ports.LevelConfirm {
		t.Fatalf("read = %+v, %v, %v", set, found, err)
	}
	set.Permissions[0].Level = ports.LevelAuto // nor is the reader's
	// A save of the conversation keeps its settings.
	_ = store.Save(ctx, ports.Conversation{ID: "c1", Title: "t"})
	if again, _, _ := store.ConversationSettings(ctx, "c1"); again.Permissions[0].Level != ports.LevelConfirm {
		t.Fatalf("after save: %+v", again)
	}
	store.Forget("c1")
	if _, found, _ := store.ConversationSettings(ctx, "c1"); found {
		t.Fatal("forgotten with its conversation")
	}
}

// TestConversationSettingsCopyConstraints: neither the writer nor the
// reader shares a rule's constraints with the store (ADR 0079).
func TestConversationSettingsCopyConstraints(t *testing.T) {
	ctx := context.Background()
	store := New()
	_ = store.Save(ctx, ports.Conversation{ID: "c1"})
	rules := []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelAuto, Constraints: &ports.Constraints{Folders: []string{"/p"}, Outside: ports.LevelConfirm}}}
	if err := store.SetConversationSettings(ctx, "c1", ports.ConversationSettings{Permissions: rules}); err != nil {
		t.Fatal(err)
	}
	rules[0].Constraints.Folders[0] = "/changed"
	set, _, _ := store.ConversationSettings(ctx, "c1")
	set.Permissions[0].Constraints.Outside = ports.LevelForbidden
	again, _, _ := store.ConversationSettings(ctx, "c1")
	if constraints := again.Permissions[0].Constraints; constraints == nil || constraints.Folders[0] != "/p" || constraints.Outside != ports.LevelConfirm {
		t.Fatalf("constraints shared: %+v", constraints)
	}
}
