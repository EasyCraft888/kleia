package wails

import (
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// GrantView is a dedicated grant of contaminated conversations (ADR
// 0079): the tool runs without asking, even in a contaminated
// conversation. Its constraints, when it has any, are kept as they are.
type GrantView struct {
	Tool       string   `json:"tool"`
	Folders    []string `json:"folders,omitempty"`
	Accounts   []string `json:"accounts,omitempty"`
	Recipients []string `json:"recipients,omitempty"`
	Domains    []string `json:"domains,omitempty"`
}

func grantViews(grants []ports.Grant) []GrantView {
	out := make([]GrantView, 0, len(grants))
	for _, grant := range grants {
		view := GrantView{Tool: grant.Tool}
		if constraints := grant.Constraints; constraints != nil {
			view.Folders, view.Accounts, view.Recipients = slices.Clone(constraints.Folders), slices.Clone(constraints.Accounts), slices.Clone(constraints.Recipients)
			view.Domains = slices.Clone(constraints.Domains)
		}
		out = append(out, view)
	}
	return out
}

// grantsOf reads the grants of the interface and checks them: an invalid
// one is settings.invalid_grant {tool}.
func grantsOf(views []GrantView) ([]ports.Grant, error) {
	out := make([]ports.Grant, 0, len(views))
	for _, view := range views {
		grant := ports.Grant{Tool: strings.TrimSpace(view.Tool)}
		constraints := &ports.Constraints{
			Folders: slices.Clone(view.Folders), Accounts: slices.Clone(view.Accounts), Recipients: slices.Clone(view.Recipients),
			Domains: slices.Clone(view.Domains),
		}
		if !constraints.Empty() {
			grant.Constraints = constraints
		}
		out = append(out, grant)
	}
	if err := policy.CheckGrants(out); err != nil {
		return nil, fail(err)
	}
	return out, nil
}

// refuseUngrantable refuses a new grant of a tool ok says no to (once-only,
// forbidden or unknown) with settings.invalid_grant {tool}; one already held
// is kept, so the others can still be revoked. Nil ok accepts any.
func refuseUngrantable(grants, held []ports.Grant, ok func(string) bool) error {
	if ok == nil {
		return nil
	}
	for _, grant := range grants {
		kept := slices.ContainsFunc(held, func(held ports.Grant) bool { return held.Tool == grant.Tool })
		if !kept && !ok(grant.Tool) {
			return fail(errcode.New(errcode.SettingsInvalidGrant, "tool", grant.Tool))
		}
	}
	return nil
}

// WithTools lets Settings › Permissions offer the tools a dedicated grant
// may name (ADR 0079): registered, neither once-only nor forbidden. The
// save refuses any other. A function, not a method: Wails would bind a
// method.
func WithTools(service *SettingsService, tools func() []string) *SettingsService {
	service.tools = tools
	return service
}

// pendingChange is a store that holds an external change of the file
// awaiting the user's approval (yamlconfig.Store).
type pendingChange interface {
	Pending() (ports.ConfigChange, bool)
}

// SaveDefaultGrant saves a dedicated grant chosen in an approval dialog
// ("yes, always, even in contaminated conversations" for the user's
// defaults, ADR 0079), in place of its tool's, and applies the settings at
// once. The read, the write and the apply hold the lock of every save, so
// a concurrent change of the settings is never lost. While an external
// change of the file waits for approval, it is refused with
// settings.change_pending. A function, not a method: Wails would bind a
// method.
func SaveDefaultGrant(service *SettingsService, grant ports.Grant) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	if change, ok := service.store.(pendingChange); ok {
		if _, pending := change.Pending(); pending {
			return fail(errcode.New(errcode.SettingsChangePending))
		}
	}
	settings := service.store.Current()
	settings.ContaminatedGrants = policy.WithGrant(settings.ContaminatedGrants, grant)
	if err := policy.CheckGrants(settings.ContaminatedGrants); err != nil {
		return fail(err)
	}
	return service.saveLocked(settings)
}

// SaveContaminatedGrants replaces the dedicated grants of the user's
// defaults (ADR 0079): the tools that run without asking, even in a
// contaminated conversation. An invalid grant is refused with
// settings.invalid_grant {tool}. They apply at once.
func (service *SettingsService) SaveContaminatedGrants(grants []GrantView) error {
	out, err := grantsOf(grants)
	if err != nil {
		return err
	}
	if service.tools != nil {
		names := service.tools()
		held := service.store.Current().ContaminatedGrants
		if err := refuseUngrantable(out, held, func(tool string) bool { return slices.Contains(names, tool) }); err != nil {
			return err
		}
	}
	settings := service.store.Current()
	settings.ContaminatedGrants = out
	return service.save(settings)
}
