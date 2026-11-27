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
}

func grantViews(grants []ports.Grant) []GrantView {
	out := make([]GrantView, 0, len(grants))
	for _, g := range grants {
		v := GrantView{Tool: g.Tool}
		if c := g.Constraints; c != nil {
			v.Folders, v.Accounts, v.Recipients = slices.Clone(c.Folders), slices.Clone(c.Accounts), slices.Clone(c.Recipients)
		}
		out = append(out, v)
	}
	return out
}

// grantsOf reads the grants of the interface and checks them: an invalid
// one is settings.invalid_grant {tool}.
func grantsOf(views []GrantView) ([]ports.Grant, error) {
	out := make([]ports.Grant, 0, len(views))
	for _, v := range views {
		g := ports.Grant{Tool: strings.TrimSpace(v.Tool)}
		if len(v.Folders)+len(v.Accounts)+len(v.Recipients) > 0 {
			g.Constraints = &ports.Constraints{
				Folders: slices.Clone(v.Folders), Accounts: slices.Clone(v.Accounts), Recipients: slices.Clone(v.Recipients),
			}
		}
		out = append(out, g)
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
	for _, g := range grants {
		kept := slices.ContainsFunc(held, func(h ports.Grant) bool { return h.Tool == g.Tool })
		if !kept && !ok(g.Tool) {
			return fail(errcode.New(errcode.SettingsInvalidGrant, "tool", g.Tool))
		}
	}
	return nil
}

// WithTools lets Settings › Permissions offer the tools a dedicated grant
// may name (ADR 0079): registered, neither once-only nor forbidden. The
// save refuses any other. A function, not a method: Wails would bind a
// method.
func WithTools(s *SettingsService, tools func() []string) *SettingsService {
	s.tools = tools
	return s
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
func SaveDefaultGrant(s *SettingsService, g ports.Grant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.store.(pendingChange); ok {
		if _, pending := p.Pending(); pending {
			return fail(errcode.New(errcode.SettingsChangePending))
		}
	}
	settings := s.store.Current()
	settings.ContaminatedGrants = policy.WithGrant(settings.ContaminatedGrants, g)
	if err := policy.CheckGrants(settings.ContaminatedGrants); err != nil {
		return fail(err)
	}
	return s.saveLocked(settings)
}

// SaveContaminatedGrants replaces the dedicated grants of the user's
// defaults (ADR 0079): the tools that run without asking, even in a
// contaminated conversation. An invalid grant is refused with
// settings.invalid_grant {tool}. They apply at once.
func (s *SettingsService) SaveContaminatedGrants(grants []GrantView) error {
	out, err := grantsOf(grants)
	if err != nil {
		return err
	}
	if s.tools != nil {
		names := s.tools()
		held := s.store.Current().ContaminatedGrants
		if err := refuseUngrantable(out, held, func(t string) bool { return slices.Contains(names, t) }); err != nil {
			return err
		}
	}
	settings := s.store.Current()
	settings.ContaminatedGrants = out
	return s.save(settings)
}
