package sqlite_test

import (
	"context"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/ports"
)

func TestMessageTimeRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	when := time.Date(2026, 11, 21, 9, 18, 0, 0, time.Local)
	conversation := ports.Conversation{ID: "c", CreatedAt: when, UpdatedAt: when, Messages: []ports.Message{
		{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "hi"}}, At: when},
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "hello"}}},
	}}
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(ctx, "c")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Messages[0].At.Equal(when) || !got.Messages[1].At.IsZero() {
		t.Errorf("times %v, %v", got.Messages[0].At, got.Messages[1].At)
	}
}
