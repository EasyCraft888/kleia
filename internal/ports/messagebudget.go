package ports

import (
	"context"
	"sync"
)

// MessageBudget counts what one user message spends, across the agent's
// turns and the sub-agents it delegates to in the foreground, which share
// its context (audit K-25). A tool with a cap per message takes from it.
type MessageBudget struct {
	mu   sync.Mutex
	used map[string]int
}

type messageBudgetKey struct{}

// WithMessageBudget starts the budget of a user message. A context that
// already carries one keeps it: a sub-agent spends its parent's message.
func WithMessageBudget(ctx context.Context) context.Context {
	if _, ok := ctx.Value(messageBudgetKey{}).(*MessageBudget); ok {
		return ctx
	}
	return context.WithValue(ctx, messageBudgetKey{}, &MessageBudget{used: map[string]int{}})
}

// TakeFromMessageBudget spends one unit of key, if fewer than limit were
// spent in the message; false when the limit is reached. Without a budget
// (a call outside a user message), it always allows.
func TakeFromMessageBudget(ctx context.Context, key string, limit int) bool {
	budget, ok := ctx.Value(messageBudgetKey{}).(*MessageBudget)
	if !ok {
		return true
	}
	budget.mu.Lock()
	defer budget.mu.Unlock()
	if budget.used[key] >= limit {
		return false
	}
	budget.used[key]++
	return true
}
