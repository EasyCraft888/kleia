package ports

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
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
	Providers    []ProviderConfig
	DefaultModel string
	Modules      map[string]ModuleConfig
	Plugins      map[string]PluginConfig
	// TrustedPluginKeys lists the standard base64 public keys the user
	// trusts for every plugin. Comparison is by decoded key bytes (ADR 0035).
	TrustedPluginKeys []string
	Permissions       []PermissionRule
	AllowedFolders    []string
	Notifications     NotificationSettings
	Budget            *BudgetConfig
	// Pricing est la grille de prix des modèles, modifiable par
	// l'utilisateur : les tarifs changent.
	Pricing []PriceRule
	// Language is the interface language override: "" follows the system
	// language, otherwise a supported locale ("en", "fr").
	Language string
	// MCPServers are the MCP servers the user declared, in their order.
	MCPServers []MCPServerConfig
	// Attachments are the limits on the files attached to a message.
	Attachments AttachmentLimits
	// Knowledge is the semantic search: what is indexed, and by which
	// embedder (E16).
	Knowledge KnowledgeSettings
	// Transcription is the local speech-to-text: the language and the size
	// of the model (E17-12).
	Transcription TranscriptionSettings
	// Incognito is the configuration of the incognito mode (E15): what it
	// disables once the user turns it on.
	Incognito IncognitoSettings
	// SafeMode indique une configuration de secours : le fichier était
	// invalide, rien n'est activé et tout est à confirmer.
	SafeMode bool
}

// Clone renvoie une copie profonde : la configuration chargée est figée, une
// modification de la copie ne la touche pas.
func (s Settings) Clone() Settings {
	out := s
	out.Providers = make([]ProviderConfig, len(s.Providers))
	for i, p := range s.Providers {
		p.Models = append([]string(nil), p.Models...)
		p.NativeAttachments = slices.Clone(p.NativeAttachments) // nil and empty differ
		out.Providers[i] = p
	}
	out.Modules = make(map[string]ModuleConfig, len(s.Modules))
	for k, m := range s.Modules {
		m.Config = append(json.RawMessage(nil), m.Config...)
		if m.Accounts != nil {
			accounts := make(map[string]AccountConfig, len(m.Accounts))
			for id, a := range m.Accounts {
				a.Config = append(json.RawMessage(nil), a.Config...)
				accounts[id] = a
			}
			m.Accounts = accounts
		}
		out.Modules[k] = m
	}
	out.Plugins = make(map[string]PluginConfig, len(s.Plugins))
	for k, p := range s.Plugins {
		p.Config = append(json.RawMessage(nil), p.Config...)
		p.Capabilities = append([]string(nil), p.Capabilities...)
		p.AcceptedKey = strings.Clone(p.AcceptedKey)
		out.Plugins[k] = p
	}
	out.TrustedPluginKeys = append([]string(nil), s.TrustedPluginKeys...)
	out.Permissions = append([]PermissionRule(nil), s.Permissions...)
	out.AllowedFolders = append([]string(nil), s.AllowedFolders...)
	out.Notifications.Sources = make(map[string]bool, len(s.Notifications.Sources))
	for k, v := range s.Notifications.Sources {
		out.Notifications.Sources[k] = v
	}
	if s.Budget != nil {
		b := *s.Budget
		out.Budget = &b
	}
	out.Pricing = append([]PriceRule(nil), s.Pricing...)
	out.Knowledge.Sources = append([]string(nil), s.Knowledge.Sources...)
	out.MCPServers = nil
	for _, m := range s.MCPServers {
		out.MCPServers = append(out.MCPServers, m.Clone())
	}
	return out
}

// ProviderConfig décrit un fournisseur de modèles. La clé n'y figure jamais :
// seulement sa référence dans le coffre-fort.
type ProviderConfig struct {
	ID      string
	Kind    string // anthropic, openai
	BaseURL string
	APIKey  SecretRef
	Models  []string
	// Local indique un modèle exécuté sur la machine ou le réseau local
	// (LM Studio…) : coût nul. Une adresse de bouclage est toujours locale.
	Local bool
	// NativeAttachments, when set, are the attachment kinds (image, pdf)
	// every model of the provider reads natively: it replaces what the
	// server reports, for the servers that report nothing (E17-3).
	NativeAttachments []AttachmentKind
}

// ModuleConfig est la configuration d'un module intégré.
type ModuleConfig struct {
	Enabled bool
	Config  json.RawMessage
	// Accounts are the module's accounts, by id (ADR 0019).
	Accounts map[string]AccountConfig
}

// AccountConfig is one account of a module (ADR 0019): its kind, and its
// configuration as validated against the kind's schema. Secret fields are
// never in it.
type AccountConfig struct {
	Kind string
	// Stamp tells this account apart from an earlier one of the same id: it
	// is set when the settings add the account and kept on update; an
	// account written by hand has none (ADR 0019).
	Stamp  string
	Config json.RawMessage
}

// PluginConfig est la configuration d'un plugin installé.
type PluginConfig struct {
	Enabled      bool
	Config       json.RawMessage
	Capabilities []string // capacités acceptées par l'utilisateur
	// AcceptedKey is the standard base64 of the public key the user accepted
	// for this plugin. Empty means it was not accepted. It sits beside
	// Capabilities, not inside Config (ADR 0032).
	AcceptedKey string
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

// PriceRule donne le prix d'un modèle, en unités de la devise du budget par
// million de tokens. Model vaut un nom exact, un préfixe suivi de « * »
// (claude-*) ou « * ».
type PriceRule struct {
	Provider   string
	Model      string
	InputPerM  float64
	OutputPerM float64
}

// ConfigChange signale une nouvelle version de la configuration. External
// indique une modification faite hors de l'application, jamais appliquée
// sans confirmation.
type ConfigChange struct {
	Previous Settings
	Current  Settings
	External bool
	Diff     string   // différences du fichier, à montrer à l'utilisateur
	Problems []string // fichier modifié invalide : la modification ne peut pas être appliquée
}

// KnowledgeSettings is the semantic search of the user (E16). Nothing is
// indexed but the sources the user chose.
type KnowledgeSettings struct {
	// Sources are the absolute paths of the files and folders to index.
	Sources []string
	// Embedder is the chosen embedder; the zero value is the local one.
	Embedder KnowledgeEmbedder
	// IdleSeconds is the idle delay of the local engine; zero is the
	// default (one minute).
	IdleSeconds int
}

// KnowledgeEmbedder is the embedder of the semantic search: an embedding
// model of a provider of the settings, or, with no provider, the local one.
type KnowledgeEmbedder struct {
	Provider   string
	Model      string
	Dimensions int
}

// Local tells whether the local embedder is chosen.
func (e KnowledgeEmbedder) Local() bool { return e.Provider == "" }

// IncognitoSettings are the three independent switches of the incognito
// mode (ADR 0036). Each one means "incognito disables this": with the mode
// on, an enabled switch suspends the recording of its layer. The zero value
// disables nothing; the default of the settings is all three enabled.
type IncognitoSettings struct {
	// AuditLog suspends the writing of the audit journal.
	AuditLog bool
	// History suspends the persistence of conversations.
	History bool
	// Logs suspends the application log, file and console.
	Logs bool
}

// DefaultTranscriptionModelSize is the speech model used when the user chose
// none.
const DefaultTranscriptionModelSize = "small"

// TranscriptionModelSizes are the sizes of speech model Kleia knows, from
// the lightest to the most accurate.
func TranscriptionModelSizes() []string { return []string{"base", "small", "medium"} }

// TranscriptionSettings is the local transcription of audio and video (E17).
// It holds values only: copying it copies it.
type TranscriptionSettings struct {
	// Language is an ISO 639-1 code ("fr"); "" detects the language.
	Language string
	// ModelSize is one of TranscriptionModelSizes; "small" by default.
	ModelSize string
}
