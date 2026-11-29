package ports

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"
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
	// ContaminatedGrants are the tools the user trusts even in a
	// contaminated conversation (ADR 0079): a call of one that resolves to
	// confirm runs without asking, in every conversation.
	ContaminatedGrants []Grant
	AllowedFolders     []string
	Notifications      NotificationSettings
	Budget             *BudgetConfig
	// Pricing is the model price grid, editable by
	// the user: prices change.
	Pricing []PriceRule
	// Language is the interface language override: "" follows the system
	// language, otherwise a supported locale ("en", "fr").
	Language string
	// ExplainCommands: a model summarizes, in one or two sentences, the
	// command or script a confirmation shows. Nil is on.
	ExplainCommands *bool
	// MCPServers are the MCP servers the user declared, in their order.
	MCPServers []MCPServerConfig
	// Attachments are the limits on the files attached to a message.
	Attachments AttachmentLimits
	// Knowledge is the semantic search: what is indexed, and by which
	// embedder (E16).
	Knowledge KnowledgeSettings
	// Documents is the routing of document analysis (E38-9): the ordered
	// modules of each document type and the consents to remote modules.
	Documents DocumentAnalysisSettings
	// Transcription is the local speech-to-text: the language and the size
	// of the model (E17-12).
	Transcription TranscriptionSettings
	// Toolkit is the endpoint of the Kleia toolkit (ADR 0065), which the
	// capabilities may choose.
	Toolkit ToolkitSettings
	// Setup is the setup wizard of the first launch (E38-15): whether the
	// user went through it.
	Setup SetupSettings
	// Incognito is the configuration of the incognito mode (E15): what it
	// disables once the user turns it on.
	Incognito IncognitoSettings
	// Contamination is what marks a conversation as contaminated and whether
	// a contaminated conversation still offers "for this session" (ADR 0048).
	Contamination ContaminationSettings
	// SubAgents is how many sub-agents work at once in a conversation
	// (E37-3).
	SubAgents SubAgentSettings
	// SafeMode flags a fallback configuration: the file was
	// invalid, nothing is enabled and everything needs confirmation.
	SafeMode bool
}

// ExplainsCommands tells whether a confirmation's command is summarized by a
// model: on unless the user turned it off.
func (s Settings) ExplainsCommands() bool {
	return s.ExplainCommands == nil || *s.ExplainCommands
}

// Clone returns a deep copy: the loaded configuration is frozen, so
// changing the copy does not touch it.
func (s Settings) Clone() Settings {
	out := s
	if s.ExplainCommands != nil {
		on := *s.ExplainCommands
		out.ExplainCommands = &on
	}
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
	out.Permissions = nil
	if len(s.Permissions) > 0 {
		out.Permissions = ClonePermissions(s.Permissions)
	}
	out.ContaminatedGrants = CloneGrants(s.ContaminatedGrants)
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
	out.SubAgents.Agents = maps.Clone(s.SubAgents.Agents)
	out.Knowledge.Scopes = cloneScopes(s.Knowledge.Scopes)
	out.Knowledge.EmailAttachments.Types = slices.Clone(s.Knowledge.EmailAttachments.Types) // nil is the default
	out.Documents = s.Documents.Clone()
	out.Contamination.Ignored = append([]TaintSource(nil), s.Contamination.Ignored...)
	out.Contamination.Exceptions = append([]string(nil), s.Contamination.Exceptions...)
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
	// (LM Studio...): zero cost. A loopback address is always local. It
	// says nothing of where the content goes: see Trusted.
	Local bool
	// Trusted marks a provider the user trusts with their content, as if
	// it ran on this computer: no consent is asked before sending to it
	// (LeavesMachine, ADR 0057).
	Trusted bool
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
// a validation level. Constraints, when set, bound what the tool may touch
// at that level (ADR 0079).
type PermissionRule struct {
	Pattern     string
	Level       PermissionLevel
	Constraints *Constraints // nil: none
}

// Constraints bound what a tool may touch at its rule's level (ADR 0079).
// A kind with no entry does not constrain; a kind the tool does not declare
// (command.Targeter) does not apply to it.
type Constraints struct {
	// Folders are absolute roots: every path of a files tool's call is one
	// of them or lies inside one, path element by path element.
	Folders []string
	// Accounts are the ids of the email accounts an email tool may use.
	Accounts []string
	// Recipients are the addresses email.send may write to: an exact
	// address, or "@domain" for every address of that domain (not its
	// subdomains); case-insensitive.
	Recipients []string
	// Outside is the level of a call outside the constraints: confirm
	// (the default) or forbidden.
	Outside PermissionLevel
}

// Clone returns a copy that shares no slice with c; nil stays nil.
func (c *Constraints) Clone() *Constraints {
	if c == nil {
		return nil
	}
	out := *c
	out.Folders = slices.Clone(c.Folders)
	out.Accounts = slices.Clone(c.Accounts)
	out.Recipients = slices.Clone(c.Recipients)
	return &out
}

// ClonePermissions returns a copy of rules that shares nothing with them,
// constraints included; nil stays nil.
func ClonePermissions(rules []PermissionRule) []PermissionRule {
	if rules == nil {
		return nil
	}
	out := make([]PermissionRule, len(rules))
	for i, r := range rules {
		r.Constraints = r.Constraints.Clone()
		out[i] = r
	}
	return out
}

// Grant is the dedicated permission of a tool in contaminated
// conversations (ADR 0079): not a rule, it skips the question of a call
// that resolves to confirm. It never applies to a forbidden tool nor to a
// once-only one.
type Grant struct {
	// Tool is an exact tool name, never a pattern.
	Tool string
	// Constraints bound the calls it covers; nil: every call of the tool.
	Constraints *Constraints
}

// CloneGrants returns a copy of grants that shares nothing with them.
func CloneGrants(grants []Grant) []Grant {
	if grants == nil {
		return nil
	}
	out := make([]Grant, len(grants))
	for i, g := range grants {
		g.Constraints = g.Constraints.Clone()
		out[i] = g
	}
	return out
}

// Targets are what one tool call touches, as its handler tells it from the
// prepared arguments (command.Targeter, ADR 0079). A nil kind is one the
// tool does not declare: no constraint of that kind applies to it. A kind
// declared but empty touches nothing of that kind.
type Targets struct {
	// Folders are the paths the call reads or writes, resolved absolute
	// and cleaned the way the handler resolves them.
	Folders []string
	// Accounts are the ids of the email accounts the call uses, the
	// default one resolved.
	Accounts []string
	// Recipients are every to, cc and bcc address of an email to send.
	Recipients []string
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
// (claude-*) or "*". CacheReadPerM and CacheWritePerM price the input tokens
// read from and written to the prompt cache; zero: billed as InputPerM.
type PriceRule struct {
	Provider       string
	Model          string
	InputPerM      float64
	OutputPerM     float64
	CacheReadPerM  float64
	CacheWritePerM float64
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

// CapabilityChoice is the provider the user chose for a capability
// (transcription, embedding, vector_store; ADR 0057). Provider is the id
// of an entry of Settings.Providers, for a model provider or the Kleia
// toolkit (the entry of kind "kleia"), or the endpoint kind for a service
// that serves no model ("qdrant"). Model is the provider's model, "" for
// its default. An empty Provider means no provider is chosen: the
// capability is not configured and answers "<capability>.not_configured",
// never a hidden default. The one exception is vector_store, whose empty
// choice is the local SQLite index. Until a capability's embedded runtime
// is removed, its empty choice still means that runtime (ADR 0057, the
// transition; embedding has none since E38-17). Each capability's settings
// embed it next to their own typed options;
// document_analysis does not, its setting being a routing table of module
// ids.
type CapabilityChoice struct {
	Provider string
	Model    string
}

// Chosen tells whether a provider is chosen. A model alone is no choice.
func (c CapabilityChoice) Chosen() bool { return c.Provider != "" }

// KnowledgeSettings is the semantic search of the user (E16). Nothing is
// indexed but the sources the user chose, in named scopes (ADR 0064).
type KnowledgeSettings struct {
	// Scopes are the user's named scopes; what is indexed is the union of
	// their sources. A valid configuration has at least the default one.
	Scopes []KnowledgeScope
	// DefaultScope is the id of the scope a search runs in when nothing
	// chooses another; it cannot be deleted.
	DefaultScope string
	// Embedder is the chosen embedder; the zero value is none: the
	// semantic search answers "embedding.not_configured" (E38-17).
	Embedder KnowledgeEmbedder
	// Store is where the index lives; the zero value is the local SQLite
	// index (E38-12).
	Store KnowledgeStore
	// MaxDocumentBytes and MaxExtractedTextBytes are the limits of a
	// document of an indexed folder, on its file and on its extracted text
	// (ADR 0066); zero is the indexer's default (32 MiB, 4 MiB).
	MaxDocumentBytes      int64
	MaxExtractedTextBytes int64
	// EmailAttachments bound the attachments of the indexed mail (ADR
	// 0068 § Attachments); the zero value is the default.
	EmailAttachments KnowledgeAttachmentLimits
}

// KnowledgeAttachmentLimits bound the attachments of the indexed mail: an
// attachment over MaxBytes, or of a type not among Types, is never
// downloaded. Zero MaxBytes is DefaultAttachmentMaxBytes, nil Types
// KnowledgeIndexedTypes.
type KnowledgeAttachmentLimits struct {
	MaxBytes int64
	// Types are extensions, lowercase and without their dot ("pdf").
	Types []string
}

// DefaultAttachmentMaxBytes is the default size limit of an attachment of
// the indexed mail.
const DefaultAttachmentMaxBytes = 10 << 20

// WithDefaults is the limits with their defaults in place of zero values.
func (l KnowledgeAttachmentLimits) WithDefaults() KnowledgeAttachmentLimits {
	if l.MaxBytes <= 0 {
		l.MaxBytes = DefaultAttachmentMaxBytes
	}
	if l.Types == nil {
		l.Types = KnowledgeIndexedTypes()
	}
	return l
}

// KnowledgeScope is a named set of typed sources (ADR 0064). Only the user
// edits it; the model never reads it.
type KnowledgeScope struct {
	// ID is stable, written by Kleia; Name is the user's.
	ID   string
	Name string
	// Sources are what the scope holds, each with its rules.
	Sources []KnowledgeScopeSource
}

// KnowledgeScopeSource is a source of a scope: a kind (KnowledgeFile…), a
// reference within the kind (an absolute path for a file, an account id
// for an email, a contact or an event, none for notes, conversations and
// memory), and its rules. A chunk is in the source when it meets at least
// one include rule of each dimension the source includes on, and no
// exclude rule; with no include rule, the whole reference.
type KnowledgeScopeSource struct {
	Kind    string
	Ref     string
	Include []KnowledgeRule
	Exclude []KnowledgeRule
}

// KnowledgeRule is a rule of a source: a dimension (RulePath…) and a value.
type KnowledgeRule struct {
	Dimension string
	Value     string
}

// Dimensions of the rules of a scope's source (ADR 0064).
const (
	// RulePath is a file or folder inside a file source's folder.
	RulePath = "path"
	// RuleFolder is a mail folder, a calendar, a notes folder.
	RuleFolder = "folder"
	// RuleSender is an email's sender address.
	RuleSender = "sender"
	// RuleSince is a date, YYYY-MM-DD: the content dated that day or later.
	RuleSince = "since"
	// RuleGroup is a group of a contact source, by its reference
	// ("<account>[.<stamp>]:<group id>", ADR 0081).
	RuleGroup = "group"
	// RuleContact is a contact, by its reference, on an email source: it
	// stands for every address of the contact, as sender rules (ADR 0081).
	RuleContact = "contact"
	// RuleContactGroup is a group of contacts, by its reference, on an
	// email source: every address of every contact of the group.
	RuleContactGroup = "contact_group"
)

// cloneScopes returns a deep copy of the scopes.
func cloneScopes(in []KnowledgeScope) []KnowledgeScope {
	if in == nil {
		return nil
	}
	out := make([]KnowledgeScope, len(in))
	for i, s := range in {
		out[i] = KnowledgeScope{ID: s.ID, Name: s.Name}
		if s.Sources != nil {
			out[i].Sources = make([]KnowledgeScopeSource, len(s.Sources))
			for j, src := range s.Sources {
				out[i].Sources[j] = KnowledgeScopeSource{
					Kind: src.Kind, Ref: src.Ref,
					Include: append([]KnowledgeRule(nil), src.Include...),
					Exclude: append([]KnowledgeRule(nil), src.Exclude...),
				}
			}
		}
	}
	return out
}

// KnowledgeEmbedder is the embedder of the semantic search, the choice of
// the embedding capability (ADR 0057): an embedding model of a provider of
// the settings (or of the Kleia toolkit) and the size of its vectors. With
// no provider, no embedder is chosen.
type KnowledgeEmbedder struct {
	CapabilityChoice
	Dimensions int
	// ConsentedAt is when the user consented to send the indexed content to
	// the chosen provider, a remote one; zero for a local provider. It is
	// kept while the same provider and model stay chosen.
	ConsentedAt time.Time
}

// KnowledgeStoreQdrant is the endpoint kind of a Qdrant vector store.
const KnowledgeStoreQdrant = "qdrant"

// KnowledgeStore is the vector store of the semantic search, the choice of
// the vector_store capability (ADR 0057, 0058): with no provider, the local
// SQLite index (the exception of ADR 0057); with the provider
// KnowledgeStoreQdrant, a Qdrant server. Model is unused.
type KnowledgeStore struct {
	CapabilityChoice
	// URL is the server's address, http or https.
	URL string
	// APIKey is the keychain reference of the server's key; empty for a
	// server without one. It is kept when the user switches back to the
	// local index.
	APIKey SecretRef
	// APIKeyFor is the address the key was typed for; the key is sent to
	// that host only. Empty: typed before any address, bound by the next
	// one chosen.
	APIKeyFor string
	// Collection is the collection's name; empty is the default, "kleia".
	Collection string
	// Trusted: the user marked the server as theirs; no consent is asked.
	Trusted bool
	// ConsentedAt is when the user consented to send the indexed content to
	// a server on another computer; zero when it needs none. It is kept
	// while the same kind, address and collection stay chosen.
	ConsentedAt time.Time
}

// Local tells whether the local SQLite index is chosen.
func (s KnowledgeStore) Local() bool { return !s.Chosen() }

// ToolkitConsentMissing tells whether the Kleia toolkit's index is chosen
// and may not be used: the indexed content would leave the computer for
// the toolkit t, and no consent is recorded (E45-5).
func (s KnowledgeStore) ToolkitConsentMissing(t ToolkitSettings) bool {
	return s.Provider == KleiaToolkit && t.LeavesMachine() && s.ConsentedAt.IsZero()
}

// KeyFits tells whether the saved key may be sent to rawURL: the key was
// typed for the same host (and port, SameHost), or before any address.
func (s KnowledgeStore) KeyFits(rawURL string) bool {
	return s.APIKeyFor == "" || SameHost(s.APIKeyFor, rawURL)
}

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

// TaintSource is the family of untrusted content a tool can bring into a
// conversation (ADR 0048). A tool declares it with its effects.
type TaintSource string

// Known taint sources.
const (
	SourceWebSearch      TaintSource = "web_search"
	SourceWebPage        TaintSource = "web_page"
	SourceMCP            TaintSource = "mcp"
	SourcePlugin         TaintSource = "plugin"
	SourceEmail          TaintSource = "email"
	SourceKnowledge      TaintSource = "knowledge"
	SourceDownloadedFile TaintSource = "downloaded_file"
	SourceImportedSkill  TaintSource = "imported_skill"
	// SourceCLI is what an installed program prints (E13-1, ADR 0053).
	SourceCLI TaintSource = "cli"
	// SourceCalendar is what the calendar's events hold (E29-5, ADR 0080).
	SourceCalendar TaintSource = "calendar"
	// SourceContacts is what the contacts hold (E28-5, ADR 0081).
	SourceContacts TaintSource = "contacts"
)

// TaintSources lists the known taint sources, in the order of the settings.
func TaintSources() []TaintSource {
	return []TaintSource{
		SourceWebSearch, SourceWebPage, SourceMCP, SourcePlugin,
		SourceEmail, SourceCalendar, SourceContacts, SourceKnowledge, SourceDownloadedFile, SourceImportedSkill,
		SourceCLI,
	}
}

// DefaultSubAgentsParallel is the number of sub-agents at once in a
// conversation the user never changed.
const DefaultSubAgentsParallel = 3

// MaxSubAgentsParallel is the most sub-agents the user lets work at once in
// a conversation.
const MaxSubAgentsParallel = 8

// SubAgentSettings is the Sub-agents section of the settings (E37-3).
type SubAgentSettings struct {
	// MaxParallel is how many sub-agents work at the same moment in a
	// conversation, 1 to MaxSubAgentsParallel; DefaultSubAgentsParallel
	// unless the user chose.
	MaxParallel int
	// Agents are the user's switches of the agents of the catalog (E39-2),
	// name → enabled: an agent absent is on. A name outside the catalog is
	// kept as it is and has no effect.
	Agents map[string]bool
}

// ContaminationSettings say what contaminates a conversation (ADR 0048).
// The zero value is the default: every source contaminates, no exception,
// and a contaminated conversation still offers "for this session" behind a
// warning. An ignored source or an exception never stops the content from
// being presented to the model as external: it only spares the conversation
// the contaminated mark.
type ContaminationSettings struct {
	// Ignored are the sources whose results no longer contaminate.
	Ignored []TaintSource
	// Exceptions are tool patterns (files.read, or notion.* for every tool of an MCP server) whose results
	// never contaminate, whatever their source.
	Exceptions []string
	// StrictSession restores the strict rule: a contaminated conversation
	// offers "once" only, and no session grant applies in it.
	StrictSession bool
}

// DefaultTranscriptionMaxUploadMiB is the upload limit of a transcription
// provider when the settings set none: OpenAI's, 25 MiB.
const DefaultTranscriptionMaxUploadMiB = 25

// TranscriptionSettings is the transcription of audio and video (E17): the
// provider chosen for it (E38-3, ADR 0057), shared by the attachments and
// the dictation; with no choice, transcription is not configured
// (transcription.not_configured, E38-16). It holds values only: copying
// it copies it.
type TranscriptionSettings struct {
	CapabilityChoice
	// Language is an ISO 639-1 code ("fr"); "" detects the language.
	Language string
	// ConsentedAt is when the user consented to send their recordings to
	// the chosen provider, one the sound leaves the computer for; zero
	// otherwise. It is kept while the same provider and model stay chosen,
	// at the same address.
	ConsentedAt time.Time
	// ConsentedTo is the provider's base URL the consent was given for: a
	// consent holds for that address only.
	ConsentedTo string
	// MaxUploadMiB is the upload limit of the chosen provider; zero is
	// DefaultTranscriptionMaxUploadMiB.
	MaxUploadMiB int
}

// ConsentMissing tells whether sending recordings to baseURL (the chosen
// provider's, or the Kleia toolkit's BaseURL()) needs a consent the
// settings do not hold: the sound leaves the computer (LeavesMachine) and
// no consent was given, or one was given for another address.
func (t TranscriptionSettings) ConsentMissing(baseURL string, trusted bool) bool {
	return LeavesMachine(baseURL, trusted) && (t.ConsentedAt.IsZero() || t.ConsentedTo != baseURL)
}

// UploadLimitMiB is the upload limit of the chosen provider, in MiB.
func (t TranscriptionSettings) UploadLimitMiB() int {
	if t.MaxUploadMiB <= 0 {
		return DefaultTranscriptionMaxUploadMiB
	}
	return t.MaxUploadMiB
}
