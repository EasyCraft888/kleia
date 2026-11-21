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
	"regexp"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// Version est la version du format de fichier.
const Version = 1

var (
	// secretRef : une référence vers le coffre-fort, jamais une clé.
	secretRef = regexp.MustCompile(`^[a-z0-9_.-]+(/[a-z0-9_.-]+)*$`)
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

// Store lit la configuration depuis un fichier.
type Store struct {
	path string
	mu   sync.Mutex
	last ports.Settings
}

// New crée un Store pour le fichier donné (appdirs.Dirs.ConfigFile()).
func New(path string) *Store {
	return &Store{path: path}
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

// Load implémente ports.Config. Fichier absent : configuration par défaut.
// Fichier invalide : configuration du mode sûr et *InvalidError.
func (s *Store) Load(_ context.Context) (ports.Settings, error) {
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return s.keep(Defaults()), nil
	case err != nil:
		return s.keep(SafeSettings()), &InvalidError{Path: s.path, Problems: []string{"lecture impossible : " + err.Error()}}
	}
	settings, problems := Parse(data)
	if len(problems) > 0 {
		return s.keep(SafeSettings()), &InvalidError{Path: s.path, Problems: problems}
	}
	return s.keep(settings), nil
}

func (s *Store) keep(settings ports.Settings) ports.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = settings.Clone()
	return settings.Clone()
}

// Current renvoie une copie de la dernière configuration chargée.
func (s *Store) Current() ports.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last.Clone()
}

// Format du fichier.

type file struct {
	Version        int                   `yaml:"version"`
	DefaultModel   string                `yaml:"default_model"`
	Providers      []providerFile        `yaml:"providers"`
	Modules        map[string]moduleFile `yaml:"modules"`
	Plugins        map[string]pluginFile `yaml:"plugins"`
	Permissions    []permissionFile      `yaml:"permissions"`
	AllowedFolders []string              `yaml:"allowed_folders"`
	Notifications  *notificationsFile    `yaml:"notifications"`
	Budget         *budgetFile           `yaml:"budget"`
}

type providerFile struct {
	ID      string   `yaml:"id"`
	Kind    string   `yaml:"kind"`
	BaseURL string   `yaml:"base_url"`
	APIKey  string   `yaml:"api_key"`
	Models  []string `yaml:"models"`
}

type moduleFile struct {
	Enabled *bool          `yaml:"enabled"`
	Config  map[string]any `yaml:"config"`
}

type pluginFile struct {
	Enabled      bool           `yaml:"enabled"`
	Config       map[string]any `yaml:"config"`
	Capabilities []string       `yaml:"capabilities"`
}

type permissionFile struct {
	Pattern string `yaml:"pattern"`
	Level   string `yaml:"level"`
}

type notificationsFile struct {
	Native  *bool           `yaml:"native"`
	Sources map[string]bool `yaml:"sources"`
}

type budgetFile struct {
	MonthlyLimit float64 `yaml:"monthly_limit"`
	Currency     string  `yaml:"currency"`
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
		if p.APIKey != "" && !secretRef.MatchString(p.APIKey) {
			add("%s (%s) : api_key doit être une référence vers le coffre-fort (ex. provider/%s), jamais la clé elle-même", where, p.ID, p.ID)
		}
		out.Providers = append(out.Providers, ports.ProviderConfig{
			ID: p.ID, Kind: p.Kind, BaseURL: p.BaseURL, APIKey: ports.SecretRef(p.APIKey), Models: p.Models,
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

	for id, m := range f.Modules {
		raw, err := toJSON(m.Config)
		if err != nil {
			add("modules.%s.config : %v", id, err)
		}
		enabled := m.Enabled == nil || *m.Enabled
		out.Modules[id] = ports.ModuleConfig{Enabled: enabled, Config: raw}
	}
	for id, p := range f.Plugins {
		raw, err := toJSON(p.Config)
		if err != nil {
			add("plugins.%s.config : %v", id, err)
		}
		out.Plugins[id] = ports.PluginConfig{Enabled: p.Enabled, Config: raw, Capabilities: p.Capabilities}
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
	return out, problems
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

// Watch implémente ports.Config. La détection des modifications externes est
// assurée par CheckExternal ; Watch ne fait que se terminer avec le contexte.
func (s *Store) Watch(ctx context.Context) (<-chan ports.ConfigChange, error) {
	ch := make(chan ports.ConfigChange)
	go func() {
		<-ctx.Done()
		close(ch)
	}()
	return ch, nil
}
