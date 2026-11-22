package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// Le monde partagé : le cœur (politique, Command, registre) assemblé avec les
// doublures de commandtest. Les étapes des autres domaines (agent…) s'en
// servent pour exécuter de vrais outils à travers leur Command.

// testTimeout est le délai maximum d'un outil dans les scénarios, court pour
// que « délai dépassé » se joue vite.
const testTimeout = 100 * time.Millisecond

// coreWorld est l'état du cœur pour un scénario.
type coreWorld struct {
	rules    []ports.PermissionRule
	handlers map[string]*commandtest.Handler
	order    []string // ordre de déclaration des outils
	log      *commandtest.Log
	approver *commandtest.Approver
	journal  *commandtest.Journal
	// incognito is nil unless a scenario turns incognito on (E15-2).
	incognito ports.Incognito

	core     *command.Core
	registry *registry.Registry
	buildErr error

	contaminated bool
	result       command.Result
	execErr      error
	called       bool
}

// world est le cœur du scénario en cours. Les scénarios s'exécutent l'un
// après l'autre : il est réinitialisé avant chacun.
var world *coreWorld

func newCoreWorld() *coreWorld {
	log := &commandtest.Log{}
	return &coreWorld{
		handlers: make(map[string]*commandtest.Handler),
		log:      log,
		approver: &commandtest.Approver{Log: log},
		journal:  &commandtest.Journal{Log: log},
	}
}

// build assemble le cœur à la première action, une fois les règles et les
// outils déclarés.
func (w *coreWorld) build() error {
	if w.core != nil || w.buildErr != nil {
		return w.buildErr
	}
	w.buildErr = func() error {
		p, err := policy.New(w.rules)
		if err != nil {
			return fmt.Errorf("politique : %w", err)
		}
		c, err := command.NewCore(command.Deps{Policy: p, Approver: w.approver, Journal: w.journal, Incognito: w.incognito, Timeout: testTimeout})
		if err != nil {
			return fmt.Errorf("cœur : %w", err)
		}
		w.core, w.registry = c, registry.New()
		for _, name := range w.order {
			cmd, err := c.Wrap(w.handlers[name])
			if err != nil {
				return fmt.Errorf("outil %s : %w", name, err)
			}
			if err := w.registry.Register(cmd); err != nil {
				return fmt.Errorf("registre : %w", err)
			}
		}
		return nil
	}()
	return w.buildErr
}

func (w *coreWorld) handler(name string) (*commandtest.Handler, error) {
	h, ok := w.handlers[name]
	if !ok {
		return nil, fmt.Errorf("outil %q non déclaré dans le scénario", name)
	}
	return h, nil
}

func (w *coreWorld) execute(ctx context.Context, name, args string) error {
	if err := w.build(); err != nil {
		return err
	}
	inv := command.Invocation{
		Conversation: "conversation",
		Chain:        []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}},
		Contaminated: w.contaminated,
	}
	w.result, w.execErr = w.registry.Execute(ctx, inv, ports.ToolCall{ID: "appel", Name: name, Args: json.RawMessage(args)})
	w.called = true
	return nil
}

// Vocabulaire : les mots des scénarios et les valeurs du code.

var levels = map[string]ports.PermissionLevel{
	"automatique": ports.LevelAuto,
	"à confirmer": ports.LevelConfirm,
	"interdit":    ports.LevelForbidden,
}

var statuses = map[string]command.Status{
	"réussi":              command.StatusSuccess,
	"arguments invalides": command.StatusInvalidArgs,
	"interdit":            command.StatusForbidden,
	"refusé":              command.StatusRejected,
	"échec":               command.StatusFailed,
	"délai dépassé":       command.StatusTimeout,
	"annulé":              command.StatusCancelled,
	"outil inconnu":       command.StatusUnknownTool,
}

var decisions = map[string]ports.DecisionKind{
	"automatique": ports.DecisionAuto,
	"approuvé":    ports.DecisionApproved,
	"refusé":      ports.DecisionRejected,
	"interdit":    ports.DecisionForbidden,
	"aucune":      ports.DecisionNone,
}

var outcomes = map[string]ports.Outcome{
	"succès":        ports.OutcomeSuccess,
	"erreur":        ports.OutcomeError,
	"annulé":        ports.OutcomeCancelled,
	"délai dépassé": ports.OutcomeTimeout,
	"non exécuté":   ports.OutcomeNotRun,
}

var scopes = map[string]ports.Scope{
	"une fois": ports.ScopeOnce,
	"session":  ports.ScopeSession,
}

var reasons = map[string]ports.ApprovalReason{
	"la configuration": ports.ReasonPolicy,
	"la contamination": ports.ReasonContaminated,
}

func lookup[V any](m map[string]V, kind, word string) (V, error) {
	v, ok := m[word]
	if !ok {
		var zero V
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, fmt.Sprintf("%q", k))
		}
		slices.Sort(keys)
		return zero, fmt.Errorf("%s inconnu %q (attendu : %s)", kind, word, strings.Join(keys, ", "))
	}
	return v, nil
}

func beforeCounting(n *int) godog.BeforeScenarioHook {
	return func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		*n++
		return ctx, nil
	}
}

func initCore(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		world = newCoreWorld()
		return ctx, nil
	})

	// Configuration de l'utilisateur.
	sc.Step(`^une règle "([^"]+)" au niveau "([^"]+)"$`, func(pattern, word string) error {
		level, err := lookup(levels, "niveau", word)
		if err != nil {
			return err
		}
		world.rules = append(world.rules, ports.PermissionRule{Pattern: pattern, Level: level})
		return nil
	})
	sc.Step(`^les règles suivantes :$`, func(table *godog.Table) error {
		for _, row := range table.Rows[1:] {
			level, err := lookup(levels, "niveau", row.Cells[1].Value)
			if err != nil {
				return err
			}
			world.rules = append(world.rules, ports.PermissionRule{Pattern: row.Cells[0].Value, Level: level})
		}
		return nil
	})
	sc.Step(`^la conversation est contaminée$`, func() { world.contaminated = true })

	// Outils.
	sc.Step(`^un outil "([^"]+)" (en lecture seule|à effet de bord)(?: dont la sortie est (fiable|non fiable))?$`,
		func(name, impact, trust string) error {
			if _, exists := world.handlers[name]; exists {
				return fmt.Errorf("outil %q déclaré deux fois", name)
			}
			h := commandtest.NewHandler(name)
			if impact == "à effet de bord" {
				h.Impact = command.SideEffect
			}
			if trust == "non fiable" {
				h.Trust = command.Untrusted
			}
			h.OnRun = func() { world.log.Add("exécution de " + name) }
			world.handlers[name] = h
			world.order = append(world.order, name)
			return nil
		})
	sc.Step(`^l'outil "([^"]+)" attend des arguments conformes au schéma :$`, func(name string, schema *godog.DocString) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Schema = schema.Content
		return nil
	})
	sc.Step(`^l'outil "([^"]+)" répond "([^"]*)"$`, func(name, text string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Text = text
		return nil
	})
	sc.Step(`^l'outil "([^"]+)" échoue avec "([^"]*)"$`, func(name, msg string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
			return command.Output{}, errors.New(msg)
		}
		return nil
	})
	sc.Step(`^l'outil "([^"]+)" dure plus longtemps que le délai maximum$`, func(name string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		h.Fn = func(ctx context.Context, _ json.RawMessage) (command.Output, error) {
			<-ctx.Done()
			return command.Output{}, ctx.Err()
		}
		return nil
	})

	// Décisions de l'utilisateur.
	sc.Step(`^l'utilisateur approuve(?: pour (une fois|la session))?$`, func(scope string) {
		s := ports.ScopeOnce
		if scope == "la session" {
			s = ports.ScopeSession
		}
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: s}, nil
		}
	})
	sc.Step(`^l'utilisateur approuve en remplaçant les arguments par (\{.*\})$`, func(args string) {
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce, EditedArgs: json.RawMessage(args)}, nil
		}
	})
	sc.Step(`^l'utilisateur refuse(?: avec la note "([^"]*)")?$`, func(note string) {
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictRejected, Note: note}, nil
		}
	})
	sc.Step(`^l'utilisateur ne répond pas$`, func() {
		world.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{}, errors.New("fenêtre de validation fermée")
		}
	})

	// Actions.
	sc.Step(`^le modèle appelle "([^"]+)"(?: avec (.+))?$`, func(ctx context.Context, name, args string) error {
		return world.execute(ctx, name, args)
	})
	sc.Step(`^le modèle appelle "([^"]+)" et l'utilisateur annule pendant l'exécution$`, func(ctx context.Context, name string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		h.Fn = func(runCtx context.Context, _ json.RawMessage) (command.Output, error) {
			cancel()
			<-runCtx.Done()
			return command.Output{}, runCtx.Err()
		}
		return world.execute(ctx, name, "")
	})

	// Vérifications.
	sc.Step(`^l'appel se termine par "([^"]+)"$`, func(word string) error {
		want, err := lookup(statuses, "issue", word)
		if err != nil {
			return err
		}
		if !world.called {
			return errors.New("aucun appel d'outil dans le scénario")
		}
		if world.result.Status != want {
			return fmt.Errorf("issue %q, attendu %q (note : %q, erreur : %w)", world.result.Status, want, world.result.Note, world.execErr)
		}
		return nil
	})
	sc.Step(`^le modèle reçoit un message contenant "([^"]*)"$`, func(text string) error {
		if got := world.result.Text(); !strings.Contains(got, text) {
			return fmt.Errorf("message renvoyé au modèle : %q, attendu un message contenant %q", got, text)
		}
		return nil
	})
	sc.Step(`^l'outil "([^"]+)" n'est pas exécuté$`, func(name string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		if n := len(h.Calls()); n != 0 {
			return fmt.Errorf("outil exécuté %d fois", n)
		}
		return nil
	})
	sc.Step(`^l'outil "([^"]+)" est exécuté avec (\{.*\})$`, func(name, args string) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		calls := h.Calls()
		if len(calls) != 1 {
			return fmt.Errorf("outil exécuté %d fois, attendu 1", len(calls))
		}
		if !sameJSON(calls[0], json.RawMessage(args)) {
			return fmt.Errorf("arguments reçus %s, attendu %s", calls[0], args)
		}
		return nil
	})
	sc.Step(`^aucune validation n'est demandée$`, func() error {
		if n := len(world.approver.Requests()); n != 0 {
			return fmt.Errorf("%d demande(s) de validation", n)
		}
		return nil
	})
	sc.Step(`^une validation est demandée à cause de (la configuration|la contamination)$`, func(word string) error {
		req, err := lastApproval()
		if err != nil {
			return err
		}
		want, err := lookup(reasons, "raison", word)
		if err != nil {
			return err
		}
		if req.Reason != want {
			return fmt.Errorf("raison %q, attendu %q", req.Reason, want)
		}
		return nil
	})
	sc.Step(`^la validation propose seulement la portée "([^"]+)"$`, func(word string) error {
		return expectScopes([]string{word})
	})
	sc.Step(`^la validation propose les portées "([^"]+)" et "([^"]+)"$`, func(a, b string) error {
		return expectScopes([]string{a, b})
	})
	sc.Step(`^le résultat (est|n'est pas) marqué non fiable$`, func(is string) error {
		if want := is == "est"; world.result.Untrusted != want {
			return fmt.Errorf("non fiable = %v, attendu %v", world.result.Untrusted, want)
		}
		return nil
	})
	sc.Step(`^les étapes se déroulent dans l'ordre :$`, func(table *godog.Table) error {
		want := make([]string, 0, len(table.Rows))
		for _, row := range table.Rows {
			want = append(want, row.Cells[0].Value)
		}
		got := translateSteps(world.log.Steps())
		if !slices.Equal(got, want) {
			return fmt.Errorf("étapes %q, attendu %q", got, want)
		}
		return nil
	})
	sc.Step(`^le journal enregistre l'appel avec la décision "([^"]+)" et l'issue "([^"]+)"$`, func(d, o string) error {
		decision, err := lookup(decisions, "décision", d)
		if err != nil {
			return err
		}
		outcome, err := lookup(outcomes, "issue", o)
		if err != nil {
			return err
		}
		entries := world.journal.Entries()
		if len(entries) != 1 {
			return fmt.Errorf("%d entrée(s) au journal, attendu 1", len(entries))
		}
		if e := entries[0]; e.Decision != decision || e.Outcome != outcome {
			return fmt.Errorf("journal : décision %q et issue %q, attendu %q et %q", e.Decision, e.Outcome, decision, outcome)
		}
		return nil
	})
}

func lastApproval() (ports.ApprovalRequest, error) {
	reqs := world.approver.Requests()
	if len(reqs) == 0 {
		return ports.ApprovalRequest{}, errors.New("aucune validation demandée")
	}
	return reqs[len(reqs)-1], nil
}

func expectScopes(words []string) error {
	req, err := lastApproval()
	if err != nil {
		return err
	}
	want := make([]ports.Scope, 0, len(words))
	for _, w := range words {
		s, err := lookup(scopes, "portée", w)
		if err != nil {
			return err
		}
		want = append(want, s)
	}
	if !slices.Equal(req.Scopes, want) {
		return fmt.Errorf("portées proposées %q, attendu %q", req.Scopes, want)
	}
	return nil
}

// translateSteps traduit les étapes enregistrées par les doublures dans le
// vocabulaire des scénarios.
func translateSteps(steps []string) []string {
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		switch s {
		case "approve":
			out = append(out, "validation")
		default:
			out = append(out, s)
		}
	}
	return out
}

func sameJSON(a, b json.RawMessage) bool {
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	ja, _ := json.Marshal(va)
	jb, _ := json.Marshal(vb)
	return string(ja) == string(jb)
}
