// Package yamlconfig implements the Config port with a YAML file placed in
// the user's configuration folder (os.UserConfigDir).
//
// The file is read strictly (unknown key = error) then validated. An
// invalid file does not prevent startup: Load returns a fallback
// configuration (safe mode) along with an InvalidError that explains each
// problem. The loaded configuration is frozen: Load always returns a
// copie.
package yamlconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/ports"
)

// Version is the version of the file format.
const Version = 1

var (
	// plainKey spots an API key written in plain text in the file.
	plainKey = regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{16,}|sk_[A-Za-z0-9]{16,}|AIza[A-Za-z0-9_-]{30,})`)
)

// InvalidError describes an invalid configuration file. It does not contain
// the value of a secret, ever.
type InvalidError struct {
	Path     string
	Problems []string
}

func (invalid *InvalidError) Error() string {
	return fmt.Sprintf("invalid configuration (%s):\n- %s", invalid.Path, strings.Join(invalid.Problems, "\n- "))
}

// ErrNoPendingChange is returned by Approve and Reject without a pending
// attente.
var ErrNoPendingChange = errors.New("yamlconfig: no pending external change")

// DefaultPollInterval is the file watching interval.
const DefaultPollInterval = 2 * time.Second

// Store reads and writes the configuration.
//
// Next to the file, a snapshot keeps the last approved version,
// that is, written by the application (Save) or confirmed by the user
// (Approve). A change made outside the application is never
// applied silently: the approved version stays in force, and the
// change awaits confirmation (Pending, Watch).
type Store struct {
	path     string
	snapshot string
	interval time.Duration

	mu       sync.Mutex
	last     ports.Settings
	approved []byte // contenu approved content; nil: none
	pending  *ports.ConfigChange
	proposed []byte   // content of the pending file
	retired  []string // retired keys the approved version still holds
}

// New creates a Store for the given file (appdirs.Dirs.ConfigFile()).
// The approved snapshot is stored next to it, in the protected area.
func New(path string) *Store {
	return &Store{path: path, snapshot: path + ".approved", interval: DefaultPollInterval}
}

// SetPollInterval sets the watching interval (before Watch).
func (store *Store) SetPollInterval(interval time.Duration) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.interval = interval
}

// Path returns the path of the file.
func (store *Store) Path() string { return store.path }

// Defaults returns the configuration of a first install: no
// provider, everything is to be confirmed.
func Defaults() ports.Settings {
	return ports.Settings{
		Modules: map[string]ports.ModuleConfig{},
		// Allowed by default, created on first use (ADR 0088).
		ArtifactsFolder: appdirs.ArtifactsFolder(),
		Notifications:   ports.NotificationSettings{Native: true, Sources: map[string]bool{}},
		Incognito:       ports.IncognitoSettings{AuditLog: true, History: true, Logs: true},
		Attachments:     attachment.DefaultLimits(),
		SubAgents:       ports.SubAgentSettings{MaxParallel: ports.DefaultSubAgentsParallel},
		Knowledge:       ports.KnowledgeSettings{Scopes: []ports.KnowledgeScope{scope.Default(nil)}, DefaultScope: scope.DefaultID},
	}
}

// SafeSettings returns the safe-mode configuration: nothing enabled, no
// allowed folder, everything to be confirmed, native notifications off.
func SafeSettings() ports.Settings {
	settings := Defaults()
	settings.Notifications.Native = false
	// No folder at all, not even the artifacts folder.
	settings.ArtifactsFolder = ""
	settings.SafeMode = true
	return settings
}

func readOptional(path string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // path set by the core (appdirs), never by the agent
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return data, nil
}

// Load implements ports.Config. It returns the approved version; an
// external change is put on hold (Pending) without being applied.
// Without a valid approved version and with an invalid file, Load returns the
// safe-mode configuration and an *InvalidError.
func (store *Store) Load(_ context.Context) (ports.Settings, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	approved, err := readOptional(store.snapshot)
	if err != nil {
		return store.keep(SafeSettings()), &InvalidError{Path: store.snapshot, Problems: []string{err.Error()}}
	}
	current, err := readOptional(store.path)
	if err != nil {
		return store.keep(SafeSettings()), &InvalidError{Path: store.path, Problems: []string{err.Error()}}
	}
	store.approved, store.retired = approved, nil
	base := Defaults()
	if approved != nil {
		parsed, retired, problems := parse(approved)
		if len(problems) > 0 {
			return store.keep(SafeSettings()), &InvalidError{Path: store.snapshot, Problems: problems}
		}
		base, store.retired = parsed, retired
	}
	store.keep(base)
	store.pending, store.proposed = nil, nil
	if bytes.Equal(current, approved) {
		return base.Clone(), nil
	}
	change := store.change(current)
	store.pending, store.proposed = &change, current
	if approved == nil && len(change.Problems) > 0 {
		// First start with an invalid file: safe mode.
		return store.keep(SafeSettings()), &InvalidError{Path: store.path, Problems: change.Problems}
	}
	return base.Clone(), nil
}

func (store *Store) change(current []byte) ports.ConfigChange {
	change := ports.ConfigChange{
		Previous: store.last.Clone(),
		External: true,
		Diff:     Diff(string(store.approved), string(current)),
	}
	if current == nil {
		change.Current = Defaults()
		return change
	}
	parsed, problems := Parse(current)
	change.Current, change.Problems = parsed, problems
	return change
}

func (store *Store) keep(settings ports.Settings) ports.Settings {
	store.last = settings.Clone()
	return settings.Clone()
}

// Current returns a copy of the configuration in force.
func (store *Store) Current() ports.Settings {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.last.Clone()
}

// Pending returns the external change awaiting confirmation.
func (store *Store) Pending() (ports.ConfigChange, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.pending == nil {
		return ports.ConfigChange{}, false
	}
	change := *store.pending
	change.Previous, change.Current = change.Previous.Clone(), change.Current.Clone()
	return change, true
}

// Approve applies the pending external change, after confirmation by
// the user. An invalid change cannot be applied.
func (store *Store) Approve() (ports.Settings, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.pending == nil {
		return ports.Settings{}, ErrNoPendingChange
	}
	if len(store.pending.Problems) > 0 {
		return ports.Settings{}, &InvalidError{Path: store.path, Problems: store.pending.Problems}
	}
	if store.proposed == nil {
		if err := os.Remove(store.snapshot); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return ports.Settings{}, fmt.Errorf("yamlconfig: %w", err)
		}
	} else if err := writeAtomic(store.snapshot, store.proposed); err != nil {
		return ports.Settings{}, err
	}
	store.approved = store.proposed
	settings := store.keep(store.pending.Current)
	store.pending, store.proposed = nil, nil
	return settings, nil
}

// Reject discards the external change: the file goes back to the
// approved version.
func (store *Store) Reject() error {
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.pending == nil {
		return ErrNoPendingChange
	}
	if store.approved == nil {
		if err := os.Remove(store.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("yamlconfig: %w", err)
		}
	} else if err := writeAtomic(store.path, store.approved); err != nil {
		return err
	}
	store.pending, store.proposed = nil, nil
	return nil
}

// DropRetired rewrites the file without the retired keys (ADR 0086) the
// approved version still held, and returns their names so the user is told
// once. It does nothing while an external change awaits confirmation: the
// file is then the user's to settle first.
func (store *Store) DropRetired() ([]string, error) {
	store.mu.Lock()
	retired, settings, waiting := store.retired, store.last.Clone(), store.pending != nil
	store.mu.Unlock()
	if len(retired) == 0 || waiting {
		return nil, nil
	}
	if err := store.Save(settings); err != nil {
		return nil, err
	}
	store.mu.Lock()
	store.retired = nil
	store.mu.Unlock()
	return retired, nil
}

// Save writes a configuration modified from the application (settings): the
// file and the approved version are updated together.
func (store *Store) Save(settings ports.Settings) error {
	data, err := Marshal(settings)
	if err != nil {
		return err
	}
	if _, problems := Parse(data); len(problems) > 0 {
		return &InvalidError{Path: store.path, Problems: problems}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := writeAtomic(store.path, data); err != nil {
		return err
	}
	if err := writeAtomic(store.snapshot, data); err != nil {
		return err
	}
	store.approved, store.pending, store.proposed = data, nil, nil
	store.keep(settings)
	return nil
}

// Watch implements ports.Config: it watches the file and reports each
// external change (not applied), including one found at startup.
func (store *Store) Watch(ctx context.Context) (<-chan ports.ConfigChange, error) {
	changes := make(chan ports.ConfigChange, 1)
	store.mu.Lock()
	seen, _ := readOptional(store.path)
	if store.pending != nil {
		changes <- *store.pending
	}
	interval := store.interval
	store.mu.Unlock()
	go func() {
		defer close(changes)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			current, err := readOptional(store.path)
			if err != nil || bytes.Equal(current, seen) {
				continue
			}
			seen = current
			store.mu.Lock()
			if bytes.Equal(current, store.approved) {
				store.pending, store.proposed = nil, nil
				store.mu.Unlock()
				continue
			}
			change := store.change(current)
			store.pending, store.proposed = &change, current
			store.mu.Unlock()
			select {
			case changes <- change:
			case <-ctx.Done():
				return
			}
		}
	}()
	return changes, nil
}

// writeAtomic writes a file by replacing it in one go.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("yamlconfig: %w", err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return fmt.Errorf("yamlconfig: %w", err)
	}
	defer func() { _ = os.Remove(temporary.Name()) }()
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("yamlconfig: %w", err)
	}
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("yamlconfig: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("yamlconfig: %w", err)
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return fmt.Errorf("yamlconfig: %w", err)
	}
	return nil
}

// File format.

type file struct {
	Version      int                   `yaml:"version"`
	DefaultModel string                `yaml:"default_model,omitempty"`
	Providers    []providerFile        `yaml:"providers,omitempty"`
	Modules      map[string]moduleFile `yaml:"modules,omitempty"`
	Permissions  []permissionFile      `yaml:"permissions,omitempty"`
	// ContaminatedGrants are the tools trusted even in a contaminated
	// conversation (ADR 0079).
	ContaminatedGrants []grantFile `yaml:"contaminated_grants,omitempty"`
	AllowedFolders     []string    `yaml:"allowed_folders,omitempty"`
	// ArtifactsFolder is the folder of the artifacts (ADR 0088); absent:
	// the default, Kleia in the Documents folder (appdirs.ArtifactsFolder).
	ArtifactsFolder string `yaml:"artifacts_folder,omitempty"`
	// PresentationTemplate is the user's default presentation template, a
	// .pptx or .potx (F7-10); absent: none.
	PresentationTemplate string             `yaml:"presentation_template,omitempty"`
	Notifications        *notificationsFile `yaml:"notifications,omitempty"`
	Budget               *budgetFile        `yaml:"budget,omitempty"`
	Pricing              []priceFile        `yaml:"pricing,omitempty"`
	Language             string             `yaml:"language,omitempty"`
	ExplainCommands      *bool              `yaml:"explain_commands,omitempty"`
	MCP                  *mcpFile           `yaml:"mcp,omitempty"`
	Attachments          *attachmentsFile   `yaml:"attachments,omitempty"`
	Knowledge            *knowledgeFile     `yaml:"knowledge,omitempty"`
	Documents            *documentsFile     `yaml:"documents,omitempty"`
	Transcription        *transcriptionFile `yaml:"transcription,omitempty"`
	Toolkit              *toolkitFile       `yaml:"toolkit,omitempty"`
	Setup                *setupFile         `yaml:"setup,omitempty"`
	Incognito            *incognitoFile     `yaml:"incognito,omitempty"`
	Contamination        *contaminationFile `yaml:"contamination,omitempty"`
	SubAgents            *subAgentsFile     `yaml:"subagents,omitempty"`
	LightModel           *lightModelFile    `yaml:"light_model,omitempty"`
}

type providerFile struct {
	ID      string   `yaml:"id"`
	Kind    string   `yaml:"kind"`
	BaseURL string   `yaml:"base_url,omitempty"`
	APIKey  string   `yaml:"api_key,omitempty"`
	Models  []string `yaml:"models,omitempty"`
	Local   bool     `yaml:"local,omitempty"`
	// Trusted: the content sent to the provider does not leave the
	// computer for the consent of ADR 0057 (E38-3).
	Trusted bool `yaml:"trusted,omitempty"`
	// NativeAttachments declares the attachment kinds (image, pdf) the
	// provider's models read natively, for a server that reports nothing.
	NativeAttachments *[]string `yaml:"native_attachments,omitempty"`
}

type moduleFile struct {
	Enabled  *bool                  `yaml:"enabled"`
	Config   map[string]any         `yaml:"config,omitempty"`
	Accounts map[string]accountFile `yaml:"accounts,omitempty"`
}

// accountFile is one account of a module (ADR 0019), validated against its
// kind by the module, not here.
type accountFile struct {
	Kind string `yaml:"kind"`
	// Stamp is generated by the settings when the account is added, never
	// written by hand (ADR 0019).
	Stamp  string         `yaml:"stamp,omitempty"`
	Config map[string]any `yaml:"config,omitempty"`
}

type permissionFile struct {
	Pattern     string           `yaml:"pattern"`
	Level       string           `yaml:"level"`
	Constraints *constraintsFile `yaml:"constraints,omitempty"`
}

// constraintsFile bounds what a rule's tool may touch (ADR 0079).
type constraintsFile struct {
	Folders    []string `yaml:"folders,omitempty"`
	Accounts   []string `yaml:"accounts,omitempty"`
	Recipients []string `yaml:"recipients,omitempty"`
	Domains    []string `yaml:"domains,omitempty"`
	Outside    string   `yaml:"outside,omitempty"`
}

func (constraints *constraintsFile) constraints() *ports.Constraints {
	if constraints == nil {
		return nil
	}
	return &ports.Constraints{Folders: constraints.Folders, Accounts: constraints.Accounts, Recipients: constraints.Recipients, Domains: constraints.Domains, Outside: ports.PermissionLevel(constraints.Outside)}
}

func constraintsToFile(constraints *ports.Constraints) *constraintsFile {
	if constraints == nil {
		return nil
	}
	return &constraintsFile{Folders: constraints.Folders, Accounts: constraints.Accounts, Recipients: constraints.Recipients, Domains: constraints.Domains, Outside: string(constraints.Outside)}
}

// homeDirectory is the user's home folder, against which "~" expands in the
// folders of a constraint; "" when unknown (a "~" folder is then refused as
// relative).
func homeDirectory() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

type notificationsFile struct {
	Native  *bool           `yaml:"native,omitempty"`
	Sources map[string]bool `yaml:"sources,omitempty"`
}

type priceFile struct {
	Provider   string  `yaml:"provider"`
	Model      string  `yaml:"model"`
	Input      float64 `yaml:"input"`
	Output     float64 `yaml:"output"`
	CacheRead  float64 `yaml:"cache_read,omitempty"`
	CacheWrite float64 `yaml:"cache_write,omitempty"`
}

type budgetFile struct {
	MonthlyLimit float64 `yaml:"monthly_limit,omitempty"`
	Currency     string  `yaml:"currency,omitempty"`
}

// Parse reads and validates a configuration file. Problems are described
// in plain text, without ever reproducing the value of a secret.
func Parse(data []byte) (ports.Settings, []string) {
	settings, _, problems := parse(data)
	return settings, problems
}

// parse is Parse, with the names of the retired keys and values the file
// held: they are ignored, never a problem (ADR 0086).
func parse(data []byte) (settings ports.Settings, retired, problems []string) {
	if location := plainKey.FindIndex(data); location != nil {
		line := bytes.Count(data[:location[0]], []byte("\n")) + 1
		return ports.Settings{}, nil, []string{fmt.Sprintf(
			"line %d: an API key is written in clear text; it must be stored in the keychain from the settings, and the file must hold only its reference (ex. provider/anthropic)", line)}
	}
	data, retired = withoutRetired(data)
	var parsed file
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&parsed); err != nil && !errors.Is(err, io.EOF) {
		return ports.Settings{}, nil, []string{"syntax: " + strings.TrimPrefix(err.Error(), "yaml: ")}
	}
	settings, problems = parsed.validate()
	return settings, retired, problems
}

func (config *file) validate() (ports.Settings, []string) {
	var problems []string
	add := func(format string, arguments ...any) { problems = append(problems, fmt.Sprintf(format, arguments...)) }

	if config.Version != 0 && config.Version != Version {
		add("version %d not supported (expected %d)", config.Version, Version)
	}
	out := Defaults()
	out.DefaultModel = config.DefaultModel

	ids := map[string]bool{}
	for i, provider := range config.Providers {
		where := fmt.Sprintf("providers[%d]", i)
		switch {
		case provider.ID == "":
			add("%s: id is missing", where)
		case ids[provider.ID]:
			add("%s: duplicate id %q", where, provider.ID)
		case provider.ID == ports.KleiaToolkit:
			add("%s: the id %q is the Kleia toolkit's", where, provider.ID)
		}
		ids[provider.ID] = true
		switch provider.Kind {
		case "anthropic":
		case "openai":
			if provider.BaseURL == "" {
				add("%s (%s): base_url is missing for an OpenAI-compatible provider", where, provider.ID)
			}
		default:
			add("%s (%s): unknown kind %q (anthropic or openai)", where, provider.ID, provider.Kind)
		}
		if provider.APIKey != "" && !ports.SecretRef(provider.APIKey).Valid() {
			add("%s (%s): api_key must be a reference to the keyring (e.g. provider/%s), never the key itself", where, provider.ID, provider.ID)
		}
		out.Providers = append(out.Providers, ports.ProviderConfig{
			ID: provider.ID, Kind: provider.Kind, BaseURL: provider.BaseURL, APIKey: ports.SecretRef(provider.APIKey), Models: provider.Models, Local: provider.Local,
			Trusted: provider.Trusted,
			NativeAttachments: nativeAttachments(provider.NativeAttachments, func(kind string) {
				add("%s (%s): native_attachments: unknown kind %q (image or pdf)", where, provider.ID, kind)
			}),
		})
	}

	for _, rule := range config.Permissions {
		out.Permissions = append(out.Permissions, ports.PermissionRule{Pattern: rule.Pattern, Level: ports.PermissionLevel(rule.Level), Constraints: rule.Constraints.constraints()})
	}
	if len(out.Permissions) > 0 {
		// Folders absolute, "~" expanded (ADR 0079).
		out.Permissions = policy.NormalizeConstraints(out.Permissions, homeDirectory())
	}
	for i := range out.Permissions {
		if _, err := policy.New(out.Permissions[i : i+1]); err != nil {
			add("permissions[%d]: %s", i, strings.TrimPrefix(err.Error(), "policy: "))
		}
	}
	if _, err := policy.New(out.Permissions); err != nil && len(problems) == 0 {
		add("permissions: %s", strings.TrimPrefix(err.Error(), "policy: "))
	}
	out.ContaminatedGrants = contaminatedGrants(config.ContaminatedGrants, add)

	for i, folder := range config.AllowedFolders {
		if strings.TrimSpace(folder) == "" {
			add("allowed_folders[%d]: empty path", i)
		}
	}
	out.AllowedFolders = config.AllowedFolders
	out.ArtifactsFolder = strings.TrimSpace(config.ArtifactsFolder)
	if out.ArtifactsFolder == "" {
		out.ArtifactsFolder = appdirs.ArtifactsFolder()
	}
	// A template outside the allowed folders is kept: code.run does not give
	// it to the model while it is (F7-10).
	out.PresentationTemplate = strings.TrimSpace(config.PresentationTemplate)
	if out.PresentationTemplate != "" && !ports.IsPresentationTemplate(out.PresentationTemplate) {
		add("presentation_template: %q is not a .pptx or .potx file", out.PresentationTemplate)
	}

	for id, module := range config.Modules {
		raw, err := toJSON(module.Config)
		if err != nil {
			add("modules.%s.config: %v", id, err)
		}
		enabled := module.Enabled == nil || *module.Enabled
		out.Modules[id] = ports.ModuleConfig{Enabled: enabled, Config: raw, Accounts: accounts(id, module.Accounts, add)}
	}
	if notifications := config.Notifications; notifications != nil {
		if notifications.Native != nil {
			out.Notifications.Native = *notifications.Native
		}
		for source, enabled := range notifications.Sources {
			out.Notifications.Sources[source] = enabled
		}
	}
	if budget := config.Budget; budget != nil {
		if budget.MonthlyLimit < 0 {
			add("budget.monthly_limit: must be positive")
		}
		out.Budget = &ports.BudgetConfig{MonthlyLimit: budget.MonthlyLimit, Currency: budget.Currency}
	}
	for i, price := range config.Pricing {
		where := fmt.Sprintf("pricing[%d]", i)
		if price.Provider == "" || price.Model == "" {
			add("%s: provider and model are required", where)
		} else if price.Provider != "*" && !ids[price.Provider] {
			add("%s: unknown provider %q", where, price.Provider)
		}
		if price.Input < 0 || price.Output < 0 || price.CacheRead < 0 || price.CacheWrite < 0 {
			add("%s: prices must be positive", where)
		}
		out.Pricing = append(out.Pricing, ports.PriceRule{
			Provider: price.Provider, Model: price.Model, InputPerM: price.Input, OutputPerM: price.Output,
			CacheReadPerM: price.CacheRead, CacheWritePerM: price.CacheWrite,
		})
	}
	out.MCPServers, problems = config.MCP.servers(problems)
	out.Attachments = config.Attachments.limits(add)
	out.Knowledge, problems = config.Knowledge.knowledge(ids, problems)
	out.Documents = config.Documents.settings(add)
	out.Transcription = config.Transcription.settings(add)
	out.Toolkit = config.Toolkit.settings(add)
	out.Setup = config.Setup.settings(add)
	out.Incognito = config.Incognito.incognito()
	out.Contamination = config.Contamination.settings(add)
	out.SubAgents = config.SubAgents.settings(add)
	out.LightModel = config.LightModel.settings(ids, add)
	out.ExplainCommands = config.ExplainCommands
	switch config.Language {
	case "", "en", "fr":
		out.Language = config.Language
	default:
		add("language: %q not supported (en or fr; absent: system language)", config.Language)
	}
	return out, problems
}

func accounts(moduleID string, files map[string]accountFile, add func(string, ...any)) map[string]ports.AccountConfig {
	if len(files) == 0 {
		return nil
	}
	out := make(map[string]ports.AccountConfig, len(files))
	for id, account := range files {
		raw, err := toJSON(account.Config)
		if err != nil {
			add("modules.%s.accounts.%s.config: %v", moduleID, id, err)
		}
		out[id] = ports.AccountConfig{Kind: account.Kind, Stamp: account.Stamp, Config: raw}
	}
	return out
}

func toJSON(fields map[string]any) (json.RawMessage, error) {
	if fields == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("value cannot be converted: %w", err)
	}
	return encoded, nil
}
