package ports

import (
	"context"
	"time"
)

// UsageLedger is the token consumption recording port.
type UsageLedger interface {
	RecordUsage(ctx context.Context, r UsageRecord) error
	// UsageTotals returns the grouped consumption, over [From, To).
	UsageTotals(ctx context.Context, q UsageQuery) ([]UsageTotal, error)
}

// UsageRecord is the consumption of one exchange with a model.
type UsageRecord struct {
	At           time.Time
	Conversation ConversationID
	Provider     string
	Model        string
	Local        bool
	InputTokens  int
	OutputTokens int
	Cost         float64 // computed from the grid at the time of the exchange
	Priced       bool    // false: remote model absent from the grid, unknown cost
}

// UsageGroup is the grouping of a total.
type UsageGroup string

// Possible groupings.
const (
	GroupConversation UsageGroup = "conversation"
	GroupDay          UsageGroup = "day"   // YYYY-MM-DD, local time of the exchange
	GroupMonth        UsageGroup = "month" // YYYY-MM
	GroupProvider     UsageGroup = "provider"
	GroupModel        UsageGroup = "model"
	// GroupConversationModel groups by conversation, provider and model: Key
	// is the conversation ID, Provider and Model are set.
	GroupConversationModel UsageGroup = "conversation_model"
)

// UsageQuery selects a period and a grouping. Null bounds do not
// limit the period.
type UsageQuery struct {
	Group UsageGroup
	From  time.Time
	To    time.Time
}

// UsageTotal is the consumption of a group.
type UsageTotal struct {
	Key string
	// Provider and Model are set only for GroupConversationModel.
	Provider     string
	Model        string
	InputTokens  int
	OutputTokens int
	Cost         float64
	Unpriced     int // exchanges whose cost is unknown
}
