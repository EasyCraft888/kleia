package sqlite

import (
	"context"
	"fmt"
	"math"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.UsageLedger = (*Store)(nil)

// RecordUsage records the consumption of an exchange with a model.
func (store *Store) RecordUsage(ctx context.Context, record ports.UsageRecord) error {
	if _, err := store.database.ExecContext(ctx, `
INSERT INTO usage (at, day, conversation, provider, model, local, input_tokens, output_tokens, cost, priced)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		record.At.UnixNano(), record.At.Format("2006-01-02"), string(record.Conversation), record.Provider, record.Model, record.Local,
		record.InputTokens, record.OutputTokens, record.Cost, record.Priced,
	); err != nil {
		return fmt.Errorf("sqlite: consommation: %w", err)
	}
	return nil
}

// groupSpec is how a group is selected: the key expression, and the
// provider and model columns when the group carries them.
type groupSpec struct {
	key      string
	detailed bool // also groups by provider and model
}

var groups = map[ports.UsageGroup]groupSpec{
	ports.GroupConversation:      {key: "conversation"},
	ports.GroupDay:               {key: "day"},
	ports.GroupMonth:             {key: "substr(day, 1, 7)"},
	ports.GroupProvider:          {key: "provider"},
	ports.GroupModel:             {key: "provider || '/' || model"},
	ports.GroupConversationModel: {key: "conversation", detailed: true},
}

// UsageTotals returns the consumption grouped over [From, To), by key
// croissante.
func (store *Store) UsageTotals(ctx context.Context, query ports.UsageQuery) ([]ports.UsageTotal, error) {
	group, ok := groups[query.Group]
	if !ok {
		return nil, fmt.Errorf("sqlite: unknown grouping: %q", query.Group)
	}
	from, to := int64(math.MinInt64), int64(math.MaxInt64)
	if !query.From.IsZero() {
		from = query.From.UnixNano()
	}
	if !query.To.IsZero() {
		to = query.To.UnixNano()
	}
	detail, groupBy := "'', ''", "k"
	if group.detailed {
		detail, groupBy = "provider, model", "k, provider, model"
	}
	//nolint:gosec // the expressions come from groups, never from the caller.
	rows, err := store.database.QueryContext(ctx, `
SELECT `+group.key+` AS k, `+detail+`, SUM(input_tokens), SUM(output_tokens), SUM(cost), SUM(1 - priced)
FROM usage WHERE at >= ? AND at < ? GROUP BY `+groupBy+` ORDER BY `+groupBy, from, to)
	if err != nil {
		return nil, fmt.Errorf("sqlite: totaux: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.UsageTotal
	for rows.Next() {
		var total ports.UsageTotal
		if err := rows.Scan(&total.Key, &total.Provider, &total.Model, &total.InputTokens, &total.OutputTokens, &total.Cost, &total.Unpriced); err != nil {
			return nil, fmt.Errorf("sqlite: totaux: %w", err)
		}
		out = append(out, total)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite: totaux: %w", err)
	}
	return out, nil
}
