package sqlite

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func TestUsageTotals(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	day := func(dayOfMonth, hour int) time.Time {
		return time.Date(2026, 11, dayOfMonth, hour, 0, 0, 0, time.Local)
	}
	for _, record := range []ports.UsageRecord{
		{At: day(20, 9), Conversation: "a", Provider: "anthropic", Model: "claude-sonnet-5-5", InputTokens: 100, OutputTokens: 10, Cost: 1, Priced: true},
		{At: day(20, 18), Conversation: "b", Provider: "lmstudio", Model: "qwen", Local: true, InputTokens: 50, OutputTokens: 5, Cost: 0, Priced: true},
		{At: day(21, 9), Conversation: "a", Provider: "openrouter", Model: "x", InputTokens: 10, OutputTokens: 1, Priced: false},
		{At: time.Date(2026, 10, 31, 23, 0, 0, 0, time.Local), Conversation: "c", Provider: "anthropic", Model: "claude-opus-5-5", InputTokens: 1, OutputTokens: 1, Cost: 2, Priced: true},
	} {
		if err := store.RecordUsage(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[ports.UsageGroup]string{
		ports.GroupConversation: "[{a 110 11 1 1} {b 50 5 0 0} {c 1 1 2 0}]",
		ports.GroupDay:          "[{2026-10-31 1 1 2 0} {2026-11-20 150 15 1 0} {2026-11-21 10 1 0 1}]",
		ports.GroupMonth:        "[{2026-10 1 1 2 0} {2026-11 160 16 1 1}]",
		ports.GroupProvider:     "[{anthropic 101 11 3 0} {lmstudio 50 5 0 0} {openrouter 10 1 0 1}]",
	}
	for group, want := range cases {
		got, err := store.UsageTotals(ctx, ports.UsageQuery{Group: group})
		if err != nil {
			t.Fatal(err)
		}
		if totals(got) != want {
			t.Errorf("%s: %v\nwant %s", group, got, want)
		}
	}
	got, _ := store.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupMonth, From: day(1, 0), To: day(21, 0)})
	if totals(got) != "[{2026-11 150 15 1 0}]" {
		t.Errorf("period: %v", got)
	}
	if _, err := store.UsageTotals(ctx, ports.UsageQuery{Group: "semaine"}); err == nil {
		t.Error("unknown grouping accepted")
	}
}

// totals writes totals without their provider and model, empty outside
// GroupConversationModel.
func totals(totals []ports.UsageTotal) string {
	out := make([]string, 0, len(totals))
	for _, total := range totals {
		out = append(out, fmt.Sprintf("{%s %d %d %v %d}", total.Key, total.InputTokens, total.OutputTokens, total.Cost, total.Unpriced))
	}
	return "[" + strings.Join(out, " ") + "]"
}

// An OpenRouter model id contains "/": the provider and model stay
// separate fields, never a composite key to split.
func TestUsageTotalsByConversationAndModel(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 11, 20, 9, 0, 0, 0, time.Local)
	for _, record := range []ports.UsageRecord{
		{At: when, Conversation: "a", Provider: "openrouter", Model: "openai/gpt-5.1", InputTokens: 10, OutputTokens: 1, Cost: 1, Priced: true},
		{At: when.Add(time.Hour), Conversation: "a", Provider: "openrouter", Model: "openai/gpt-5.1", InputTokens: 5, OutputTokens: 1, Cost: 0.5, Priced: true},
		{At: when, Conversation: "a", Provider: "anthropic", Model: "claude-haiku-5", InputTokens: 3, OutputTokens: 0, Priced: false},
		{At: when, Conversation: "b", Provider: "openrouter", Model: "openai/gpt-5.1", InputTokens: 1, OutputTokens: 1, Cost: 0.1, Priced: true},
	} {
		if err := store.RecordUsage(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupConversationModel})
	if err != nil {
		t.Fatal(err)
	}
	want := "[{a anthropic claude-haiku-5 3 0 0 1} {a openrouter openai/gpt-5.1 15 2 1.5 0} {b openrouter openai/gpt-5.1 1 1 0.1 0}]"
	if fmt.Sprint(got) != want {
		t.Errorf("%v\nexpected %s", got, want)
	}
}
