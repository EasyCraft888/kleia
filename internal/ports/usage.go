package ports

import (
	"context"
	"time"
)

// UsageLedger est le port d'enregistrement de la consommation de tokens.
type UsageLedger interface {
	RecordUsage(ctx context.Context, r UsageRecord) error
	// UsageTotals renvoie la consommation regroupée, sur [From, To).
	UsageTotals(ctx context.Context, q UsageQuery) ([]UsageTotal, error)
}

// UsageRecord est la consommation d'un échange avec un modèle.
type UsageRecord struct {
	At           time.Time
	Conversation ConversationID
	Provider     string
	Model        string
	Local        bool
	InputTokens  int
	OutputTokens int
	Cost         float64 // calculé depuis la grille au moment de l'échange
	Priced       bool    // faux : modèle distant absent de la grille, coût inconnu
}

// UsageGroup est le regroupement d'un total.
type UsageGroup string

// Regroupements possibles.
const (
	GroupConversation UsageGroup = "conversation"
	GroupDay          UsageGroup = "day"   // AAAA-MM-JJ, heure locale de l'échange
	GroupMonth        UsageGroup = "month" // AAAA-MM
	GroupProvider     UsageGroup = "provider"
	GroupModel        UsageGroup = "model"
	// GroupConversationModel groups by conversation, provider and model: Key
	// is the conversation ID, Provider and Model are set.
	GroupConversationModel UsageGroup = "conversation_model"
)

// UsageQuery sélectionne une période et un regroupement. Des bornes nulles ne
// limitent pas la période.
type UsageQuery struct {
	Group UsageGroup
	From  time.Time
	To    time.Time
}

// UsageTotal est la consommation d'un groupe.
type UsageTotal struct {
	Key string
	// Provider and Model are set only for GroupConversationModel.
	Provider     string
	Model        string
	InputTokens  int
	OutputTokens int
	Cost         float64
	Unpriced     int // échanges dont le coût est inconnu
}
