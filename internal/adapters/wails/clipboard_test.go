package wails_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
)

type setter struct {
	text string
	ok   bool
}

func (s *setter) SetText(text string) bool {
	if s.ok {
		s.text = text
	}
	return s.ok
}

func TestClipboardWritesTheText(t *testing.T) {
	s := &setter{ok: true}
	if err := wails.NewClipboard(s).WriteText(context.Background(), "hello\nworld"); err != nil {
		t.Fatal(err)
	}
	if s.text != "hello\nworld" {
		t.Fatalf("clipboard %q", s.text)
	}
}

func TestClipboardRefusedBySystem(t *testing.T) {
	if err := wails.NewClipboard(&setter{}).WriteText(context.Background(), "hello"); err == nil {
		t.Fatal("a refused text must fail")
	}
}

func TestClipboardCancelledWritesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &setter{ok: true, text: "before"}
	if err := wails.NewClipboard(s).WriteText(ctx, "hello"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v", err)
	}
	if s.text != "before" {
		t.Fatalf("clipboard changed to %q", s.text)
	}
}
