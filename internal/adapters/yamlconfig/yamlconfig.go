// Package yamlconfig implémente le port Config avec un fichier YAML placé dans
// le dossier de configuration de l'utilisateur (os.UserConfigDir).
//
// Le fichier est lu strictement (clé inconnue = erreur) puis validé. Un fichier
// invalide n'empêche pas le démarrage : Load renvoie une configuration de
// secours (mode sûr) accompagnée d'une InvalidError qui explique chaque
// problème. La configuration chargée est figée : Load renvoie toujours une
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
	"github.com/easycraft/kleia/internal/ports"
)

// Version est la version du format de fichier.
const Version = 1

var (
	// plainKey repère une clé d'API écrite en clair dans le fichier.
	plainKey = regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{16,}|sk_[A-Za-z0-9]{16,}|AIza[A-Za-z0-9_-]{30,})`)
)

// InvalidError décrit un fichier de configuration invalide. Elle ne contient
// jamais la valeur d'un secret.
type InvalidError struct {
	Path     string
	Problems []string
}

func (e *InvalidError) Error() string {
	return fmt.Sprintf("configuration invalide (%s) :\n- %s", e.Path, strings.Join(e.Problems, "\n- "))
}

// ErrNoPendingChange est renvoyée par Approve et Reject sans modification en
// attente.
var ErrNoPendingChange = errors.New("yamlconfig : aucune modification externe en attente")

// DefaultPollInterval est l'intervalle de surveillance du fichier.
const DefaultPollInterval = 2 * time.Second

// Store lit et écrit la configuration.
//
// À côté du fichier, un instantané conserve la dernière version approuvée,
// c'est-à-dire écrite par l'application (Save) ou confirmée par l'utilisateur
// (Approve). Une modification faite hors de l'application n'est jamais
// appliquée en silence : la version approuvée reste en vigueur, et la
// modification attend une confirmation (Pending, Watch).
type Store struct {
	path     string
	snapshot string
	interval time.Duration

	mu       sync.Mutex
	last     ports.Settings
	approved []byte // contenu approuvé ; nil : aucun
	pending  *ports.ConfigChange
	proposed []byte // contenu du fichier en attente
}

// New crée un Store pour le fichier donné (appdirs.Dirs.ConfigFile()).
// L'instantané approuvé est rangé à côté, dans la zone protégée.
func New(path string) *Store {
	return &Store{path: path, snapshot: path + ".approved", interval: DefaultPollInterval}
}

// SetPollInterval règle l'intervalle de surveillance (avant Watch).
func (s *Store) SetPollInterval(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.interval = d
}

// Path renvoie le chemin du fichier.
func (s *Store) Path() string { return s.path }

// Defaults renvoie la configuration d'une première installation : aucun
// fournisseur, tout est à confirmer.
func Defaults() ports.Settings {
	return ports.Settings{
		Modules:       map[string]ports.ModuleConfig{},
		Plugins:       map[string]ports.PluginConfig{},
		Notifications: ports.NotificationSettings{Native: true, Sources: map[string]bool{}},
		Incognito:     ports.IncognitoSettings{AuditLog: true, History: true, Logs: true},
		Attachments:   attachment.DefaultLimits(),
		Transcription: ports.TranscriptionSettings{ModelSize: ports.DefaultTranscriptionModelSize},
	}
}

// SafeSettings renvoie la configuration du mode sûr : rien d'activé, aucun
// dossier autorisé, tout est à confirmer, notifications natives coupées.
func SafeSettings() ports.Settings {
	s := Defaults()
	s.Notifications.Native = false
	s.SafeMode = true
	return s
}

func readOptional(path string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // chemin fixé par le cœur (appdirs), jamais par l'agent
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lecture de %s : %w", path, err)
	}
	return data, nil
}

// Load implémente ports.Config. Il renvoie la version approuvée ; une
// modification externe est mise en attente (Pending) sans être appliquée.
// Sans version approuvée valide et avec un fichier invalide, Load renvoie la
// configuration du mode sûr et une *InvalidError.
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
		// Premier démarrage avec un fichier invalide : mode sûr.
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

// Current renvoie une copie de la configuration en vigueur.
func (s *Store) Current() ports.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last.Clone()
}

// Pending renvoie la modification externe en attente de confirmation.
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

// Approve applique la modification externe en attente, après confirmation de
// l'utilisateur. Une modification invalide ne peut pas être appliquée.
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
			return ports.Settings{}, fmt.Errorf("yamlconfig : %w", err)
		}
	} else if err := writeAtomic(s.snapshot, s.proposed); err != nil {
		return ports.Settings{}, err
	}
	s.approved = s.proposed
	settings := s.keep(s.pending.Current)
	s.pending, s.proposed = nil, nil
	return settings, nil
}

// Reject écarte la modification externe : le fichier reprend la version
// approuvée.
func (s *Store) Reject() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return ErrNoPendingChange
	}
	if s.approved == nil {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("yamlconfig : %w", err)
		}
	} else if err := writeAtomic(s.path, s.approved); err != nil {
		return err
	}
	s.pending, s.proposed = nil, nil
	return nil
}

// Save écrit une configuration modifiée depuis l'application (réglages) : le
// fichier et la version approuvée sont mis à jour ensemble.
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

// Watch implémente ports.Config : il surveille le fichier et signale chaque
// modification externe (non appliquée), y compris celle trouvée au démarrage.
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

// writeAtomic écrit un fichier en le remplaçant d'un coup.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("yamlconfig : %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return fmt.Errorf("yamlconfig : %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("yamlconfig : %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("yamlconfig : %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("yamlconfig : %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("yamlconfig : %w", err)
	}
	return nil
}

// Format du fichier.

type file struct {
	Version           int                   `yaml:"version"`
	DefaultModel      string                `yaml:"default_model,omitempty"`
	Providers         []providerFile        `yaml:"providers,omitempty"`
	Modules           map[string]moduleFile `yaml:"modules,omitempty"`
	Plugins           map[string]pluginFile `yaml:"plugins,omitempty"`
	TrustedPluginKeys []string              `yaml:"trusted_plugin_keys,omitempty"`
	Permissions       []permissionFile      `yaml:"permissions,omitempty"`
	AllowedFolders    []string              `yaml:"allowed_folders,omitempty"`
	Notifications     *notificationsFile    `yaml:"notifications,omitempty"`
	Budget            *budgetFile           `yaml:"budget,omitempty"`
	Pricing           []priceFile           `yaml:"pricing,omitempty"`
	Language          string                `yaml:"language,omitempty"`
	MCP               *mcpFile              `yaml:"mcp,omitempty"`
	Attachments       *attachmentsFile      `yaml:"attachments,omitempty"`
	Knowledge         *knowledgeFile        `yaml:"knowledge,omitempty"`
	Transcription     *transcriptionFile    `yaml:"transcription,omitempty"`
	Incognito         *incognitoFile        `yaml:"incognito,omitempty"`
}

type providerFile struct {
	ID      string   `yaml:"id"`
	Kind    string   `yaml:"kind"`
	BaseURL string   `yaml:"base_url,omitempty"`
	APIKey  string   `yaml:"api_key,omitempty"`
	Models  []string `yaml:"models,omitempty"`
	Local   bool     `yaml:"local,omitempty"`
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
	Pattern string `yaml:"pattern"`
	Level   string `yaml:"level"`
}

type notificationsFile struct {
	Native  *bool           `yaml:"native,omitempty"`
	Sources map[string]bool `yaml:"sources,omitempty"`
}

type priceFile struct {
	Provider string  `yaml:"provider"`
	Model    string  `yaml:"model"`
	Input    float64 `yaml:"input"`
	Output   float64 `yaml:"output"`
}

type budgetFile struct {
	MonthlyLimit float64 `yaml:"monthly_limit,omitempty"`
	Currency     string  `yaml:"currency,omitempty"`
}

// Parse lit et valide un fichier de configuration. Les problèmes sont décrits
// en clair, sans jamais reproduire la valeur d'un secret.
func Parse(data []byte) (ports.Settings, []string) {
	if loc := plainKey.FindIndex(data); loc != nil {
		line := bytes.Count(data[:loc[0]], []byte("\n")) + 1
		return ports.Settings{}, []string{fmt.Sprintf(
			"ligne %d : une clé d'API est écrite en clair ; elle doit être enregistrée dans le coffre-fort depuis les réglages, et le fichier ne doit contenir que sa référence (ex. provider/anthropic)", line)}
	}
	var f file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return ports.Settings{}, []string{"syntaxe : " + strings.TrimPrefix(err.Error(), "yaml: ")}
	}
	return f.validate()
}

func (f *file) validate() (ports.Settings, []string) {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if f.Version != 0 && f.Version != Version {
		add("version %d non gérée (attendu %d)", f.Version, Version)
	}
	out := Defaults()
	out.DefaultModel = f.DefaultModel

	ids := map[string]bool{}
	for i, p := range f.Providers {
		where := fmt.Sprintf("providers[%d]", i)
		switch {
		case p.ID == "":
			add("%s : identifiant (id) manquant", where)
		case ids[p.ID]:
			add("%s : identifiant %q en double", where, p.ID)
		}
		ids[p.ID] = true
		switch p.Kind {
		case "anthropic":
		case "openai":
			if p.BaseURL == "" {
				add("%s (%s) : base_url manquante pour un fournisseur compatible OpenAI", where, p.ID)
			}
		default:
			add("%s (%s) : kind %q inconnu (anthropic ou openai)", where, p.ID, p.Kind)
		}
		if p.APIKey != "" && !ports.SecretRef(p.APIKey).Valid() {
			add("%s (%s) : api_key doit être une référence vers le coffre-fort (ex. provider/%s), jamais la clé elle-même", where, p.ID, p.ID)
		}
		out.Providers = append(out.Providers, ports.ProviderConfig{
			ID: p.ID, Kind: p.Kind, BaseURL: p.BaseURL, APIKey: ports.SecretRef(p.APIKey), Models: p.Models, Local: p.Local,
			NativeAttachments: nativeAttachments(p.NativeAttachments, func(kind string) {
				add("%s (%s): native_attachments: unknown kind %q (image or pdf)", where, p.ID, kind)
			}),
		})
	}

	for i, r := range f.Permissions {
		out.Permissions = append(out.Permissions, ports.PermissionRule{Pattern: r.Pattern, Level: ports.PermissionLevel(r.Level)})
		if _, err := policy.New(out.Permissions[i : i+1]); err != nil {
			add("permissions[%d] : %s", i, strings.TrimPrefix(err.Error(), "politique : "))
		}
	}
	if _, err := policy.New(out.Permissions); err != nil && len(problems) == 0 {
		add("permissions : %s", strings.TrimPrefix(err.Error(), "politique : "))
	}

	for i, folder := range f.AllowedFolders {
		if strings.TrimSpace(folder) == "" {
			add("allowed_folders[%d] : chemin vide", i)
		}
	}
	out.AllowedFolders = f.AllowedFolders
	out.TrustedPluginKeys = f.TrustedPluginKeys

	for id, m := range f.Modules {
		raw, err := toJSON(m.Config)
		if err != nil {
			add("modules.%s.config : %v", id, err)
		}
		enabled := m.Enabled == nil || *m.Enabled
		out.Modules[id] = ports.ModuleConfig{Enabled: enabled, Config: raw, Accounts: accounts(id, m.Accounts, add)}
	}
	for id, p := range f.Plugins {
		raw, err := toJSON(p.Config)
		if err != nil {
			add("plugins.%s.config : %v", id, err)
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
			add("budget.monthly_limit : doit être positif")
		}
		out.Budget = &ports.BudgetConfig{MonthlyLimit: b.MonthlyLimit, Currency: b.Currency}
	}
	for i, p := range f.Pricing {
		where := fmt.Sprintf("pricing[%d]", i)
		if p.Provider == "" || p.Model == "" {
			add("%s : fournisseur (provider) et modèle (model) obligatoires", where)
		} else if p.Provider != "*" && !ids[p.Provider] {
			add("%s : fournisseur %q inconnu", where, p.Provider)
		}
		if p.Input < 0 || p.Output < 0 {
			add("%s : les prix doivent être positifs", where)
		}
		out.Pricing = append(out.Pricing, ports.PriceRule{Provider: p.Provider, Model: p.Model, InputPerM: p.Input, OutputPerM: p.Output})
	}
	out.MCPServers, problems = f.MCP.servers(problems)
	out.Attachments = f.Attachments.limits(add)
	out.Knowledge, problems = f.Knowledge.knowledge(ids, problems)
	out.Transcription = f.Transcription.settings(add)
	out.Incognito = f.Incognito.incognito()
	switch f.Language {
	case "", "en", "fr":
		out.Language = f.Language
	default:
		add("language : %q non gérée (en ou fr ; absente : langue du système)", f.Language)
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
			add("modules.%s.accounts.%s.config : %v", moduleID, id, err)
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
		return nil, fmt.Errorf("valeur non convertible : %w", err)
	}
	return b, nil
}
