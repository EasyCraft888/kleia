package policy

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// DefaultLevel est le niveau d'un outil qu'aucune règle ne vise.
const DefaultLevel = ports.LevelConfirm

// pattern : nom d'outil exact (files.delete), motif (files.*, docker.images.*)
// ou joker universel (*).
var pattern = regexp.MustCompile(`^(\*|[a-z0-9_]+(\.[a-z0-9_]+)*\.\*|[a-z0-9_]+(\.[a-z0-9_]+)+)$`)

// Match est le niveau retenu pour un outil et la règle qui l'a fixé.
type Match struct {
	Level   ports.PermissionLevel
	Pattern string // vide : aucune règle, niveau par défaut
}

type wildcard struct {
	prefix  string // « files. » pour files.*, vide pour *
	pattern string
	level   ports.PermissionLevel
}

// Policy est un ensemble de règles validé et figé. Une Policy nil applique le
// niveau par défaut à tous les outils.
type Policy struct {
	exact     map[string]ports.PermissionLevel
	wildcards []wildcard // du préfixe le plus long au plus court
}

// New valide les règles de l'utilisateur et construit la politique.
func New(rules []ports.PermissionRule) (*Policy, error) {
	p := &Policy{exact: make(map[string]ports.PermissionLevel)}
	seen := make(map[string]bool, len(rules))
	for _, r := range rules {
		if !pattern.MatchString(r.Pattern) {
			return nil, fmt.Errorf("politique : motif invalide %q", r.Pattern)
		}
		if !validLevel(r.Level) {
			return nil, fmt.Errorf("politique : niveau invalide %q pour %q", r.Level, r.Pattern)
		}
		if seen[r.Pattern] {
			return nil, fmt.Errorf("politique : règle en double pour %q", r.Pattern)
		}
		seen[r.Pattern] = true
		if prefix, ok := strings.CutSuffix(r.Pattern, "*"); ok {
			p.wildcards = append(p.wildcards, wildcard{prefix: prefix, pattern: r.Pattern, level: r.Level})
			continue
		}
		p.exact[r.Pattern] = r.Level
	}
	sort.Slice(p.wildcards, func(i, j int) bool {
		return len(p.wildcards[i].prefix) > len(p.wildcards[j].prefix)
	})
	return p, nil
}

func validLevel(l ports.PermissionLevel) bool {
	switch l {
	case ports.LevelAuto, ports.LevelConfirm, ports.LevelForbidden:
		return true
	default:
		return false
	}
}

// Level renvoie le niveau configuré pour un outil, sans tenir compte de l'état
// de la conversation.
func (p *Policy) Level(tool string) Match {
	if p == nil {
		return Match{Level: DefaultLevel}
	}
	if level, ok := p.exact[tool]; ok {
		return Match{Level: level, Pattern: tool}
	}
	for _, w := range p.wildcards {
		if strings.HasPrefix(tool, w.prefix) {
			return Match{Level: w.level, Pattern: w.pattern}
		}
	}
	return Match{Level: DefaultLevel}
}

// Forbidden indique si un outil est interdit par la configuration. Un outil
// interdit n'est jamais proposé au modèle.
func (p *Policy) Forbidden(tool string) bool {
	return p.Level(tool).Level == ports.LevelForbidden
}

// WithDefaults builds the policy of the user's rules, plus default rules for
// the tools no rule of the user matches (core tools that need no validation
// of their own). A rule of the user always wins, wildcards included.
func WithDefaults(rules []ports.PermissionRule, defaults ...ports.PermissionRule) (*Policy, error) {
	user, err := New(rules)
	if err != nil {
		return nil, err
	}
	var extra []ports.PermissionRule
	for _, d := range defaults {
		if user.Level(d.Pattern).Pattern == "" {
			extra = append(extra, d)
		}
	}
	if len(extra) == 0 {
		return user, nil
	}
	return New(append(extra, rules...))
}
