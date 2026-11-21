package command

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// digestLength est la longueur maximale, en caractères, du résumé des
// arguments enregistré dans le journal.
const digestLength = 200

// Execute exécute l'outil. Les étapes se déroulent toujours dans cet ordre :
//
//  1. intégrité : une Command non construite par le cœur refuse de s'exécuter ;
//  2. validation des arguments contre le schéma ;
//  3. résolution de la permission (contamination comprise) ;
//  4. interdit : refus immédiat ;
//  5. à confirmer : appel de l'Approver, arguments modifiés revalidés ;
//  6. exécution du handler, avec délai maximum et annulation transmise ;
//  7. journal, quelle que soit l'issue ;
//  8. marquage du résultat non fiable, par la Command ; le handler peut
//     seulement le relever (Output.External).
//
// Le Result décrit toujours l'issue à renvoyer au modèle : un refus, un échec
// ou un dépassement de délai ne sont pas des erreurs. L'erreur n'est non nulle
// que si la Command est invalide, si l'utilisateur a annulé (ctx), ou si le
// journal n'a pas pu être écrit.
func (c *Command) Execute(ctx context.Context, inv Invocation, args json.RawMessage) (Result, error) {
	// 1. Intégrité.
	if !c.Valid() {
		return Result{Status: StatusFailed, Decision: ports.DecisionNone, Note: ErrInvalidCommand.Error()}, ErrInvalidCommand
	}
	run := &execution{cmd: c, inv: inv, args: normalizeArgs(args), start: time.Now(), decision: ports.DecisionNone}
	res, err := run.steps(ctx)
	// 7. Journal, quelle que soit l'issue.
	if jerr := run.record(ctx, res); jerr != nil {
		err = errors.Join(err, jerr)
	}
	// 8. Marquage du résultat non fiable. Le handler peut seulement relever
	// la marque (Output.External), jamais l'abaisser (ADR 0011).
	res.Untrusted = run.ran && (c.effects.Output == Untrusted || res.Output.External)
	res.Decision = run.decision
	return res, err
}

// execution porte l'état d'un appel pendant son déroulé.
type execution struct {
	cmd      *Command
	inv      Invocation
	args     json.RawMessage
	start    time.Time
	decision ports.DecisionKind
	ran      bool // le handler a été appelé
}

func (e *execution) steps(ctx context.Context) (Result, error) {
	c := e.cmd
	// 2. Validation des arguments, avant toute autre étape.
	if err := c.validate(e.args); err != nil {
		return issue(StatusInvalidArgs, err)
	}

	// 3. Résolution de la permission.
	resolution := c.core.Policy().Resolve(policy.Call{
		Tool:         c.spec.Name,
		SideEffect:   c.effects.Impact == SideEffect,
		Contaminated: e.inv.Contaminated,
	})

	switch resolution.Level {
	case ports.LevelForbidden:
		// 4. Interdit.
		e.decision = ports.DecisionForbidden
		return Result{Status: StatusForbidden, Note: "outil interdit par la configuration de l'utilisateur"}, nil
	case ports.LevelConfirm:
		// 5. À confirmer.
		if res, err := e.confirm(ctx, resolution); res != nil {
			return *res, err
		}
	case ports.LevelAuto:
		e.decision = ports.DecisionAuto
	default:
		e.decision = ports.DecisionForbidden
		return Result{Status: StatusForbidden, Note: "niveau de validation inconnu"}, nil
	}

	// 6. Exécution.
	return e.run(ctx)
}

// confirm demande la décision de l'utilisateur. Un résultat non nil arrête
// l'appel (refus, arguments modifiés invalides, annulation).
func (e *execution) confirm(ctx context.Context, resolution policy.Resolution) (*Result, error) {
	c := e.cmd
	grantable := !e.inv.Contaminated && resolution.Reason == ports.ReasonPolicy
	if grantable && c.core.grants.has(e.inv.Conversation, c.spec.Name) {
		e.decision = ports.DecisionApproved
		return nil, nil
	}

	decision, err := c.core.approver.Approve(ctx, ports.ApprovalRequest{
		ID:           newApprovalID(),
		Tool:         c.spec.Name,
		Args:         e.args,
		View:         c.spec.View,
		Chain:        e.inv.Chain,
		Reason:       resolution.Reason,
		Scopes:       resolution.Scopes,
		Conversation: e.inv.Conversation,
		Schema:       c.spec.InputSchema,
	})
	if ctx.Err() != nil {
		e.decision = ports.DecisionRejected
		res, err := cancelled(ctx)
		return &res, err
	}
	if err != nil {
		// Sans réponse, la demande vaut refus.
		e.decision = ports.DecisionRejected
		return stop(StatusRejected, "validation sans réponse : "+err.Error())
	}
	if decision.Verdict != ports.VerdictApproved {
		e.decision = ports.DecisionRejected
		note := "refusé par l'utilisateur"
		if decision.Note != "" {
			note += " : " + decision.Note
		}
		return &Result{Status: StatusRejected, Note: note}, nil
	}

	e.decision = ports.DecisionApproved
	if len(decision.EditedArgs) > 0 {
		edited := normalizeArgs(decision.EditedArgs)
		if err := c.validate(edited); err != nil {
			return stop(StatusInvalidArgs, "arguments modifiés par l'utilisateur : "+err.Error())
		}
		e.args = edited
	}
	if grantable && decision.Scope == ports.ScopeSession {
		c.core.grants.add(e.inv.Conversation, c.spec.Name)
	}
	return nil, nil
}

type runResult struct {
	out Output
	err error
}

// run appelle le handler avec le délai maximum. L'appel rend la main dès
// l'annulation ou l'expiration du délai, même si le handler ne respecte pas
// son contexte.
func (e *execution) run(ctx context.Context) (Result, error) {
	limit := e.cmd.core.timeout
	if e.cmd.spec.Timeout > 0 {
		limit = e.cmd.spec.Timeout
	}
	runCtx, cancel := context.WithTimeout(context.WithValue(ctx, invocationKey{}, e.inv), limit)
	defer cancel()

	done := make(chan runResult, 1)
	e.ran = true
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- runResult{err: fmt.Errorf("panique dans l'outil : %v", p)}
			}
		}()
		out, err := e.cmd.handler.Run(runCtx, e.args)
		done <- runResult{out: out, err: err}
	}()

	select {
	case r := <-done:
		if ctx.Err() != nil {
			return cancelled(ctx)
		}
		if r.err != nil {
			if errors.Is(r.err, context.DeadlineExceeded) && runCtx.Err() != nil {
				return e.timeout()
			}
			if errors.Is(r.err, ErrInvalidArgs) {
				return issue(StatusInvalidArgs, r.err)
			}
			return issue(StatusFailed, r.err)
		}
		return Result{Status: StatusSuccess, Output: r.out}, nil
	case <-runCtx.Done():
		if ctx.Err() != nil {
			return cancelled(ctx)
		}
		return e.timeout()
	}
}

func (e *execution) timeout() (Result, error) {
	limit := e.cmd.core.timeout
	if e.cmd.spec.Timeout > 0 {
		limit = e.cmd.spec.Timeout
	}
	return Result{Status: StatusTimeout, Note: fmt.Sprintf("délai maximum dépassé (%s)", limit)}, nil
}

// record écrit l'entrée du journal. Le contexte de l'appel peut être annulé :
// l'entrée est écrite quand même.
func (e *execution) record(ctx context.Context, res Result) error {
	entry := ports.JournalEntry{
		At:           e.start,
		Conversation: e.inv.Conversation,
		Chain:        e.inv.Chain,
		Tool:         e.cmd.spec.Name,
		ArgsDigest:   digest(e.args),
		Decision:     e.decision,
		Outcome:      outcome(res.Status, e.ran),
		Duration:     time.Since(e.start),
	}
	if e.cmd.core.debug {
		detail, err := json.Marshal(struct {
			Args   json.RawMessage `json:"args"`
			Output string          `json:"output,omitempty"`
			Note   string          `json:"note,omitempty"`
		}{e.args, res.Output.Text, res.Note})
		if err == nil {
			entry.Detail = detail
		}
	}
	if err := e.cmd.core.journal.Record(context.WithoutCancel(ctx), entry); err != nil {
		return fmt.Errorf("command : journal : %w", err)
	}
	return nil
}

func outcome(s Status, ran bool) ports.Outcome {
	switch s {
	case StatusSuccess:
		return ports.OutcomeSuccess
	case StatusCancelled:
		return ports.OutcomeCancelled
	case StatusTimeout:
		return ports.OutcomeTimeout
	case StatusFailed:
		return ports.OutcomeError
	case StatusInvalidArgs, StatusForbidden, StatusRejected, StatusUnknownTool:
		if ran {
			return ports.OutcomeError
		}
		return ports.OutcomeNotRun
	default:
		return ports.OutcomeError
	}
}

// digest résume les arguments pour le journal : JSON compacté et tronqué.
func digest(args json.RawMessage) string {
	var compact []byte
	if b, err := compactJSON(args); err == nil {
		compact = b
	} else {
		compact = args
	}
	s := string(compact)
	if utf8.RuneCountInString(s) <= digestLength {
		return s
	}
	runes := []rune(s)
	return string(runes[:digestLength]) + "…"
}

func compactJSON(raw json.RawMessage) ([]byte, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("arguments illisibles : %w", err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("arguments illisibles : %w", err)
	}
	return b, nil
}

func newApprovalID() ports.ApprovalID {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return ports.ApprovalID(hex.EncodeToString(b[:]))
}

// stop arrête un appel avant l'exécution du handler, avec une issue renvoyée
// au modèle.
func stop(status Status, note string) (*Result, error) {
	return &Result{Status: status, Note: note}, nil
}

// cancelled signale l'annulation par l'utilisateur.
func cancelled(ctx context.Context) (Result, error) {
	return Result{Status: StatusCancelled, Note: "annulé par l'utilisateur"}, fmt.Errorf("command : %w", ctx.Err())
}

// issue transforme une erreur de l'appel en résultat renvoyé au modèle : ce
// n'est pas une erreur d'exécution de la Command.
func issue(status Status, err error) (Result, error) {
	return Result{Status: status, Note: err.Error()}, nil
}
