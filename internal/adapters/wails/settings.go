package wails

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/ports"
)

// SecretStore reads and writes the system keychain (keyring.Store).
type SecretStore interface {
	Get(ctx context.Context, reference ports.SecretRef) (string, error)
	Set(ctx context.Context, reference ports.SecretRef, value string) error
	Delete(ctx context.Context, reference ports.SecretRef) error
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
	// LastTest is the provider's last connection test this session (F1-4);
	// absent: not tested since the application started, or since its
	// address or key changed.
	LastTest *ProviderTestView `json:"lastTest,omitempty"`
}

// ProviderTestView is the result of a provider's connection test (F1-4):
// the models its server listed, or the cause of the failure, with a model.*
// code and the provider (model.unauthorized, model.unreachable,
// model.not_found when a ticked model is not listed, model.failed).
type ProviderTestView struct {
	OK bool `json:"ok"`
	// TestedAt is when the test ran, RFC 3339 in UTC.
	TestedAt string `json:"testedAt"`
	// Models are the chat models the server listed; null when the listing
	// failed (an empty list: it lists none).
	Models []string      `json:"models"`
	Error  *ErrorPayload `json:"error,omitempty"`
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
	Domains    []string `json:"domains,omitempty"`
	Outside    string   `json:"outside,omitempty"` // confirm (default) or forbidden
}

// permissionView is the view of a rule.
func permissionView(rule ports.PermissionRule) PermissionView {
	view := PermissionView{Pattern: rule.Pattern, Level: string(rule.Level)}
	if constraints := rule.Constraints; constraints != nil {
		view.Constraints = &ConstraintsView{Folders: slices.Clone(constraints.Folders), Accounts: slices.Clone(constraints.Accounts),
			Recipients: slices.Clone(constraints.Recipients), Domains: slices.Clone(constraints.Domains), Outside: string(constraints.Outside)}
	}
	return view
}

// permissionRules are the rules of views as they are saved: patterns
// trimmed, constraint folders absolute with "~" expanded (ADR 0079). A
// forbidden rule takes no constraints: those the interface sent back with
// it are dropped, as policy.WithRule does (a constrained rule set to
// Forbidden).
func permissionRules(views []PermissionView) []ports.PermissionRule {
	out := make([]ports.PermissionRule, 0, len(views))
	for _, view := range views {
		rule := ports.PermissionRule{Pattern: strings.TrimSpace(view.Pattern), Level: ports.PermissionLevel(view.Level)}
		if constraints := view.Constraints; constraints != nil && rule.Level != ports.LevelForbidden {
			rule.Constraints = &ports.Constraints{
				Folders: constraints.Folders, Accounts: constraints.Accounts, Recipients: constraints.Recipients, Domains: constraints.Domains,
				Outside: ports.PermissionLevel(constraints.Outside),
			}
		}
		out = append(out, rule)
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
	Tools          []string `json:"tools"`
	AllowedFolders []string `json:"allowedFolders"`
	// ArtifactsFolder is where the files the assistant makes land (ADR
	// 0088), allowed like the folders above.
	ArtifactsFolder string `json:"artifactsFolder"`
	// PresentationTemplate is the user's default presentation template
	// (F7-10); "": none.
	PresentationTemplate string `json:"presentationTemplate"`
	// PresentationTemplateError: the template is no longer inside the
	// allowed folders (settings.template_outside_folders): kept, but not
	// given to the model. Read only.
	PresentationTemplateError *ErrorPayload     `json:"presentationTemplateError,omitempty"`
	Notifications             NotificationsView `json:"notifications"`
	Budget                    BudgetView        `json:"budget"`
	SubAgents                 SubAgentsView     `json:"subAgents"`
	Language                  string            `json:"language"`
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
	ListModels(ctx context.Context, provider ports.ProviderConfig) ([]string, error)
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
	// checks are the last connection tests of the providers, this session
	// only (F1-4).
	checks *providerChecks
	// standard are the agents Kleia ships (nil: none).
	standard AgentCatalog
	// users are the user's own agents (nil: none, E39-3).
	users *userAgents
	// drafter writes a user's agent with a model's help (nil: none, E39-4).
	drafter AgentDrafter
	// pickFolder opens the native folder picker (nil: none).
	pickFolder func() (string, error)
	// pickTemplate opens the native file dialog of a presentation template
	// (nil: none).
	pickTemplate func() (string, error)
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
	return &SettingsService{store: store, secrets: secrets, applied: applied, modules: modules, connections: newConnections(time.Now), checks: newProviderChecks()}
}

// WithModelLister lets the service list the models of a provider's server,
// its connection test (TestProvider). A function, not a method: Wails would bind a method.
func WithModelLister(service *SettingsService, lister ModelLister) *SettingsService {
	service.lister = lister
	return service
}

// WithFolderPicker lets Settings › Permissions choose a folder constraint
// with the native folder picker (ADR 0079). A function, not a method: Wails
// would bind a method.
func WithFolderPicker(service *SettingsService, pick func() (string, error)) *SettingsService {
	service.pickFolder = pick
	return service
}

// WithTemplatePicker lets Settings › Allowed folders choose the default
// presentation template with the native file dialog (F7-10). A function,
// not a method: Wails would bind a method.
func WithTemplatePicker(service *SettingsService, pick func() (string, error)) *SettingsService {
	service.pickTemplate = pick
	return service
}

// WithTargetKinds lets Settings › Permissions offer, and check at save,
// the kinds of constraints the registered tools declare (ADR 0079). A
// function, not a method: Wails would bind a method.
func WithTargetKinds(service *SettingsService, kinds ToolKinds) *SettingsService {
	service.kinds = kinds
	return service
}

// toolKinds are the kinds of the registered tools; nil without them.
func (service *SettingsService) toolKinds() map[string][]string {
	if service.kinds == nil {
		return nil
	}
	return service.kinds()
}

// PickFolder opens the native folder picker, to choose a folder constraint
// of a rule: "" when the user cancels or there is no picker.
func (service *SettingsService) PickFolder() (string, error) {
	if service.pickFolder == nil {
		return "", nil
	}
	path, err := service.pickFolder()
	if err != nil {
		return "", fail(err)
	}
	return path, nil
}

// PickPresentationTemplate opens the native file dialog, filtered to .pptx
// and .potx, to choose the default presentation template: "" when the user
// cancels or there is no dialog.
func (service *SettingsService) PickPresentationTemplate() (string, error) {
	if service.pickTemplate == nil {
		return "", nil
	}
	path, err := service.pickTemplate()
	if err != nil {
		return "", fail(err)
	}
	return path, nil
}

// WithStandardAgents lets the Sub-agents section list and switch the
// standard agents of the catalog (E39-2). A function, not a method: Wails
// would bind a method.
func WithStandardAgents(service *SettingsService, agents AgentCatalog) *SettingsService {
	service.standard = agents
	return service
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
func (service *SettingsService) Get(ctx context.Context) SettingsView {
	current := service.store.Current()
	settingsView := SettingsView{
		DefaultModel:         effectiveDefault(current),
		AllowedFolders:       append([]string{}, current.AllowedFolders...),
		ArtifactsFolder:      current.ArtifactsFolder,
		PresentationTemplate: current.PresentationTemplate,
		Notifications:        NotificationsView{Native: current.Notifications.Native, Sources: map[string]bool{}},
		Language:             current.Language,
		ExplainCommands:      current.ExplainsCommands(),
		Incognito:            IncognitoView(current.Incognito),
		Contamination:        contaminationView(current.Contamination),
		SubAgents:            service.subAgentsView(current.SubAgents),
		SafeMode:             current.SafeMode,
		Permissions:          []PermissionView{},
		ContaminatedGrants:   grantViews(current.ContaminatedGrants),
		Tools:                []string{},
	}
	if current.PresentationTemplate != "" {
		if err := checkTemplate(current, current.PresentationTemplate); err != nil {
			settingsView.PresentationTemplateError = payload(err)
		}
	}
	if service.tools != nil {
		settingsView.Tools = append(settingsView.Tools, service.tools()...)
	}
	for key, on := range current.Notifications.Sources {
		settingsView.Notifications.Sources[key] = on
	}
	if budget := current.Budget; budget != nil {
		settingsView.Budget = BudgetView{MonthlyLimit: budget.MonthlyLimit, Currency: budget.Currency}
	}
	if settingsView.Budget.Currency == "" {
		settingsView.Budget.Currency = DefaultCurrency
	}
	kinds := service.toolKinds()
	for _, rule := range current.Permissions {
		view := permissionView(rule)
		view.Kinds, view.PartialKinds, _ = patternKinds(rule.Pattern, kinds)
		settingsView.Permissions = append(settingsView.Permissions, view)
	}
	seen := map[string]bool{}
	for _, provider := range current.Providers {
		seen[provider.ID] = true
		settingsView.Providers = append(settingsView.Providers, service.providerView(ctx, provider, true))
	}
	for _, provider := range knownProviders {
		if !seen[provider.ID] {
			settingsView.Providers = append(settingsView.Providers, service.providerView(ctx, provider, false))
		}
	}
	return settingsView
}

func (service *SettingsService) providerView(ctx context.Context, provider ports.ProviderConfig, configured bool) ProviderView {
	view := ProviderView{
		ID: provider.ID, Kind: provider.Kind, BaseURL: provider.BaseURL, Local: cost.IsLocal(provider), Models: append([]string{}, provider.Models...),
		Configured: configured, KeyRequired: provider.APIKey != "",
	}
	if configured && provider.APIKey != "" && service.secrets != nil {
		if key, err := service.secrets.Get(ctx, provider.APIKey); err == nil && key != "" {
			view.KeyMasked = Mask(key)
		}
	}
	if check, ok := service.checks.lastOf(provider.ID); ok {
		test := testView(provider, check)
		view.LastTest = &test
	}
	return view
}

// UpdateSettings changes the settings outside the settings window (the
// viewer's "don't ask again", F7-12): read, changed by change, saved and
// applied under the lock of every save, so a change made at the same time
// is never lost. A change that fails saves nothing, and its error is
// returned as it is. Refused while a change
// of the file made outside Kleia waits. A function, not a method: Wails
// would bind a method.
func UpdateSettings(service *SettingsService, change func(*ports.Settings) error) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	if pending, ok := service.store.(pendingChange); ok {
		if _, waiting := pending.Pending(); waiting {
			return fail(errcode.New(errcode.SettingsChangePending))
		}
	}
	settings := service.store.Current()
	if err := change(&settings); err != nil {
		return err
	}
	return service.saveLocked(settings)
}

func (service *SettingsService) save(settings ports.Settings) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.saveLocked(settings)
}

// saveLocked saves and applies the settings, service.mu held.
func (service *SettingsService) saveLocked(settings ports.Settings) error {
	if err := service.store.Save(settings); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalid, err))
	}
	service.applied(settings)
	return nil
}

// SavePermissions replaces the permission rules. The most specific rule
// wins; an invalid pattern is refused with its code, invalid constraints
// with settings.invalid_constraint {pattern, kind}, a kind no registered
// tool of the pattern declares too.
func (service *SettingsService) SavePermissions(rules []PermissionView) error {
	out := permissionRules(rules)
	for i, rule := range out {
		if _, err := policy.New([]ports.PermissionRule{rule}); err != nil {
			return fail(policy.RuleError(err, rules[i].Pattern))
		}
	}
	if _, err := policy.New(out); err != nil {
		return fail(errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", ""))
	}
	settings := service.store.Current()
	if err := checkKinds(out, settings.Permissions, service.toolKinds()); err != nil {
		return fail(err)
	}
	settings.Permissions = out
	return service.save(settings)
}

// SaveFolders replaces the folders the files module may access.
func (service *SettingsService) SaveFolders(folders []string) error {
	clean := make([]string, 0, len(folders))
	for _, folder := range folders {
		if strings.TrimSpace(folder) == "" {
			return fail(errcode.New(errcode.SettingsInvalidFolder))
		}
		if !slices.Contains(clean, strings.TrimSpace(folder)) {
			clean = append(clean, strings.TrimSpace(folder))
		}
	}
	settings := service.store.Current()
	settings.AllowedFolders = clean
	return service.save(settings)
}

// SaveArtifactsFolder changes the folder where the files the assistant
// makes land (ADR 0088): an absolute path, created on first use. Anything
// else is settings.invalid_folder.
func (service *SettingsService) SaveArtifactsFolder(folder string) error {
	clean := strings.TrimSpace(folder)
	if clean == "" || !filepath.IsAbs(clean) {
		return fail(errcode.New(errcode.SettingsInvalidFolder))
	}
	settings := service.store.Current()
	settings.ArtifactsFolder = filepath.Clean(clean)
	return service.save(settings)
}

// SavePresentationTemplate sets the user's default presentation template
// (F7-10); "" clears it. A file that is not a .pptx or .potx is refused with
// settings.template_not_presentation {path}, one outside the allowed folders
// with settings.template_outside_folders {path}; a refused path leaves the
// setting as it was.
func (service *SettingsService) SavePresentationTemplate(path string) error {
	clean := strings.TrimSpace(path)
	settings := service.store.Current()
	if clean != "" {
		if err := checkTemplate(settings, clean); err != nil {
			return fail(err)
		}
		clean = filepath.Clean(clean)
	}
	settings.PresentationTemplate = clean
	return service.save(settings)
}

// checkTemplate checks a presentation template against the settings: a
// .pptx or .potx inside the allowed folders, resolved as code.run resolves
// its inputs ("~" expanded, symbolic links followed).
func checkTemplate(settings ports.Settings, path string) error {
	if !ports.IsPresentationTemplate(path) {
		return fmt.Errorf("settings: %w", errcode.New(errcode.SettingsTemplateNotPresentation, "path", path))
	}
	guard, err := fsguard.New(settings.Folders(), nil)
	if err != nil {
		return errcode.Wrap(errcode.SettingsTemplateOutsideFolders, err, "path", path)
	}
	if _, err := guard.Check(path, fsguard.Read); err != nil {
		return errcode.Wrap(errcode.SettingsTemplateOutsideFolders, err, "path", path)
	}
	return nil
}

// SaveNotifications saves the notification settings.
func (service *SettingsService) SaveNotifications(notifications NotificationsView) error {
	settings := service.store.Current()
	settings.Notifications = ports.NotificationSettings{Native: notifications.Native, Sources: map[string]bool{}}
	for key, on := range notifications.Sources {
		settings.Notifications.Sources[key] = on
	}
	return service.save(settings)
}

// SaveExplainCommands turns on or off the summary of the commands to
// confirm (Settings › General, ADR 0070); it applies to the next request.
func (service *SettingsService) SaveExplainCommands(enabled bool) error {
	settings := service.store.Current()
	settings.ExplainCommands = &enabled
	return service.save(settings)
}

// SaveIncognito saves the switches of the incognito mode and nothing else.
// The running mode is not touched: its switches were frozen at activation.
func (service *SettingsService) SaveIncognito(view IncognitoView) error {
	settings := service.store.Current()
	settings.Incognito = ports.IncognitoSettings(view)
	return service.save(settings)
}

func contaminationView(contamination ports.ContaminationSettings) ContaminationView {
	view := ContaminationView{
		Sources:         map[string]bool{},
		Exceptions:      append([]string{}, contamination.Exceptions...),
		SessionApproval: !contamination.StrictSession,
	}
	for _, source := range ports.TaintSources() {
		view.Sources[string(source)] = !slices.Contains(contamination.Ignored, source)
	}
	return view
}

// SaveContamination saves what contaminates a conversation and whether a
// contaminated one still offers session approvals (ADR 0048). A source the
// view leaves out keeps contaminating; an invalid exception is refused with
// its code. The session approvals already given are forgotten, as with any
// change of the policy.
func (service *SettingsService) SaveContamination(view ContaminationView) error {
	out := ports.ContaminationSettings{StrictSession: !view.SessionApproval}
	for _, source := range ports.TaintSources() {
		if on, ok := view.Sources[string(source)]; ok && !on {
			out.Ignored = append(out.Ignored, source)
		}
	}
	for _, exception := range view.Exceptions {
		exception = strings.TrimSpace(exception)
		if _, err := policy.New([]ports.PermissionRule{{Pattern: exception, Level: ports.LevelAuto}}); err != nil {
			return fail(errcode.Wrap(errcode.SettingsInvalidPattern, err, "pattern", exception))
		}
		if !slices.Contains(out.Exceptions, exception) {
			out.Exceptions = append(out.Exceptions, exception)
		}
	}
	settings := service.store.Current()
	settings.Contamination = out
	return service.save(settings)
}

// SaveBudget saves the monthly budget; a zero limit removes it.
func (service *SettingsService) SaveBudget(budget BudgetView) error {
	if budget.MonthlyLimit < 0 {
		return fail(errcode.New(errcode.SettingsInvalidBudget))
	}
	settings := service.store.Current()
	settings.Budget = nil
	if budget.MonthlyLimit > 0 {
		settings.Budget = &ports.BudgetConfig{MonthlyLimit: budget.MonthlyLimit, Currency: budget.Currency}
	}
	return service.save(settings)
}

// SaveSubAgents saves how many sub-agents work at once in a conversation,
// 1 to ports.MaxSubAgentsParallel; it applies from the next delegation.
func (service *SettingsService) SaveSubAgents(view SubAgentsView) error {
	if view.MaxParallel < 1 || view.MaxParallel > ports.MaxSubAgentsParallel {
		return fail(errcode.New(errcode.SettingsInvalidSubAgents, "max", strconv.Itoa(ports.MaxSubAgentsParallel)))
	}
	settings := service.store.Current()
	settings.SubAgents.MaxParallel = view.MaxParallel
	return service.save(settings)
}

// subAgentsView is the Sub-agents section: an agent the user never
// switched is on.
func (service *SettingsService) subAgentsView(current ports.SubAgentSettings) SubAgentsView {
	view := SubAgentsView{MaxParallel: current.MaxParallel}
	if service.standard == nil {
		return view
	}
	for _, profile := range service.standard.Agents() {
		on, set := current.Agents[profile.Name]
		view.Agents = append(view.Agents, AgentView{Name: profile.Name, Description: profile.Description, Standard: true, Enabled: on || !set})
	}
	service.userAgentsView(&view, current)
	return view
}

// SetSubAgentEnabled turns an agent of the catalog on or off; it applies
// from the next message. Only a switch that differs from the default (on)
// is kept; a name outside the catalog is refused with
// subagent.unknown_agent.
func (service *SettingsService) SetSubAgentEnabled(name string, enabled bool) error {
	known := service.isStandard(name) || service.isUserAgent(name)
	if !known {
		return fail(errcode.New(errcode.SubagentUnknownAgent, "agent", name))
	}
	settings := service.store.Current()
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
	return service.save(settings)
}

// isStandard: name is an agent Kleia ships.
func (service *SettingsService) isStandard(name string) bool {
	return service.standard != nil &&
		slices.ContainsFunc(service.standard.Agents(), func(profile agentprofile.Profile) bool { return profile.Name == name })
}

// effectiveDefault is the model a new conversation gets, as
// "provider/model"; "" when there is none.
func effectiveDefault(settings ports.Settings) string {
	model, ok := catalog.EffectiveDefault(settings)
	if !ok {
		return ""
	}
	return model.Provider + "/" + model.Model
}

// SaveDefaultModel sets the default model ("provider/model" or a model).
func (service *SettingsService) SaveDefaultModel(name string) error {
	settings := service.store.Current()
	settings.DefaultModel = strings.TrimSpace(name)
	return service.save(settings)
}

func (service *SettingsService) provider(settings *ports.Settings, id string) (*ports.ProviderConfig, error) {
	for i := range settings.Providers {
		if settings.Providers[i].ID == id {
			return &settings.Providers[i], nil
		}
	}
	for _, provider := range knownProviders {
		if provider.ID == id {
			settings.Providers = append(settings.Providers, provider)
			return &settings.Providers[len(settings.Providers)-1], nil
		}
	}
	return nil, fail(errcode.New(errcode.SettingsUnknownProvider, "id", id))
}

// SaveProviderModels enables a provider with the given models (a local
// provider needs no key).
func (service *SettingsService) SaveProviderModels(id string, models []string) error {
	settings := service.store.Current()
	provider, err := service.provider(&settings, id)
	if err != nil {
		return err
	}
	previous := provider.Models
	provider.Models = nil
	for _, model := range models {
		if model = strings.TrimSpace(model); model != "" && !slices.Contains(provider.Models, model) {
			provider.Models = append(provider.Models, model)
		}
	}
	// An unticked default model is no longer the default.
	if model, ok := catalog.Resolve(settings, settings.DefaultModel); ok && model.Provider == provider.ID &&
		slices.Contains(previous, model.Model) && !slices.Contains(provider.Models, model.Model) {
		settings.DefaultModel = ""
	}
	// The first models the user picks become the default: a provider listed
	// earlier must not answer instead.
	if _, ok := catalog.Resolve(settings, settings.DefaultModel); !ok && len(provider.Models) > 0 {
		settings.DefaultModel = provider.ID + "/" + provider.Models[0]
	}
	return service.save(settings)
}

// SaveProviderURL replaces a provider's address. An OpenAI-compatible
// provider needs one; an empty address clears an Anthropic override.
// The provider is enabled.
func (service *SettingsService) SaveProviderURL(id, raw string) error {
	settings := service.store.Current()
	provider, err := service.provider(&settings, id)
	if err != nil {
		return err
	}
	base, err := normalizeBaseURL(raw)
	if err != nil {
		return fail(err)
	}
	if provider.Kind == "openai" && base == "" {
		return fail(errcode.New(errcode.SettingsInvalidURL))
	}
	provider.BaseURL = base
	if err := service.save(settings); err != nil {
		return err
	}
	// The last test was of the former address.
	service.checks.forget(id)
	return nil
}

// normalizeBaseURL accepts an absolute http or https URL, or an empty
// string. A trailing slash and a fragment are dropped. Credentials in the
// URL are refused: they would be written into the configuration file.
func normalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return "", fmt.Errorf("settings: %w", errcode.New(errcode.SettingsInvalidURL))
	}
	parsed.Fragment = ""
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	return parsed.String(), nil
}

// SaveProviderKey writes a provider's API key to the system keychain; the
// configuration only keeps its reference. The provider is enabled. The key
// is then tested, and saved whatever the test says: its result is returned
// (F1-4).
func (service *SettingsService) SaveProviderKey(ctx context.Context, id, key string) (ProviderTestView, error) {
	settings := service.store.Current()
	provider, err := service.provider(&settings, id)
	if err != nil {
		return ProviderTestView{}, err
	}
	if provider.APIKey == "" {
		provider.APIKey = ports.SecretRef("provider/" + id)
	}
	if service.secrets == nil || strings.TrimSpace(key) == "" {
		return ProviderTestView{}, fail(errcode.New(errcode.SettingsKeychainUnavailable))
	}
	if err := service.secrets.Set(ctx, provider.APIKey, strings.TrimSpace(key)); err != nil {
		return ProviderTestView{}, fail(errcode.Wrap(errcode.SettingsKeychainUnavailable, err))
	}
	if err := service.save(settings); err != nil {
		return ProviderTestView{}, err
	}
	service.checks.forget(id)
	return service.test(ctx, *provider, service.checks.generationOf(id))
}
