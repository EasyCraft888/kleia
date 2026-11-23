package ports

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

// Config is the configuration port: loading and watching, to
// detect changes made outside the application.
type Config interface {
	Load(ctx context.Context) (Settings, error)
	Watch(ctx context.Context) (<-chan ConfigChange, error)
}

// Settings is the user's configuration. Read-only for the
// domain: loaded, validated, then frozen.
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
	// Pricing is the model price grid, editable by
	// the user: prices change.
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
	// Lock holds the one setting of the local lock (ADR 0042): the decline.
	// The passphrase and the factors live in the keychain only.
	Lock LockSettings
	// SafeMode flags a fallback configuration: the file was
	// invalid, nothing is enabled and everything needs confirmation.
	SafeMode bool
}

// Clone returns a deep copy: the loaded configuration is frozen, so
// changing the copy does not touch it.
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

// ProviderConfig describes a model provider. The key never appears in it:
// only its reference in the vault.
type ProviderConfig struct {
	ID      string
	Kind    string // anthropic, openai
	BaseURL string
	APIKey  SecretRef
	Models  []string
	// Local flags a model run on the machine or the local network
	// (LM Studio...): zero cost. A loopback address is always local.
	Local bool
	// NativeAttachments, when set, are the attachment kinds (image, pdf)
	// every model of the provider reads natively: it replaces what the
	// server reports, for the servers that report nothing (E17-3).
	NativeAttachments []AttachmentKind
}

// ModuleConfig is the configuration of a built-in module.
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

// PluginConfig is the configuration of an installed plugin.
type PluginConfig struct {
	Enabled      bool
	Config       json.RawMessage
	Capabilities []string // capabilities accepted by the user
	// AcceptedKey is the standard base64 of the public key the user accepted
	// for this plugin. Empty means it was not accepted. It sits beside
	// Capabilities, not inside Config (ADR 0032).
	AcceptedKey string
}

// PermissionLevel is the validation level of a tool. Only the user
// sets it.
type PermissionLevel string

// Possible validation levels.
const (
	LevelAuto      PermissionLevel = "auto"
	LevelConfirm   PermissionLevel = "confirm"
	LevelForbidden PermissionLevel = "forbidden"
)

// PermissionRule maps a tool (files.delete) or a pattern (files.*, *) to
// a validation level.
type PermissionRule struct {
	Pattern string
	Level   PermissionLevel
}

// NotificationSettings configures notifications.
type NotificationSettings struct {
	Native  bool
	Sources map[string]bool // source -> enabled
}

// BudgetConfig sets a monthly consumption budget.
type BudgetConfig struct {
	MonthlyLimit float64
	Currency     string
}

// PriceRule gives the price of a model, in units of the budget currency per
// million tokens. Model is an exact name, a prefix followed by "*"
// (claude-*) or "*".
type PriceRule struct {
	Provider   string
	Model      string
	InputPerM  float64
	OutputPerM float64
}

// ConfigChange signals a new version of the configuration. External
// flags a change made outside the application, never applied
// without confirmation.
type ConfigChange struct {
	Previous Settings
	Current  Settings
	External bool
	Diff     string   // file differences, to show to the user
	Problems []string // the modified file is invalid: the change cannot be applied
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

// LockSettings is what the settings hold of the local lock (ADR 0042).
type LockSettings struct {
	// Declined: the owner chose to leave this Kleia unlocked; the question
	// is not asked again. A verifier in the keychain wins over it.
	Declined bool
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
