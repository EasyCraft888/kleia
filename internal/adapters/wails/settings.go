package wails

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// SecretStore reads and writes the system keychain (keyring.Store).
type SecretStore interface {
	Get(ctx context.Context, ref ports.SecretRef) (string, error)
	Set(ctx context.Context, ref ports.SecretRef, value string) error
	Delete(ctx context.Context, ref ports.SecretRef) error
}

// ProviderView is a provider card of the settings.
type ProviderView struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	BaseURL    string   `json:"baseUrl,omitempty"`
	Local      bool     `json:"local"`
	Models     []string `json:"models"`
	Configured bool     `json:"configured"`
	// KeyRequired: the provider authenticates with an API key.
	KeyRequired bool `json:"keyRequired"`
	// KeyMasked shows the stored key, e.g. "sk-ant-••••7f3a"; never the key.
	KeyMasked string `json:"keyMasked,omitempty"`
}

// PermissionView is a rule of the permissions table.
type PermissionView struct {
	Pattern string `json:"pattern"`
	Level   string `json:"level"` // auto, confirm, forbidden
	// Constraints bound what the tool may touch at that level (ADR 0079);
	// absent: none. Kept as read when the interface sends the rule back.
	Constraints *ConstraintsView `json:"constraints,omitempty"`
	// Kinds are the kinds of constraints the rule may carry: those declared
	// by the registered tools its pattern matches; none, none to offer.
	// Read only.
	Kinds []string `json:"kinds,omitempty"`
	// PartialKinds: a tool the pattern matches does not declare every one
	// of Kinds, and a constraint of such a kind leaves it unbounded. Read
	// only.
	PartialKinds bool `json:"partialKinds,omitempty"`
}

// ConstraintsView are the constraints of a rule (ADR 0079).
type ConstraintsView struct {
	Folders    []string `json:"folders,omitempty"`
	Accounts   []string `json:"accounts,omitempty"`
	Recipients []string `json:"recipients,omitempty"`
	Outside    string   `json:"outside,omitempty"` // confirm (default) or forbidden
}

// permissionView is the view of a rule.
func permissionView(r ports.PermissionRule) PermissionView {
	v := PermissionView{Pattern: r.Pattern, Level: string(r.Level)}
	if c := r.Constraints; c != nil {
		v.Constraints = &ConstraintsView{Folders: slices.Clone(c.Folders), Accounts: slices.Clone(c.Accounts),
			Recipients: slices.Clone(c.Recipients), Outside: string(c.Outside)}
	}
	return v
}

// permissionRules are the rules of views as they are saved: patterns
// trimmed, constraint folders absolute with "~" expanded (ADR 0079). A
// forbidden rule takes no constraints: those the interface sent back with
// it are dropped, as policy.WithRule does (a constrained rule set to
// Forbidden).
func permissionRules(views []PermissionView) []ports.PermissionRule {
	out := make([]ports.PermissionRule, 0, len(views))
	for _, v := range views {
		r := ports.PermissionRule{Pattern: strings.TrimSpace(v.Pattern), Level: ports.PermissionLevel(v.Level)}
		if c := v.Constraints; c != nil && r.Level != ports.LevelForbidden {
			r.Constraints = &ports.Constraints{Folders: c.Folders, Accounts: c.Accounts, Recipients: c.Recipients, Outside: ports.PermissionLevel(c.Outside)}
		}
		out = append(out, r)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "" // a "~" folder is then refused as relative
	}
	return policy.NormalizeConstraints(out, home)
}

// NotificationsView are the notification settings.
type NotificationsView struct {
	Native  bool            `json:"native"`
	Sources map[string]bool `json:"sources"`
}

// IncognitoView are the three switches of the incognito mode (ADR 0036):
// each one means "incognito disables this". A change applies the next time
// incognito is turned on.
type IncognitoView struct {
	AuditLog bool `json:"auditLog"`
	History  bool `json:"history"`
	Logs     bool `json:"logs"`
}

// ContaminationView says what contaminates a conversation (ADR 0048).
// Sources holds every known source: true, its results contaminate.
// SessionApproval: a contaminated conversation still offers "for this
// session", behind a warning.
type ContaminationView struct {
	Sources         map[string]bool `json:"sources"`
	Exceptions      []string        `json:"exceptions"`
	SessionApproval bool            `json:"sessionApproval"`
}

// BudgetView is the monthly budget; a zero limit means no budget.
type BudgetView struct {
	MonthlyLimit float64 `json:"monthlyLimit"`
	Currency     string  `json:"currency"`
}

// SubAgentsView is the Sub-agents section: how many sub-agents work at
// once in a conversation (E37-3), the agents of the catalog with their
// switch (E39-2), shown only: SetSubAgentEnabled switches one, then the
// user's own agents and the tools one may get (E39-3).
type SubAgentsView struct {
	MaxParallel int         `json:"maxParallel"`
	Agents      []AgentView `json:"agents,omitempty"`
	// Tools are the tools a user's agent may get: the assistant's now,
	// minus the ones a sub-agent never gets.
	Tools []ToolView `json:"tools,omitempty"`
}

// AgentView is an agent in the Sub-agents section: a standard one, or one
// of the user's with its profile, or a file of the user's in error, named
// after the file.
type AgentView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Standard: Kleia ships the agent.
	Standard bool `json:"standard"`
	Enabled  bool `json:"enabled"`
	// Tools, Model ("": the conversation's) and Prompt: a user's agent.
	Tools  []string `json:"tools,omitempty"`
	Model  string   `json:"model,omitempty"`
	Prompt string   `json:"prompt,omitempty"`
	// Error: the user's file cannot be used as an agent, and why.
	Error *ErrorPayload `json:"error,omitempty"`
}

// ToolView is a tool a user's agent may get, as the editor offers it.
type ToolView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// AgentCatalog lists the agents of the Sub-agents section, turned off ones
// included (subagent.Profiles).
type AgentCatalog interface {
	Agents() []agentprofile.Profile
}

// SettingsView is everything the settings screen shows.
type SettingsView struct {
	Providers    []ProviderView   `json:"providers"`
	DefaultModel string           `json:"defaultModel"`
	Permissions  []PermissionView `json:"permissions"`
	// ContaminatedGrants are the tools that run without asking even in a
	// contaminated conversation (ADR 0079), apart from the rules.
	ContaminatedGrants []GrantView `json:"contaminatedGrants"`
	// Tools are the registered tools a dedicated grant may name.
	Tools          []string          `json:"tools"`
	AllowedFolders []string          `json:"allowedFolders"`
	Notifications  NotificationsView `json:"notifications"`
	Budget         BudgetView        `json:"budget"`
	SubAgents      SubAgentsView     `json:"subAgents"`
	Language       string            `json:"language"`
	// ExplainCommands: a model summarizes the command of a confirmation
	// (ADR 0070).
	ExplainCommands bool              `json:"explainCommands"`
	Incognito       IncognitoView     `json:"incognito"`
	Contamination   ContaminationView `json:"contamination"`
	// SafeMode: the configuration file is invalid; nothing is enabled.
	SafeMode bool `json:"safeMode"`
}

// knownProviders are offered even before they are configured.
var knownProviders = []ports.ProviderConfig{
	{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic"}, //nolint:gosec // G101: a keychain reference, never the key
	{ID: "openai", Kind: "openai", BaseURL: openai.APIURL, APIKey: "provider/openai"},
	{ID: "openrouter", Kind: "openai", BaseURL: openai.OpenRouterURL, APIKey: "provider/openrouter"},
	{ID: "lmstudio", Kind: "openai", BaseURL: openai.LMStudioURL, Local: true},
	{ID: "ollama", Kind: "openai", BaseURL: openai.OllamaURL, Local: true},
}

// ModelLister asks a provider's server which models it offers
// (catalog.Catalog).
type ModelLister interface {
	ListModels(ctx context.Context, p ports.ProviderConfig) ([]string, error)
}

// SettingsService is the only way to change the settings from the
// interface, permissions included. Every change is validated, saved to the
// configuration file and applied at once.
type SettingsService struct {
	store   SettingsStore
	secrets SecretStore
	applied func(ports.Settings)
	modules ModuleCatalog
	// connections are the sign-ins not saved yet (ADR 0028).
	connections *connections
	lister      ModelLister
	// standard are the agents Kleia ships (nil: none).
	standard AgentCatalog
	// users are the user's own agents (nil: none, E39-3).
	users *userAgents
	// drafter writes a user's agent with a model's help (nil: none, E39-4).
	drafter AgentDrafter
	// pickFolder opens the native folder picker (nil: none).
	pickFolder func() (string, error)
	// kinds are the kinds of constraints of the registered tools (nil:
	// none offered, none checked).
	kinds ToolKinds
	// tools are the registered tools' names (nil: none, ADR 0079).
	tools func() []string
	// mu serialises each save with the apply that follows it, and the
	// read-modify-write of a dedicated grant saved from a dialog
	// (SaveDefaultGrant): the last settings saved are the last applied.
	mu sync.Mutex
}

// NewSettingsService creates the service. applied is called with the saved
// settings (security core policy…); modules lists the built-in modules whose
// settings pages are generated (nil: none).
func NewSettingsService(store SettingsStore, secrets SecretStore, applied func(ports.Settings), modules ModuleCatalog) *SettingsService {
	if applied == nil {
		applied = func(ports.Settings) {}
	}
	return &SettingsService{store: store, secrets: secrets, applied: applied, modules: modules, connections: newConnections(time.Now)}
}

// WithModelLister lets the service list the models of a provider's server
// (ProviderModels). A function, not a method: Wails would bind a method.
func WithModelLister(s *SettingsService, l ModelLister) *SettingsService {
	s.lister = l
	return s
}

// WithFolderPicker lets Settings › Permissions choose a folder constraint
// with the native folder picker (ADR 0079). A function, not a method: Wails
// would bind a method.
func WithFolderPicker(s *SettingsService, pick func() (string, error)) *SettingsService {
	s.pickFolder = pick
	return s
}

// WithTargetKinds lets Settings › Permissions offer, and check at save,
// the kinds of constraints the registered tools declare (ADR 0079). A
// function, not a method: Wails would bind a method.
func WithTargetKinds(s *SettingsService, kinds ToolKinds) *SettingsService {
	s.kinds = kinds
	return s
}

// toolKinds are the kinds of the registered tools; nil without them.
func (s *SettingsService) toolKinds() map[string][]string {
	if s.kinds == nil {
		return nil
	}
	return s.kinds()
}

// PickFolder opens the native folder picker, to choose a folder constraint
// of a rule: "" when the user cancels or there is no picker.
func (s *SettingsService) PickFolder() (string, error) {
	if s.pickFolder == nil {
		return "", nil
	}
	path, err := s.pickFolder()
	if err != nil {
		return "", fail(err)
	}
	return path, nil
}

// WithStandardAgents lets the Sub-agents section list and switch the
// standard agents of the catalog (E39-2). A function, not a method: Wails
// would bind a method.
func WithStandardAgents(s *SettingsService, c AgentCatalog) *SettingsService {
	s.standard = c
	return s
}

// ProviderModels returns the models the server of a provider offers, for the
// user to pick: a provider not enabled yet is asked at its known address.
// A failure carries its code (settings.provider_unreachable…).
func (s *SettingsService) ProviderModels(ctx context.Context, id string) ([]string, error) {
	settings := s.store.Current()
	p, err := s.provider(&settings, id)
	if err != nil {
		return nil, err
	}
	if s.lister == nil {
		return nil, fail(errcode.New(errcode.SettingsProviderUnreachable, "id", id))
	}
	models, err := s.lister.ListModels(ctx, *p)
	if err != nil {
		return nil, fail(err)
	}
	return models, nil
}

// Mask hides a secret: its prefix ("sk-ant-") and its last 4 characters.
func Mask(secret string) string {
	if len(secret) < 12 {
		return "••••"
	}
	prefix := ""
	if i := strings.LastIndex(secret[:min(len(secret)-4, 10)], "-"); i > 0 {
		prefix = secret[:i+1]
	}
	return prefix + "••••" + secret[len(secret)-4:]
}

// Get returns the settings, keys masked.
func (s *SettingsService) Get(ctx context.Context) SettingsView {
	cur := s.store.Current()
	v := SettingsView{
		DefaultModel:       effectiveDefault(cur),
		AllowedFolders:     append([]string{}, cur.AllowedFolders...),
		Notifications:      NotificationsView{Native: cur.Notifications.Native, Sources: map[string]bool{}},
		Language:           cur.Language,
		ExplainCommands:    cur.ExplainsCommands(),
		Incognito:          IncognitoView(cur.Incognito),
		Contamination:      contaminationView(cur.Contamination),
		SubAgents:          s.subAgentsView(cur.SubAgents),
		SafeMode:           cur.SafeMode,
		Permissions:        []PermissionView{},
		ContaminatedGrants: grantViews(cur.ContaminatedGrants),
		Tools:              []string{},
	}
	if s.tools != nil {
		v.Tools = append(v.Tools, s.tools()...)
	}
	for k, on := range cur.Notifications.Sources {
		v.Notifications.Sources[k] = on
	}
	if b := cur.Budget; b != nil {
		v.Budget = BudgetView{MonthlyLimit: b.MonthlyLimit, Currency: b.Currency}
	}
	if v.Budget.Currency == "" {
		v.Budget.Currency = DefaultCurrency
	}
	kinds := s.toolKinds()
	for _, r := range cur.Permissions {
		view := permissionView(r)
		view.Kinds, view.PartialKinds, _ = patternKinds(r.Pattern, kinds)
		v.Permissions = append(v.Permissions, view)
	}
	seen := map[string]bool{}
	for _, p := range cur.Providers {
		seen[p.ID] = true
		v.Providers = append(v.Providers, s.providerView(ctx, p, true))
	}
	for _, p := range knownProviders {
		if !seen[p.ID] {
			v.Providers = append(v.Providers, s.providerView(ctx, p, false))
		}
	}
	return v
}

func (s *SettingsService) providerView(ctx context.Context, p ports.ProviderConfig, configured bool) ProviderView {
	v := ProviderView{
		ID: p.ID, Kind: p.Kind, BaseURL: p.BaseURL, Local: cost.IsLocal(p), Models: append([]string{}, p.Models...),
		Configured: configured, KeyRequired: p.APIKey != "",
	}
	if configured && p.APIKey != "" && s.secrets != nil {
		if key, err := s.secrets.Get(ctx, p.APIKey); err == nil && key != "" {
			v.KeyMasked = Mask(key)
		}
	}
	return v
}

func (s *SettingsService) save(settings ports.Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(settings)
}

// saveLocked saves and applies the settings, s.mu held.
func (s *SettingsService) saveLocked(settings ports.Settings) error {
	if err := s.store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	s.applied(settings)
	return nil
}

// SavePermissions replaces the permission rules. The most specific rule
// wins; an invalid pattern is refused with its code, invalid constraints
// with settings.invalid_constraint {pattern, kind}, a kind no registered
// tool of the pattern declares too.
func (s *SettingsService) SavePermissions(rules []PermissionView) error {
	out := permissionRules(rules)
	for i, rule := range out {
		if _, err := policy.New([]ports.PermissionRule{rule}); err != nil {
			return fail(policy.RuleError(err, rules[i].Pattern))
		}
	}
	if _, err := policy.New(out); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", ""))
	}
	settings := s.store.Current()
	if err := checkKinds(out, settings.Permissions, s.toolKinds()); err != nil {
		return fail(err)
	}
	settings.Permissions = out
	return s.save(settings)
}

// SaveFolders replaces the folders the files module may access.
func (s *SettingsService) SaveFolders(folders []string) error {
	clean := make([]string, 0, len(folders))
	for _, f := range folders {
		if strings.TrimSpace(f) == "" {
			return fail(errcode.New(errcode.SettingsInvalidFolder))
		}
		if !slices.Contains(clean, strings.TrimSpace(f)) {
			clean = append(clean, strings.TrimSpace(f))
		}
	}
	settings := s.store.Current()
	settings.AllowedFolders = clean
	return s.save(settings)
}

// SaveNotifications saves the notification settings.
func (s *SettingsService) SaveNotifications(n NotificationsView) error {
	settings := s.store.Current()
	settings.Notifications = ports.NotificationSettings{Native: n.Native, Sources: map[string]bool{}}
	for k, on := range n.Sources {
		settings.Notifications.Sources[k] = on
	}
	return s.save(settings)
}

// SaveExplainCommands turns on or off the summary of the commands to
// confirm (Settings › General, ADR 0070); it applies to the next request.
func (s *SettingsService) SaveExplainCommands(on bool) error {
	settings := s.store.Current()
	settings.ExplainCommands = &on
	return s.save(settings)
}

// SaveIncognito saves the switches of the incognito mode and nothing else.
// The running mode is not touched: its switches were frozen at activation.
func (s *SettingsService) SaveIncognito(v IncognitoView) error {
	settings := s.store.Current()
	settings.Incognito = ports.IncognitoSettings(v)
	return s.save(settings)
}

func contaminationView(c ports.ContaminationSettings) ContaminationView {
	v := ContaminationView{
		Sources:         map[string]bool{},
		Exceptions:      append([]string{}, c.Exceptions...),
		SessionApproval: !c.StrictSession,
	}
	for _, src := range ports.TaintSources() {
		v.Sources[string(src)] = !slices.Contains(c.Ignored, src)
	}
	return v
}

// SaveContamination saves what contaminates a conversation and whether a
// contaminated one still offers session approvals (ADR 0048). A source the
// view leaves out keeps contaminating; an invalid exception is refused with
// its code. The session approvals already given are forgotten, as with any
// change of the policy.
func (s *SettingsService) SaveContamination(v ContaminationView) error {
	out := ports.ContaminationSettings{StrictSession: !v.SessionApproval}
	for _, src := range ports.TaintSources() {
		if on, ok := v.Sources[string(src)]; ok && !on {
			out.Ignored = append(out.Ignored, src)
		}
	}
	for _, e := range v.Exceptions {
		e = strings.TrimSpace(e)
		if _, err := policy.New([]ports.PermissionRule{{Pattern: e, Level: ports.LevelAuto}}); err != nil {
			return fail(errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", e))
		}
		if !slices.Contains(out.Exceptions, e) {
			out.Exceptions = append(out.Exceptions, e)
		}
	}
	settings := s.store.Current()
	settings.Contamination = out
	return s.save(settings)
}

// SaveBudget saves the monthly budget; a zero limit removes it.
func (s *SettingsService) SaveBudget(b BudgetView) error {
	if b.MonthlyLimit < 0 {
		return fail(errcode.New(errcode.SettingsInvalidBudget))
	}
	settings := s.store.Current()
	settings.Budget = nil
	if b.MonthlyLimit > 0 {
		settings.Budget = &ports.BudgetConfig{MonthlyLimit: b.MonthlyLimit, Currency: b.Currency}
	}
	return s.save(settings)
}

// SaveSubAgents saves how many sub-agents work at once in a conversation,
// 1 to ports.MaxSubAgentsParallel; it applies from the next delegation.
func (s *SettingsService) SaveSubAgents(v SubAgentsView) error {
	if v.MaxParallel < 1 || v.MaxParallel > ports.MaxSubAgentsParallel {
		return fail(errcode.New(errcode.SettingsInvalidSubAgents, "max", strconv.Itoa(ports.MaxSubAgentsParallel)))
	}
	settings := s.store.Current()
	settings.SubAgents.MaxParallel = v.MaxParallel
	return s.save(settings)
}

// subAgentsView is the Sub-agents section: an agent the user never
// switched is on.
func (s *SettingsService) subAgentsView(cur ports.SubAgentSettings) SubAgentsView {
	v := SubAgentsView{MaxParallel: cur.MaxParallel}
	if s.standard == nil {
		return v
	}
	for _, p := range s.standard.Agents() {
		on, set := cur.Agents[p.Name]
		v.Agents = append(v.Agents, AgentView{Name: p.Name, Description: p.Description, Standard: true, Enabled: on || !set})
	}
	s.userAgentsView(&v, cur)
	return v
}

// SetSubAgentEnabled turns an agent of the catalog on or off; it applies
// from the next message. Only a switch that differs from the default (on)
// is kept; a name outside the catalog is refused with
// subagent.unknown_agent.
func (s *SettingsService) SetSubAgentEnabled(name string, enabled bool) error {
	known := s.isStandard(name) || s.isUserAgent(name)
	if !known {
		return fail(errcode.New(errcode.SubagentUnknownAgent, "agent", name))
	}
	settings := s.store.Current()
	agents := maps.Clone(settings.SubAgents.Agents)
	if enabled {
		delete(agents, name)
	} else {
		if agents == nil {
			agents = map[string]bool{}
		}
		agents[name] = false
	}
	if len(agents) == 0 {
		agents = nil
	}
	settings.SubAgents.Agents = agents
	return s.save(settings)
}

// isStandard: name is an agent Kleia ships.
func (s *SettingsService) isStandard(name string) bool {
	return s.standard != nil &&
		slices.ContainsFunc(s.standard.Agents(), func(p agentprofile.Profile) bool { return p.Name == name })
}

// effectiveDefault is the model a new conversation gets, as
// "provider/model"; "" when there is none.
func effectiveDefault(s ports.Settings) string {
	m, ok := catalog.EffectiveDefault(s)
	if !ok {
		return ""
	}
	return m.Provider + "/" + m.Model
}

// SaveDefaultModel sets the default model ("provider/model" or a model).
func (s *SettingsService) SaveDefaultModel(name string) error {
	settings := s.store.Current()
	settings.DefaultModel = strings.TrimSpace(name)
	return s.save(settings)
}

func (s *SettingsService) provider(settings *ports.Settings, id string) (*ports.ProviderConfig, error) {
	for i := range settings.Providers {
		if settings.Providers[i].ID == id {
			return &settings.Providers[i], nil
		}
	}
	for _, p := range knownProviders {
		if p.ID == id {
			settings.Providers = append(settings.Providers, p)
			return &settings.Providers[len(settings.Providers)-1], nil
		}
	}
	return nil, fail(errcode.New(errcode.SettingsUnknownProvider, "id", id))
}

// SaveProviderModels enables a provider with the given models (a local
// provider needs no key).
func (s *SettingsService) SaveProviderModels(id string, models []string) error {
	settings := s.store.Current()
	p, err := s.provider(&settings, id)
	if err != nil {
		return err
	}
	previous := p.Models
	p.Models = nil
	for _, m := range models {
		if m = strings.TrimSpace(m); m != "" && !slices.Contains(p.Models, m) {
			p.Models = append(p.Models, m)
		}
	}
	// An unticked default model is no longer the default.
	if m, ok := catalog.Resolve(settings, settings.DefaultModel); ok && m.Provider == p.ID &&
		slices.Contains(previous, m.Model) && !slices.Contains(p.Models, m.Model) {
		settings.DefaultModel = ""
	}
	// The first models the user picks become the default: a provider listed
	// earlier must not answer instead.
	if _, ok := catalog.Resolve(settings, settings.DefaultModel); !ok && len(p.Models) > 0 {
		settings.DefaultModel = p.ID + "/" + p.Models[0]
	}
	return s.save(settings)
}

// SaveProviderURL replaces a provider's address. An OpenAI-compatible
// provider needs one; an empty address clears an Anthropic override.
// The provider is enabled.
func (s *SettingsService) SaveProviderURL(id, raw string) error {
	settings := s.store.Current()
	p, err := s.provider(&settings, id)
	if err != nil {
		return err
	}
	base, err := normalizeBaseURL(raw)
	if err != nil {
		return fail(err)
	}
	if p.Kind == "openai" && base == "" {
		return fail(errcode.New(errcode.SettingsInvalidURL))
	}
	p.BaseURL = base
	return s.save(settings)
}

// normalizeBaseURL accepts an absolute http or https URL, or an empty
// string. A trailing slash and a fragment are dropped. Credentials in the
// URL are refused: they would be written into the configuration file.
func normalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", fmt.Errorf("settings: %w", errcode.New(errcode.SettingsInvalidURL))
	}
	u.Fragment = ""
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

// SaveProviderKey writes a provider's API key to the system keychain; the
// configuration only keeps its reference. The provider is enabled.
func (s *SettingsService) SaveProviderKey(ctx context.Context, id, key string) error {
	settings := s.store.Current()
	p, err := s.provider(&settings, id)
	if err != nil {
		return err
	}
	if p.APIKey == "" {
		p.APIKey = ports.SecretRef("provider/" + id)
	}
	if s.secrets == nil || strings.TrimSpace(key) == "" {
		return fail(errcode.New(errcode.SettingsKeychainUnavailable))
	}
	if err := s.secrets.Set(ctx, p.APIKey, strings.TrimSpace(key)); err != nil {
		return fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
	}
	return s.save(settings)
}
