package sqlite

import (
	"context"
	"fmt"
	"math"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.UsageLedger = (*Store)(nil)

// RecordUsage enregistre la consommation d'un échange avec un modèle.
func (s *Store) RecordUsage(ctx context.Context, r ports.UsageRecord) error {
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO usage (at, day, conversation, provider, model, local, input_tokens, output_tokens, cost, priced)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.At.UnixNano(), r.At.Format("2006-01-02"), string(r.Conversation), r.Provider, r.Model, r.Local,
		r.InputTokens, r.OutputTokens, r.Cost, r.Priced,
	); err != nil {
		return fmt.Errorf("sqlite : consommation : %w", err)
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

// UsageTotals renvoie la consommation regroupée sur [From, To), par clé
// croissante.
func (s *Store) UsageTotals(ctx context.Context, q ports.UsageQuery) ([]ports.UsageTotal, error) {
	g, ok := groups[q.Group]
	if !ok {
		return nil, fmt.Errorf("sqlite : regroupement inconnu : %q", q.Group)
	}
	from, to := int64(math.MinInt64), int64(math.MaxInt64)
	if !q.From.IsZero() {
		from = q.From.UnixNano()
	}
	if !q.To.IsZero() {
		to = q.To.UnixNano()
	}
	detail, by := "'', ''", "k"
	if g.detailed {
		detail, by = "provider, model", "k, provider, model"
	}
	//nolint:gosec // the expressions come from groups, never from the caller.
	rows, err := s.db.QueryContext(ctx, `
SELECT `+g.key+` AS k, `+detail+`, SUM(input_tokens), SUM(output_tokens), SUM(cost), SUM(1 - priced)
FROM usage WHERE at >= ? AND at < ? GROUP BY `+by+` ORDER BY `+by, from, to)
	if err != nil {
		return nil, fmt.Errorf("sqlite : totaux : %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ports.UsageTotal
	for rows.Next() {
		var t ports.UsageTotal
		if err := rows.Scan(&t.Key, &t.Provider, &t.Model, &t.InputTokens, &t.OutputTokens, &t.Cost, &t.Unpriced); err != nil {
			return nil, fmt.Errorf("sqlite : totaux : %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite : totaux : %w", err)
	}
	return out, nil
}
