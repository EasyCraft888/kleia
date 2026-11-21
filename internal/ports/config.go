package ports

import (
	"context"
	"encoding/json"
)

// Config est le port de configuration : chargement et surveillance, pour
// détecter les modifications faites hors de l'application.
type Config interface {
	Load(ctx context.Context) (Settings, error)
	Watch(ctx context.Context) (<-chan ConfigChange, error)
}

// Settings est la configuration de l'utilisateur. Lecture seule pour le
// domaine : chargée, validée puis figée.
type Settings struct {
	Providers      []ProviderConfig
	DefaultModel   string
	Modules        map[string]ModuleConfig
	Plugins        map[string]PluginConfig
	Permissions    []PermissionRule
	AllowedFolders []string
	Notifications  NotificationSettings
	Budget         *BudgetConfig
}

// ProviderConfig décrit un fournisseur de modèles. La clé n'y figure jamais :
// seulement sa référence dans le coffre-fort.
type ProviderConfig struct {
	ID      string
	Kind    string // anthropic, openai
	BaseURL string
	APIKey  SecretRef
	Models  []string
}

// ModuleConfig est la configuration d'un module intégré.
type ModuleConfig struct {
	Enabled bool
	Config  json.RawMessage
}

// PluginConfig est la configuration d'un plugin installé.
type PluginConfig struct {
	Enabled      bool
	Config       json.RawMessage
	Capabilities []string // capacités acceptées par l'utilisateur
}

// PermissionLevel est le niveau de validation d'un outil. Seul l'utilisateur
// le fixe.
type PermissionLevel string

// Niveaux de validation possibles.
const (
	LevelAuto      PermissionLevel = "auto"
	LevelConfirm   PermissionLevel = "confirm"
	LevelForbidden PermissionLevel = "forbidden"
)

// PermissionRule associe un outil (files.delete) ou un motif (files.*, *) à
// un niveau de validation.
type PermissionRule struct {
	Pattern string
	Level   PermissionLevel
}

// NotificationSettings règle les notifications.
type NotificationSettings struct {
	Native  bool
	Sources map[string]bool // source → activée
}

// BudgetConfig fixe un budget mensuel de consommation.
type BudgetConfig struct {
	MonthlyLimit float64
	Currency     string
}

// ConfigChange signale une nouvelle version de la configuration. External
// indique une modification faite hors de l'application, jamais appliquée
// sans confirmation.
type ConfigChange struct {
	Previous Settings
	Current  Settings
	External bool
}
