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

func (e *InvalidError) Error() string {
	return fmt.Sprintf("invalid configuration (%s):\n- %s", e.Path, strings.Join(e.Problems, "\n- "))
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
	proposed []byte // content of the pending file
}

// New creates a Store for the given file (appdirs.Dirs.ConfigFile()).
// The approved snapshot is stored next to it, in the protected area.
func New(path string) *Store {
	return &Store{path: path, snapshot: path + ".approved", interval: DefaultPollInterval}
}

// SetPollInterval sets the watching interval (before Watch).
func (s *Store) SetPollInterval(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interval = d
}

// Path returns the path of the file.
func (s *Store) Path() string { return s.path }

// Defaults returns the configuration of a first install: no
// provider, everything is to be confirmed.
func Defaults() ports.Settings {
	return ports.Settings{
		Modules:       map[string]ports.ModuleConfig{},
		Plugins:       map[string]ports.PluginConfig{},
		Notifications: ports.NotificationSettings{Native: true, Sources: map[string]bool{}},
		Incognito:     ports.IncognitoSettings{AuditLog: true, History: true, Logs: true},
		Attachments:   attachment.DefaultLimits(),
		SubAgents:     ports.SubAgentSettings{MaxParallel: ports.DefaultSubAgentsParallel},
		Knowledge:     ports.KnowledgeSettings{Scopes: []ports.KnowledgeScope{scope.Default(nil)}, DefaultScope: scope.DefaultID},
	}
}

// SafeSettings returns the safe-mode configuration: nothing enabled, no
// allowed folder, everything to be confirmed, native notifications off.
func SafeSettings() ports.Settings {
	s := Defaults()
	s.Notifications.Native = false
	s.SafeMode = true
	return s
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
func (s *Store) Load(_ context.Context) (ports.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	approved, err := readOptional(s.snapshot)
	if err != nil {
		return s.keep(SafeSettings()), &InvalidError{Path: s.snapshot, Problems: []string{err.Error()}}
	}
	current, err := readOptional(s.path)
	if err != nil {
		return s.keep(SafeSettings()), &InvalidError{Path: s.path, Problems: []string{err.Error()}}
	}
	s.approved = approved
	base := Defaults()
	if approved != nil {
		parsed, problems := Parse(approved)
		if len(problems) > 0 {
			return s.keep(SafeSettings()), &InvalidError{Path: s.snapshot, Problems: problems}
		}
		base = parsed
	}
	s.keep(base)
	s.pending, s.proposed = nil, nil
	if bytes.Equal(current, approved) {
		return base.Clone(), nil
	}
	change := s.change(current)
	s.pending, s.proposed = &change, current
	if approved == nil && len(change.Problems) > 0 {
		// First start with an invalid file: safe mode.
		return s.keep(SafeSettings()), &InvalidError{Path: s.path, Problems: change.Problems}
	}
	return base.Clone(), nil
}

func (s *Store) change(current []byte) ports.ConfigChange {
	change := ports.ConfigChange{
		Previous: s.last.Clone(),
		External: true,
		Diff:     Diff(string(s.approved), string(current)),
	}
	if current == nil {
		change.Current = Defaults()
		return change
	}
	parsed, problems := Parse(current)
	change.Current, change.Problems = parsed, problems
	return change
}

func (s *Store) keep(settings ports.Settings) ports.Settings {
	s.last = settings.Clone()
	return settings.Clone()
}

// Current returns a copy of the configuration in force.
func (s *Store) Current() ports.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last.Clone()
}

// Pending returns the external change awaiting confirmation.
func (s *Store) Pending() (ports.ConfigChange, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return ports.ConfigChange{}, false
	}
	c := *s.pending
	c.Previous, c.Current = c.Previous.Clone(), c.Current.Clone()
	return c, true
}

// Approve applies the pending external change, after confirmation by
// the user. An invalid change cannot be applied.
func (s *Store) Approve() (ports.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return ports.Settings{}, ErrNoPendingChange
	}
	if len(s.pending.Problems) > 0 {
		return ports.Settings{}, &InvalidError{Path: s.path, Problems: s.pending.Problems}
	}
	if s.proposed == nil {
		if err := os.Remove(s.snapshot); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return ports.Settings{}, fmt.Errorf("yamlconfig: %w", err)
		}
	} else if err := writeAtomic(s.snapshot, s.proposed); err != nil {
		return ports.Settings{}, err
	}
	s.approved = s.proposed
	settings := s.keep(s.pending.Current)
	s.pending, s.proposed = nil, nil
	return settings, nil
}

// Reject discards the external change: the file goes back to the
// approved version.
func (s *Store) Reject() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return ErrNoPendingChange
	}
	if s.approved == nil {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("yamlconfig: %w", err)
		}
	} else if err := writeAtomic(s.path, s.approved); err != nil {
		return err
	}
	s.pending, s.proposed = nil, nil
	return nil
}

// Save writes a configuration modified from the application (settings): the
// file and the approved version are updated together.
func (s *Store) Save(settings ports.Settings) error {
	data, err := Marshal(settings)
	if err != nil {
		return err
	}
	if _, problems := Parse(data); len(problems) > 0 {
		return &InvalidError{Path: s.path, Problems: problems}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := writeAtomic(s.path, data); err != nil {
		return err
	}
	if err := writeAtomic(s.snapshot, data); err != nil {
		return err
	}
	s.approved, s.pending, s.proposed = data, nil, nil
	s.keep(settings)
	return nil
}

// Watch implements ports.Config: it watches the file and reports each
// external change (not applied), including one found at startup.
func (s *Store) Watch(ctx context.Context) (<-chan ports.ConfigChange, error) {
	ch := make(chan ports.ConfigChange, 1)
	s.mu.Lock()
	seen, _ := readOptional(s.path)
	if s.pending != nil {
		ch <- *s.pending
	}
	interval := s.interval
	s.mu.Unlock()
	go func() {
		defer close(ch)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			current, err := readOptional(s.path)
			if err != nil || bytes.Equal(current, seen) {
				continue
			}
			seen = current
			s.mu.Lock()
			if bytes.Equal(current, s.approved) {
				s.pending, s.proposed = nil, nil
				s.mu.Unlock()
				continue
			}
			change := s.change(current)
			s.pending, s.proposed = &change, current
			s.mu.Unlock()
			select {
			case ch <- change:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}

// writeAtomic writes a file by replacing it in one go.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("yamlconfig: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return fmt.Errorf("yamlconfig: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("yamlconfig: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("yamlconfig: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("yamlconfig: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("yamlconfig: %w", err)
	}
	return nil
}

// File format.

type file struct {
	Version           int                   `yaml:"version"`
	DefaultModel      string                `yaml:"default_model,omitempty"`
	Providers         []providerFile        `yaml:"providers,omitempty"`
	Modules           map[string]moduleFile `yaml:"modules,omitempty"`
	Plugins           map[string]pluginFile `yaml:"plugins,omitempty"`
	TrustedPluginKeys []string              `yaml:"trusted_plugin_keys,omitempty"`
	Permissions       []permissionFile      `yaml:"permissions,omitempty"`
	// ContaminatedGrants are the tools trusted even in a contaminated
	// conversation (ADR 0079).
	ContaminatedGrants []grantFile        `yaml:"contaminated_grants,omitempty"`
	AllowedFolders     []string           `yaml:"allowed_folders,omitempty"`
	Notifications      *notificationsFile `yaml:"notifications,omitempty"`
	Budget             *budgetFile        `yaml:"budget,omitempty"`
	Pricing            []priceFile        `yaml:"pricing,omitempty"`
	Language           string             `yaml:"language,omitempty"`
	ExplainCommands    *bool              `yaml:"explain_commands,omitempty"`
	MCP                *mcpFile           `yaml:"mcp,omitempty"`
	Attachments        *attachmentsFile   `yaml:"attachments,omitempty"`
	Knowledge          *knowledgeFile     `yaml:"knowledge,omitempty"`
	Documents          *documentsFile     `yaml:"documents,omitempty"`
	Transcription      *transcriptionFile `yaml:"transcription,omitempty"`
	Toolkit            *toolkitFile       `yaml:"toolkit,omitempty"`
	Setup              *setupFile         `yaml:"setup,omitempty"`
	Incognito          *incognitoFile     `yaml:"incognito,omitempty"`
	Contamination      *contaminationFile `yaml:"contamination,omitempty"`
	SubAgents          *subAgentsFile     `yaml:"subagents,omitempty"`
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

type pluginFile struct {
	Enabled      bool           `yaml:"enabled"`
	Config       map[string]any `yaml:"config,omitempty"`
	Capabilities []string       `yaml:"capabilities,omitempty"`
	AcceptedKey  string         `yaml:"accepted_key,omitempty"`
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
	Outside    string   `yaml:"outside,omitempty"`
}

func (c *constraintsFile) constraints() *ports.Constraints {
	if c == nil {
		return nil
	}
	return &ports.Constraints{Folders: c.Folders, Accounts: c.Accounts, Recipients: c.Recipients, Outside: ports.PermissionLevel(c.Outside)}
}

func constraintsToFile(c *ports.Constraints) *constraintsFile {
	if c == nil {
		return nil
	}
	return &constraintsFile{Folders: c.Folders, Accounts: c.Accounts, Recipients: c.Recipients, Outside: string(c.Outside)}
}

// homeDir is the user's home folder, against which "~" expands in the
// folders of a constraint; "" when unknown (a "~" folder is then refused as
// relative).
func homeDir() string {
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
	if loc := plainKey.FindIndex(data); loc != nil {
		line := bytes.Count(data[:loc[0]], []byte("\n")) + 1
		return ports.Settings{}, []string{fmt.Sprintf(
			"line %d: an API key is written in clear text; it must be stored in the keychain from the settings, and the file must hold only its reference (ex. provider/anthropic)", line)}
	}
	var f file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return ports.Settings{}, []string{"syntax: " + strings.TrimPrefix(err.Error(), "yaml: ")}
	}
	return f.validate()
}

func (f *file) validate() (ports.Settings, []string) {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if f.Version != 0 && f.Version != Version {
		add("version %d not supported (expected %d)", f.Version, Version)
	}
	out := Defaults()
	out.DefaultModel = f.DefaultModel

	ids := map[string]bool{}
	for i, p := range f.Providers {
		where := fmt.Sprintf("providers[%d]", i)
		switch {
		case p.ID == "":
			add("%s: id is missing", where)
		case ids[p.ID]:
			add("%s: duplicate id %q", where, p.ID)
		case p.ID == ports.KleiaToolkit:
			add("%s: the id %q is the Kleia toolkit's", where, p.ID)
		}
		ids[p.ID] = true
		switch p.Kind {
		case "anthropic":
		case "openai":
			if p.BaseURL == "" {
				add("%s (%s): base_url is missing for an OpenAI-compatible provider", where, p.ID)
			}
		default:
			add("%s (%s): unknown kind %q (anthropic or openai)", where, p.ID, p.Kind)
		}
		if p.APIKey != "" && !ports.SecretRef(p.APIKey).Valid() {
			add("%s (%s): api_key must be a reference to the keyring (e.g. provider/%s), never the key itself", where, p.ID, p.ID)
		}
		out.Providers = append(out.Providers, ports.ProviderConfig{
			ID: p.ID, Kind: p.Kind, BaseURL: p.BaseURL, APIKey: ports.SecretRef(p.APIKey), Models: p.Models, Local: p.Local,
			Trusted: p.Trusted,
			NativeAttachments: nativeAttachments(p.NativeAttachments, func(kind string) {
				add("%s (%s): native_attachments: unknown kind %q (image or pdf)", where, p.ID, kind)
			}),
		})
	}

	for _, r := range f.Permissions {
		out.Permissions = append(out.Permissions, ports.PermissionRule{Pattern: r.Pattern, Level: ports.PermissionLevel(r.Level), Constraints: r.Constraints.constraints()})
	}
	if len(out.Permissions) > 0 {
		// Folders absolute, "~" expanded (ADR 0079).
		out.Permissions = policy.NormalizeConstraints(out.Permissions, homeDir())
	}
	for i := range out.Permissions {
		if _, err := policy.New(out.Permissions[i : i+1]); err != nil {
			add("permissions[%d]: %s", i, strings.TrimPrefix(err.Error(), "policy: "))
		}
	}
	if _, err := policy.New(out.Permissions); err != nil && len(problems) == 0 {
		add("permissions: %s", strings.TrimPrefix(err.Error(), "policy: "))
	}
	out.ContaminatedGrants = contaminatedGrants(f.ContaminatedGrants, add)

	for i, folder := range f.AllowedFolders {
		if strings.TrimSpace(folder) == "" {
			add("allowed_folders[%d]: empty path", i)
		}
	}
	out.AllowedFolders = f.AllowedFolders
	out.TrustedPluginKeys = f.TrustedPluginKeys

	for id, m := range f.Modules {
		raw, err := toJSON(m.Config)
		if err != nil {
			add("modules.%s.config: %v", id, err)
		}
		enabled := m.Enabled == nil || *m.Enabled
		out.Modules[id] = ports.ModuleConfig{Enabled: enabled, Config: raw, Accounts: accounts(id, m.Accounts, add)}
	}
	for id, p := range f.Plugins {
		raw, err := toJSON(p.Config)
		if err != nil {
			add("plugins.%s.config: %v", id, err)
		}
		out.Plugins[id] = ports.PluginConfig{Enabled: p.Enabled, Config: raw, Capabilities: p.Capabilities, AcceptedKey: p.AcceptedKey}
	}
	if n := f.Notifications; n != nil {
		if n.Native != nil {
			out.Notifications.Native = *n.Native
		}
		for k, v := range n.Sources {
			out.Notifications.Sources[k] = v
		}
	}
	if b := f.Budget; b != nil {
		if b.MonthlyLimit < 0 {
			add("budget.monthly_limit: must be positive")
		}
		out.Budget = &ports.BudgetConfig{MonthlyLimit: b.MonthlyLimit, Currency: b.Currency}
	}
	for i, p := range f.Pricing {
		where := fmt.Sprintf("pricing[%d]", i)
		if p.Provider == "" || p.Model == "" {
			add("%s: provider and model are required", where)
		} else if p.Provider != "*" && !ids[p.Provider] {
			add("%s: unknown provider %q", where, p.Provider)
		}
		if p.Input < 0 || p.Output < 0 || p.CacheRead < 0 || p.CacheWrite < 0 {
			add("%s: prices must be positive", where)
		}
		out.Pricing = append(out.Pricing, ports.PriceRule{
			Provider: p.Provider, Model: p.Model, InputPerM: p.Input, OutputPerM: p.Output,
			CacheReadPerM: p.CacheRead, CacheWritePerM: p.CacheWrite,
		})
	}
	out.MCPServers, problems = f.MCP.servers(problems)
	out.Attachments = f.Attachments.limits(add)
	out.Knowledge, problems = f.Knowledge.knowledge(ids, problems)
	out.Documents = f.Documents.settings(add)
	out.Transcription = f.Transcription.settings(add)
	out.Toolkit = f.Toolkit.settings(add)
	out.Setup = f.Setup.settings(add)
	out.Incognito = f.Incognito.incognito()
	out.Contamination = f.Contamination.settings(add)
	out.SubAgents = f.SubAgents.settings(add)
	out.ExplainCommands = f.ExplainCommands
	switch f.Language {
	case "", "en", "fr":
		out.Language = f.Language
	default:
		add("language: %q not supported (en or fr; absent: system language)", f.Language)
	}
	return out, problems
}

func accounts(moduleID string, in map[string]accountFile, add func(string, ...any)) map[string]ports.AccountConfig {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]ports.AccountConfig, len(in))
	for id, a := range in {
		raw, err := toJSON(a.Config)
		if err != nil {
			add("modules.%s.accounts.%s.config: %v", moduleID, id, err)
		}
		out[id] = ports.AccountConfig{Kind: a.Kind, Stamp: a.Stamp, Config: raw}
	}
	return out
}

func toJSON(v map[string]any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("value cannot be converted: %w", err)
	}
	return b, nil
}
