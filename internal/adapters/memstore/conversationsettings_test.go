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
	if err := s.SetConversationSettings(ctx, "c1", ports.ConversationSettings{Permissions: rules, Instructions: "terse", Scope: "s-project"}); err != nil {
		t.Fatal(err)
	}
	rules[0].Level = ports.LevelAuto // the caller's slice is not shared
	set, found, err := s.ConversationSettings(ctx, "c1")
	if err != nil || !found || set.Instructions != "terse" || set.Scope != "s-project" || set.Permissions[0].Level != ports.LevelConfirm {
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
