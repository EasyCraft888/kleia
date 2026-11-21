package sqlite

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func TestUsageTotals(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	day := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, time.Local) }
	for _, r := range []ports.UsageRecord{
		{At: day(20, 9), Conversation: "a", Provider: "anthropic", Model: "claude-sonnet-5-5", InputTokens: 100, OutputTokens: 10, Cost: 1, Priced: true},
		{At: day(20, 18), Conversation: "b", Provider: "lmstudio", Model: "qwen", Local: true, InputTokens: 50, OutputTokens: 5, Cost: 0, Priced: true},
		{At: day(21, 9), Conversation: "a", Provider: "openrouter", Model: "x", InputTokens: 10, OutputTokens: 1, Priced: false},
		{At: time.Date(2026, 10, 31, 23, 0, 0, 0, time.Local), Conversation: "c", Provider: "anthropic", Model: "claude-opus-5-5", InputTokens: 1, OutputTokens: 1, Cost: 2, Priced: true},
	} {
		if err := s.RecordUsage(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[ports.UsageGroup]string{
		ports.GroupConversation: "[{a 110 11 1 1} {b 50 5 0 0} {c 1 1 2 0}]",
		ports.GroupDay:          "[{2026-10-31 1 1 2 0} {2026-11-20 150 15 1 0} {2026-11-21 10 1 0 1}]",
		ports.GroupMonth:        "[{2026-10 1 1 2 0} {2026-11 160 16 1 1}]",
		ports.GroupProvider:     "[{anthropic 101 11 3 0} {lmstudio 50 5 0 0} {openrouter 10 1 0 1}]",
	}
	for g, want := range cases {
		got, err := s.UsageTotals(ctx, ports.UsageQuery{Group: g})
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(got) != want {
			t.Errorf("%s : %v\nattendu %s", g, got, want)
		}
	}
	got, _ := s.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupMonth, From: day(1, 0), To: day(21, 0)})
	if fmt.Sprint(got) != "[{2026-11 150 15 1 0}]" {
		t.Errorf("période : %v", got)
	}
	if _, err := s.UsageTotals(ctx, ports.UsageQuery{Group: "semaine"}); err == nil {
		t.Error("regroupement inconnu accepté")
	}
}
