package command

import (
	"errors"
	"fmt"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultTimeout est le délai maximum d'exécution d'un outil, si Deps n'en
// fixe pas.
const DefaultTimeout = 60 * time.Second

// toolName : au moins un préfixe (module ou plugin) et un nom, en minuscules.
var toolName = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

// Deps regroupe les dépendances du cœur.
type Deps struct {
	Policy   *policy.Policy // règles de l'utilisateur ; nil : tout est à confirmer
	Approver ports.Approver // obligatoire
	Journal  ports.Journal  // obligatoire
	Timeout  time.Duration  // délai maximum par appel ; zéro : DefaultTimeout
	Debug    bool           // journalise le contenu complet des appels
	// Incognito, optional: nil means never incognito. While it is on with the
	// audit log switch in effect, calls are not journaled (ADR 0030).
	Incognito ports.Incognito
}

// Core construit les Command et porte leur état commun : politique en
// vigueur et approbations « pour cette session ». C'est le seul constructeur
// de Command.
type Core struct {
	policy    atomic.Pointer[policy.Policy]
	approver  ports.Approver
	journal   ports.Journal
	timeout   time.Duration
	debug     bool
	incognito ports.Incognito
	grants    grants
}

// NewCore crée le cœur.
func NewCore(d Deps) (*Core, error) {
	if d.Approver == nil || d.Journal == nil {
		return nil, errors.New("command : Approver et Journal sont obligatoires")
	}
	c := &Core{approver: d.Approver, journal: d.Journal, timeout: d.Timeout, debug: d.Debug, incognito: d.Incognito}
	if c.timeout <= 0 {
		c.timeout = DefaultTimeout
	}
	c.policy.Store(d.Policy)
	return c, nil
}

// SetPolicy remplace la politique, après une modification des réglages par
// l'utilisateur. Les approbations « pour cette session » sont oubliées.
func (c *Core) SetPolicy(p *policy.Policy) {
	c.policy.Store(p)
	c.grants.reset()
}

// Policy renvoie la politique en vigueur.
func (c *Core) Policy() *policy.Policy {
	return c.policy.Load()
}

// Wrap vérifie la déclaration d'un handler et l'enveloppe dans une Command.
// La spécification, les effets et le schéma sont lus une seule fois, ici.
func (c *Core) Wrap(h Handler) (*Command, error) {
	if c == nil || c.approver == nil || h == nil {
		return nil, errors.New("command : cœur ou handler absent")
	}
	spec := h.Spec()
	if !toolName.MatchString(spec.Name) {
		return nil, fmt.Errorf("command : nom d'outil invalide %q (attendu prefixe.nom)", spec.Name)
	}
	effects := h.Effects()
	if !effects.valid() {
		return nil, fmt.Errorf("command : %s : effets non déclarés", spec.Name)
	}
	schema, err := compileSchema(spec.Name, spec.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("command : %s : %w", spec.Name, err)
	}
	prepare, _ := h.(Preparer)
	return &Command{core: c, handler: h, prepare: prepare, spec: spec, effects: effects, schema: schema}, nil
}

// grants retient les approbations « pour cette session », par conversation et
// par outil. Elles ne valent jamais dans une conversation contaminée.
type grants struct {
	mu  sync.Mutex
	set map[grantKey]struct{}
}

type grantKey struct {
	conversation ports.ConversationID
	tool         string
}

func (g *grants) add(conv ports.ConversationID, tool string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.set == nil {
		g.set = make(map[grantKey]struct{})
	}
	g.set[grantKey{conv, tool}] = struct{}{}
}

func (g *grants) has(conv ports.ConversationID, tool string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.set[grantKey{conv, tool}]
	return ok
}

func (g *grants) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.set = nil
}
