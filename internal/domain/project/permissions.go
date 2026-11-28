package project

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The project's permissions (E30-3, ADR 0082 § Permissions): its rules, a
// ceiling under the user's over its conversations, and its dedicated
// grants of contaminated conversations. They are read live by the security
// core: a change applies at once to every conversation of the project,
// whose session approvals are forgotten. A rule a change leaves a
// conversation above is clamped at runtime, never dropped.

// ToolLevels returns the level of each registered tool in the project
// (policy.ProjectLevels), the user's level as the default.
func (s *Service) ToolLevels(ctx context.Context, id ports.ProjectID) ([]policy.ToolLevel, ports.Project, error) {
	p, err := s.Get(ctx, id)
	if err != nil {
		return nil, ports.Project{}, err
	}
	levels, err := s.d.Ceiling().ProjectLevels(p.Permissions, s.d.Tools())
	if err != nil {
		return nil, ports.Project{}, fmt.Errorf("project: %w", policy.RuleError(err, ""))
	}
	return levels, p, nil
}

// SetPermissions replaces the project's rules. They may only restrict the
// user's: a rule that makes a registered tool looser is refused with
// settings.above_ceiling {pattern, tool}; an invalid one with
// settings.invalid_pattern or settings.invalid_constraint.
func (s *Service) SetPermissions(ctx context.Context, id ports.ProjectID, rules []ports.PermissionRule) error {
	return s.setRules(ctx, id, func([]ports.PermissionRule) ([]ports.PermissionRule, error) {
		return ports.ClonePermissions(rules), nil
	})
}

// SetToolLevel gives one tool a level in the project: an exact rule for
// it, added or replacing the one it had, with its constraints unless the
// level is forbidden (policy.WithLevel). Checked as SetPermissions.
func (s *Service) SetToolLevel(ctx context.Context, id ports.ProjectID, tool string, level ports.PermissionLevel) error {
	tool = strings.TrimSpace(tool)
	return s.setRules(ctx, id, func(rules []ports.PermissionRule) ([]ports.PermissionRule, error) {
		return policy.WithLevel(rules, tool, level), nil
	})
}

// SetToolConstraints gives one tool constraints in the project (ADR 0079):
// its exact rule gets them, added at the tool's current level in the
// project when it had none; nil removes them. Checked as SetPermissions.
func (s *Service) SetToolConstraints(ctx context.Context, id ports.ProjectID, tool string, c *ports.Constraints) error {
	tool = strings.TrimSpace(tool)
	return s.setRules(ctx, id, func(rules []ports.PermissionRule) ([]ports.PermissionRule, error) {
		i := slices.IndexFunc(rules, func(r ports.PermissionRule) bool { return r.Pattern == tool })
		if i < 0 {
			effective, err := s.d.Ceiling().WithProject(rules, nil)
			if err != nil {
				return nil, policy.RuleError(err, "")
			}
			return append(rules, ports.PermissionRule{Pattern: tool, Level: effective.Level(tool).Level, Constraints: c.Clone()}), nil
		}
		rules[i].Constraints = c.Clone()
		return rules, nil
	})
}

// SetContaminatedGrants replaces the project's dedicated grants (ADR
// 0079): the tools that run without asking in its conversations, even once
// contaminated. An invalid grant is settings.invalid_grant {tool}.
func (s *Service) SetContaminatedGrants(ctx context.Context, id ports.ProjectID, grants []ports.Grant) error {
	if err := policy.CheckGrants(grants); err != nil {
		return err //nolint:wrapcheck // a coded error
	}
	if _, err := s.update(ctx, id, func(p *ports.Project) error {
		p.ContaminatedGrants = ports.CloneGrants(grants)
		return nil
	}); err != nil {
		return err
	}
	return s.forgetAll(ctx, id)
}

// GrantRule saves a rule the user granted "this project" from a
// permission request (ADR 0082), in place of the exact rule of its
// pattern, checked as SetPermissions.
func (s *Service) GrantRule(ctx context.Context, id ports.ProjectID, rule ports.PermissionRule) error {
	return s.setRules(ctx, id, func(rules []ports.PermissionRule) ([]ports.PermissionRule, error) {
		return policy.WithRule(rules, rule), nil
	})
}

// GrantContaminated saves a dedicated grant the user granted "this
// project" ("yes, always, even in contaminated conversations"), in place
// of the one of its tool.
func (s *Service) GrantContaminated(ctx context.Context, id ports.ProjectID, grant ports.Grant) error {
	p, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	return s.SetContaminatedGrants(ctx, id, policy.WithGrant(p.ContaminatedGrants, grant))
}

// setRules changes the project's rules in one read-modify-write, checked
// against the user's (policy.CheckWithin), then forgets the session
// approvals of its conversations.
func (s *Service) setRules(ctx context.Context, id ports.ProjectID, change func([]ports.PermissionRule) ([]ports.PermissionRule, error)) error {
	if _, err := s.update(ctx, id, func(p *ports.Project) error {
		rules, err := change(ports.ClonePermissions(p.Permissions))
		if err != nil {
			return err
		}
		if err := policy.CheckWithin(s.d.Ceiling(), rules, s.d.Tools()); err != nil {
			return err //nolint:wrapcheck // a coded error
		}
		p.Permissions = rules
		return nil
	}); err != nil {
		return err
	}
	return s.forgetAll(ctx, id)
}

// forgetAll forgets the session approvals of every conversation of the
// project: its permissions changed.
func (s *Service) forgetAll(ctx context.Context, id ports.ProjectID) error {
	if s.d.Forget == nil {
		return nil
	}
	convs, err := s.d.Store.ConversationsOf(ctx, id)
	if err != nil {
		return coded(err)
	}
	for _, c := range convs {
		s.d.Forget(c)
	}
	return nil
}

// refuseIn is the error of a grant for a conversation in no project.
func refuseIn(conv ports.ConversationID) error {
	return fmt.Errorf("project: %w", errcode.Wrap(errcode.CommandGrantUnsaved, fmt.Errorf("the conversation %s belongs to no project", conv)))
}
