package command

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sync/atomic"
	"time"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// InvalidWarning replaces, in the journal, a handler's warning that is not a
// code (ADR 0025).
const InvalidWarning = "command.invalid_warning"

// InvalidEscalation replaces a handler's escalation reason that is not a
// code (Escalation.Reasons, ADR 0088), in the approval request and the
// journal.
const InvalidEscalation = "command.invalid_escalation"

// warningCode is the form of a warning: "<module>.<code>", lowercase.
var warningCode = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)

// Execute runs the tool. The steps always happen in this order:
//
//  1. integrity: a Command not built by the core refuses to run;
//  2. validation of the arguments against the schema;
//  3. permission resolution (contamination included), under the rules of
//     the invocation's conversation, which the Command looks up itself
//     (ADR 0069): unreadable, the call is refused;
//  4. forbidden: immediate refusal;
//  5. preparation: a handler that implements Preparer completes its
//     arguments, which are revalidated (ADR 0021);
//     5b. constraints: a handler that implements Targeter tells what the call
//     touches, and the level is resolved again on it: a call outside the
//     constraints of its rule gets their Outside level, a refusal when it
//     is forbidden (ADR 0079);
//     5c. escalation: a handler that implements Escalator may ask for the
//     call to be confirmed one by one, whatever the level short of
//     forbidden: no grant answers it, "once" only is offered (ADR 0088);
//  6. confirm: call to the Approver, edited arguments revalidated,
//     fixed arguments unchanged (Spec.Fixed, ADR 0023), their targets
//     checked again: edited outside a forbidden outside, nothing runs;
//     their escalation read again: escalated, no grant is saved;
//     6b. re-check: a handler that implements Escalator is asked again, on
//     the arguments that will run, just before they do; an escalation that
//     differs from the decided one (reasons as a set, state) means what the
//     decision rested on changed while it waited: nothing runs, the call
//     fails with command.changed_while_waiting (ADR 0005, ADR 0088). The few
//     milliseconds between this check and the handler's write are accepted;
//  7. handler execution, with a maximum delay and the cancellation passed on;
//  8. journal, whatever the outcome, with the grant the call ran on
//     (decision granted) or the one the user saved from its dialog;
//  9. marking of the untrusted result, by the Command; the handler can only
//     raise it (Output.External, Output.Sources).
//
// The Result always describes the outcome to return to the model: a refusal, a
// failure or a timeout are not errors. The error is non-nil only if the
// Command is invalid, if the user cancelled (ctx), or if the journal could
// not be written.
func (c *Command) Execute(ctx context.Context, inv Invocation, args json.RawMessage) (Result, error) {
	// 1. Integrity.
	if !c.Valid() {
		return Result{Status: StatusFailed, Decision: ports.DecisionNone, Note: ErrInvalidCommand.Error()}, ErrInvalidCommand
	}
	proposed := normalizeArgs(args)
	run := &execution{cmd: c, inv: inv, args: proposed, proposed: proposed, start: time.Now(), decision: ports.DecisionNone, policy: c.core.Policy()}
	res, err := run.steps(ctx)
	// 8. Journal, whatever the outcome.
	if jerr := run.record(ctx, res); jerr != nil {
		err = errors.Join(err, jerr)
	}
	// 9. Marking of the untrusted result. The handler can only raise the mark
	// (Output.External, Output.Sources), never lower it (ADR 0012).
	res.Untrusted, res.Contaminates = run.mark(res.Output)
	if run.ran && run.edited {
		res.Edited = editedNote(run.args, run.proposed, c.spec.Fixed)
	}
	res.Decision = run.decision
	return res, err
}

// mark is whether the result of out is untrusted, and whether it
// contaminates the conversation: untrusted when the tool is declared so,
// or when the handler raises it (External, or further Sources); it
// contaminates unless every source it brings is spared (ignored, or the
// tool trusted by an exception). A trusted tool that raises the mark with
// Sources only brings those sources, not its declared one.
func (e *execution) mark(out Output) (untrusted, contaminates bool) {
	c := e.cmd
	declared := c.effects.Output == Untrusted || out.External
	if !e.ran || !declared && len(out.Sources) == 0 {
		return false, false
	}
	contaminating := func(s ports.TaintSource) bool { return e.policy.Contaminates(c.spec.Name, s) }
	return true, declared && contaminating(c.effects.Source) || slices.ContainsFunc(out.Sources, contaminating)
}

// execution carries the state of a call while it runs.
type execution struct {
	cmd      *Command
	inv      Invocation
	policy   *policy.Policy // the ceiling, then the conversation's from step 3
	args     json.RawMessage
	proposed json.RawMessage   // the arguments of the model's call, before any preparation
	details  map[string]string // prepared for the approval window, never journaled
	start    time.Time
	decision ports.DecisionKind
	ran      bool // the handler was called
	edited   bool // the user changed the arguments before approving
	// touched is what the prepared call touches (Targeter); nil: not known.
	touched *ports.Targets
	// escalations are the codes of the reasons the call is confirmed one by
	// one (Escalator, ADR 0088), journaled; nil: not escalated.
	escalations []string
	// decided is the escalation the call was decided on (Escalator): the
	// one read for the prepared arguments, or for the edited ones once the
	// user edited them. The re-check compares it, and the journal keeps its
	// State.
	decided Escalation
	// grant is the grant the call ran on, or the one the user saved from
	// its dialog, for the journal (ADR 0079).
	grant *ports.GrantRecord
	// saved is the last grant the handler saved (the core's own
	// permissions.request, through noteGrant), whatever the outcome: a
	// grant that is live is journaled, even when the call then fails or
	// times out.
	saved atomic.Pointer[ports.GrantRecord]
}

// grantSinkKey carries the execution's saved grant to the handler: only
// this package can set or read it, so no other tool journals a grant.
type grantSinkKey struct{}

// noteGrant tells the journal the handler saved g (ADR 0079).
func noteGrant(ctx context.Context, g *ports.GrantRecord) {
	if sink, ok := ctx.Value(grantSinkKey{}).(*atomic.Pointer[ports.GrantRecord]); ok {
		sink.Store(g)
	}
}

func (e *execution) steps(ctx context.Context) (Result, error) {
	c := e.cmd
	// 2. Argument validation, before any other step.
	if err := c.validate(e.args); err != nil {
		return issue(StatusInvalidArgs, err)
	}

	// 3. Permission resolution, under the conversation's rules. They are
	// never guessed: unreadable, the call is refused.
	p, err := c.core.PolicyFor(ctx, e.inv.Conversation)
	if err != nil {
		if ctx.Err() != nil {
			return cancelled(ctx)
		}
		e.decision = ports.DecisionForbidden
		return Result{
			Status: StatusForbidden,
			Note:   "the conversation's settings could not be read: the call is refused",
			Error:  errcode.Wrap(errcode.CommandConversationSettingsUnavailable, err),
		}, nil
	}
	e.policy = p
	resolution := e.resolve(nil)
	if res := e.refused(resolution); res != nil {
		// 4. Forbidden.
		return *res, nil
	}

	// 5. Preparation, on both the confirm and the auto path.
	if res := e.prepare(ctx); res != nil {
		return *res, nil
	}

	// 5b. Constraints, on what the prepared call touches.
	if e.cmd.targets != nil {
		targets, res := e.targets(ctx, e.args)
		if res != nil {
			return *res, nil
		}
		e.touched = targets
		resolution = e.resolve(targets)
		if res := e.refused(resolution); res != nil {
			return *res, nil
		}
	}

	// 5c. Escalation, short of forbidden.
	if e.cmd.escalate != nil {
		escalation, res := e.escalation(ctx, e.args)
		if res != nil {
			return *res, nil
		}
		e.decided = escalation
		if len(escalation.Reasons) > 0 {
			e.escalations = escalation.Reasons
			e.details = merged(e.details, escalation.Details)
			resolution = escalated(resolution, e.inv.Contaminated)
		}
	}

	switch {
	case resolution.Level == ports.LevelConfirm:
		// 6. Confirm. An escalated call the user approved beforehand still
		// asks: the gesture did not show its reasons (ADR 0092).
		if res, err := e.confirm(ctx, resolution); res != nil {
			return *res, err
		}
	case resolution.UserApproved:
		// 6. Confirmed beforehand, in Kleia's own window (ADR 0088, ADR
		// 0092): the rules' confirmation is answered, no grant is used.
		e.decision = ports.DecisionApproved
	default:
		e.decision = ports.DecisionAuto
	}

	// 6b. Re-check, just before the handler runs.
	if res := e.recheck(ctx); res != nil {
		return *res, nil
	}

	// 7. Execution.
	return e.run(ctx)
}

// recheck asks the Escalator again, on the arguments about to run, and
// compares its answer with the decided escalation: the reasons as a set and
// the state, never the details. A non-nil result stops the call: what the
// decision rested on changed while it waited (no second dialog in this
// call), or the handler refused the arguments, or panicked, as on the first
// read. A change in the few milliseconds between this check and the
// handler's write is not seen: no lock is taken.
func (e *execution) recheck(ctx context.Context) *Result {
	if e.cmd.escalate == nil {
		return nil
	}
	escalation, res := e.escalation(ctx, e.args)
	if res != nil {
		res.Note = "checked again before running: " + res.Note
		return res
	}
	if sameEscalation(escalation, e.decided) {
		return nil
	}
	return &Result{
		Status: StatusFailed,
		Note: "what this call relied on changed while it waited for the user's confirmation; nothing was done. " +
			"Read it again, then call again.",
		Error: errcode.New(errcode.CommandChangedWhileWaiting),
	}
}

// sameEscalation tells whether two escalations rest on the same ground: the
// same reasons, as a set, and the same state.
func sameEscalation(read, decided Escalation) bool {
	return read.State == decided.State && slices.Equal(reasonSet(read.Reasons), reasonSet(decided.Reasons))
}

// reasonSet is reasons sorted, without duplicates.
func reasonSet(reasons []string) []string {
	set := slices.Clone(reasons)
	slices.Sort(set)
	return slices.Compact(set)
}

// resolve is the level of the call under the conversation's policy, for
// targets (nil: not known yet).
func (e *execution) resolve(targets *ports.Targets) policy.Resolution {
	c := e.cmd
	return e.policy.Resolve(policy.Call{
		Tool:         c.spec.Name,
		SideEffect:   c.effects.Impact == SideEffect,
		Contaminated: e.inv.Contaminated,
		OnceOnly:     c.spec.OnceOnly,
		Targets:      targets,
		UserApproved: e.inv.UserApproved,
		Foreign:      c.effects.foreign(),
	})
}

// refused is the refusal of a forbidden call, nil for a call that may go
// on.
func (e *execution) refused(resolution policy.Resolution) *Result {
	switch resolution.Level {
	case ports.LevelConfirm, ports.LevelAuto:
		return nil
	case ports.LevelForbidden:
		e.decision = ports.DecisionForbidden
		if resolution.Reason == ports.ReasonConstraint {
			return &Result{Status: StatusForbidden, Note: "outside the folders, accounts, recipients or domains the user's configuration allows for this tool"}
		}
		return &Result{Status: StatusForbidden, Note: "tool forbidden by the user's configuration"}
	default:
		e.decision = ports.DecisionForbidden
		return &Result{Status: StatusForbidden, Note: "unknown approval level"}
	}
}

// targets asks the Targeter what the call with args touches. A non-nil
// result stops the call: the handler refused the arguments, or panicked.
func (e *execution) targets(ctx context.Context, args json.RawMessage) (t *ports.Targets, res *Result) {
	defer func() {
		if p := recover(); p != nil {
			t, res = nil, &Result{Status: StatusFailed, Note: fmt.Sprintf("panic while reading the call's targets: %v", p)}
		}
	}()
	got, err := e.cmd.targets.Targets(context.WithValue(ctx, invocationKey{}, e.inv), args)
	if err != nil {
		return nil, &Result{Status: StatusInvalidArgs, Note: err.Error(), Error: coded(err)}
	}
	return &got, nil
}

// escalation asks the Escalator whether the call with args must be
// confirmed one by one, its reasons kept as codes. A non-nil result stops
// the call: the handler refused the arguments, or panicked.
func (e *execution) escalation(ctx context.Context, args json.RawMessage) (escalation Escalation, res *Result) {
	defer func() {
		if p := recover(); p != nil {
			escalation, res = Escalation{}, &Result{Status: StatusFailed, Note: fmt.Sprintf("panic while reading the call's escalation: %v", p)}
		}
	}()
	got, err := e.cmd.escalate.Escalate(context.WithValue(ctx, invocationKey{}, e.inv), args)
	if err != nil {
		return Escalation{}, &Result{Status: StatusInvalidArgs, Note: err.Error(), Error: coded(err)}
	}
	got.Reasons = codes(got.Reasons, InvalidEscalation)
	return got, nil
}

// escalated is the resolution of an escalated call that may go on: to
// confirm, "once" only (ADR 0088). Escalated from automatic, the reason is
// the conversation's contamination, or the policy in a clean one.
func escalated(resolution policy.Resolution, contaminated bool) policy.Resolution {
	if resolution.Level != ports.LevelConfirm {
		resolution.Level, resolution.Reason = ports.LevelConfirm, ports.ReasonPolicy
		if contaminated {
			resolution.Reason = ports.ReasonContaminated
		}
	}
	resolution.Scopes = []ports.Scope{ports.ScopeOnce}
	return resolution
}

// merged is a copy of details with extra added; nil when both are empty.
func merged(details, extra map[string]string) map[string]string {
	if len(extra) == 0 {
		return details
	}
	out := make(map[string]string, len(details)+len(extra))
	maps.Copy(out, details)
	maps.Copy(out, extra)
	return out
}

// prepare lets a Preparer complete the arguments before the approval. A
// non-nil result stops the call: the handler refused the arguments, failed,
// or prepared arguments the schema refuses (a bug of the tool).
func (e *execution) prepare(ctx context.Context) (res *Result) {
	if e.cmd.prepare == nil {
		return nil
	}
	defer func() {
		if p := recover(); p != nil {
			res = &Result{Status: StatusFailed, Note: fmt.Sprintf("panic while preparing the call: %v", p)}
		}
	}()
	prepared, err := e.cmd.prepare.Prepare(context.WithValue(ctx, invocationKey{}, e.inv), e.args)
	if err != nil {
		status := StatusFailed
		if errors.Is(err, ErrInvalidArgs) {
			status = StatusInvalidArgs
		}
		return &Result{Status: status, Note: err.Error(), Error: coded(err)}
	}
	e.details = prepared.Details
	if len(bytes.TrimSpace(prepared.Args)) == 0 {
		return nil
	}
	args := normalizeArgs(prepared.Args)
	if err := e.cmd.validate(args); err != nil {
		return &Result{Status: StatusFailed, Note: "prepared arguments: " + err.Error()}
	}
	e.args = args
	return nil
}

// confirm asks for the user's decision. A non-nil result stops the call
// (refusal, invalid edited arguments, cancellation, a grant not saved).
func (e *execution) confirm(ctx context.Context, resolution policy.Resolution) (*Result, error) {
	c := e.cmd
	core := c.core
	contaminated := e.inv.Contaminated
	key := grantKey{conversation: e.inv.Conversation, tool: c.spec.Name, contaminated: contaminated}
	if contaminated {
		// The approvals of the clean conversation never cross (ADR 0079).
		core.grants.revoke(e.inv.Conversation)
	}
	// No grant of any kind applies to a once-only tool, nor to an
	// escalated call (ADR 0088).
	grantable := !c.spec.OnceOnly && len(e.escalations) == 0
	if grantable {
		if g := e.granted(ctx, key); g != nil {
			e.decision, e.grant = ports.DecisionGranted, g
			return nil, nil
		}
	}
	scopes, bounds := e.offered(resolution)

	decision, err := c.core.approver.Approve(ctx, ports.ApprovalRequest{
		ID:           newApprovalID(),
		Tool:         c.spec.Name,
		Args:         e.args,
		View:         c.spec.View,
		Chain:        e.inv.Chain,
		Reason:       resolution.Reason,
		Scopes:       scopes,
		Contaminated: resolution.Contaminated,
		Conversation: e.inv.Conversation,
		CallID:       e.inv.CallID,
		Schema:       c.spec.InputSchema,
		Details:      e.details,
		Escalations:  slices.Clone(e.escalations),
	})
	if ctx.Err() != nil {
		e.decision = ports.DecisionRejected
		res, err := cancelled(ctx)
		return &res, err
	}
	if err != nil {
		// Without an answer, the request counts as a refusal.
		e.decision = ports.DecisionRejected
		return stop(StatusRejected, "approval without an answer: "+err.Error())
	}
	if decision.Verdict != ports.VerdictApproved {
		e.decision = ports.DecisionRejected
		note := "refused by the user"
		if decision.Note != "" {
			note += ": " + decision.Note
		}
		return &Result{Status: StatusRejected, Note: note}, nil
	}

	e.decision = ports.DecisionApproved
	if len(decision.EditedArgs) > 0 {
		edited := normalizeArgs(decision.EditedArgs)
		if err := c.validate(edited); err != nil {
			return stop(StatusInvalidArgs, "arguments edited by the user: "+err.Error())
		}
		changed, fixed := compareEdited(e.args, edited, c.spec.Fixed)
		if fixed != "" {
			return stop(StatusInvalidArgs, "arguments edited by the user: "+fixed+" cannot be changed")
		}
		if res := e.editedOutside(ctx, edited, changed); res != nil {
			return res, nil
		}
		escalates, res := e.editedEscalation(ctx, edited, changed)
		if res != nil {
			return res, nil
		}
		grantable = grantable && !escalates
		e.args, e.edited = edited, changed
	}
	if !grantable || !slices.Contains(scopes, decision.Scope) {
		return nil, nil
	}
	switch {
	case !contaminated && decision.Scope == ports.ScopeSession:
		core.grants.add(key)
		e.grant = &ports.GrantRecord{Tool: c.spec.Name, Level: ports.LevelAuto, Scope: ports.ScopeSession}
	case contaminated && decision.EvenContaminated && (decision.Scope == ports.ScopeConversation || decision.Scope == ports.ScopeDefaults):
		// "Yes, always, even in contaminated conversations": the call
		// never runs on a grant that was not saved (ADR 0079).
		if err := core.saved.GrantContaminated(ctx, e.inv.Conversation, ports.Grant{Tool: c.spec.Name, Constraints: bounds}, decision.Scope); err != nil {
			return &Result{Status: StatusFailed, Note: "the permission could not be saved: the call is not run",
				Error: errcode.Wrap(errcode.CommandGrantUnsaved, err)}, nil
		}
		e.grant = &ports.GrantRecord{Tool: c.spec.Name, Level: ports.LevelAuto, Scope: decision.Scope, EvenContaminated: true, Constraints: bounds.Clone()}
	}
	return nil, nil
}

// editedOutside checks the targets of the arguments the user edited: the
// user approved them, so only a refusal counts (a path edited outside the
// folders of a rule whose outside is forbidden). A non-nil result stops the
// call, journaled as forbidden.
func (e *execution) editedOutside(ctx context.Context, edited json.RawMessage, changed bool) *Result {
	if e.cmd.targets == nil || !changed {
		return nil
	}
	targets, res := e.targets(ctx, edited)
	if res != nil {
		res.Note = "arguments edited by the user: " + res.Note
		return res
	}
	if e.resolve(targets).Level == ports.LevelForbidden {
		e.decision = ports.DecisionForbidden
		return &Result{Status: StatusForbidden, Note: "arguments edited by the user: outside the folders, accounts, recipients or domains the user's configuration allows for this tool"}
	}
	return nil
}

// editedEscalation reads again the escalation of the arguments the user
// edited: the user approved them, so an escalated call still runs, but no
// grant is saved from its dialog, and the journal keeps its reasons too. A
// call that no longer escalates simply goes on. A non-nil result stops the
// call.
func (e *execution) editedEscalation(ctx context.Context, edited json.RawMessage, changed bool) (bool, *Result) {
	if e.cmd.escalate == nil || !changed {
		return false, nil
	}
	escalation, res := e.escalation(ctx, edited)
	if res != nil {
		res.Note = "arguments edited by the user: " + res.Note
		return false, res
	}
	e.decided = escalation
	for _, reason := range escalation.Reasons {
		if !slices.Contains(e.escalations, reason) {
			e.escalations = append(e.escalations, reason)
		}
	}
	return len(escalation.Reasons) > 0, nil
}

// granted is the grant that answers the call without asking, nil for none:
// a dedicated grant of contaminated conversations, held by the conversation
// or the user's defaults, in every conversation, inside its constraints; a
// permissions.request answered "once", for this call only; a "for this
// session" approval, in a clean conversation only (ADR 0079).
func (e *execution) granted(ctx context.Context, key grantKey) *ports.GrantRecord {
	core := e.cmd.core
	tool := e.cmd.spec.Name
	if g, scope, ok := core.dedicated(ctx, e.inv.Conversation, tool, e.touched, e.policy); ok {
		return &ports.GrantRecord{Tool: tool, Level: ports.LevelAuto, Scope: scope, EvenContaminated: true, Constraints: g.Constraints}
	}
	// Inside the constraints the "once" was granted under.
	if o, ok := core.grants.takeOnce(key, func(cons *ports.Constraints) bool { return policy.Covers(cons, e.touched) }); ok {
		return &ports.GrantRecord{Tool: tool, Level: o.level, Scope: ports.ScopeOnce, Constraints: o.constraints.Clone()}
	}
	if !key.contaminated && core.grants.has(key) {
		return &ports.GrantRecord{Tool: tool, Level: ports.LevelAuto, Scope: ports.ScopeSession}
	}
	return nil
}

// offered are the scopes of the resolution the core can honour, and the
// constraints a dedicated grant saved from this dialog carries: those of
// the rules that give the tool its level (policy.GrantBounds), so the grant
// stays bounded as they are (ADR 0079). It is saved through Deps.Grants, in
// the conversation's settings only for a call that has a conversation, in
// the user's defaults never for an incognito conversation (ADR 0036). A
// call outside its rules' constraints, or rules with nothing in common, is
// offered "yes, this time" only: an "always" there would widen them.
func (e *execution) offered(resolution policy.Resolution) ([]ports.Scope, *ports.Constraints) {
	core := e.cmd.core
	saved := core.saved != nil
	bounds, bounded := e.policy.GrantBounds(e.cmd.spec.Name)
	always := resolution.Reason != ports.ReasonConstraint && bounded
	scopes := slices.DeleteFunc(slices.Clone(resolution.Scopes), func(s ports.Scope) bool {
		switch s {
		case ports.ScopeConversation:
			return !saved || !always || e.inv.Conversation == ""
		case ports.ScopeDefaults:
			return !always || !core.defaultsOffered(e.inv.Conversation)
		default:
			return false
		}
	})
	return scopes, bounds
}

type runResult struct {
	out Output
	err error
}

// run calls the handler with the maximum delay. The call returns as soon as
// the context is cancelled or the delay expires, even if the handler ignores
// its context; with a StopGrace, it first waits that long for the handler
// to return (audit K-24).
func (e *execution) run(ctx context.Context) (Result, error) {
	limit := e.cmd.core.timeout
	if e.cmd.spec.Timeout > 0 {
		limit = e.cmd.spec.Timeout
	}
	runCtx, cancel := context.WithTimeout(context.WithValue(context.WithValue(ctx, invocationKey{}, e.inv), grantSinkKey{}, &e.saved), limit)
	defer cancel()

	done := make(chan runResult, 1)
	e.ran = true
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- runResult{err: fmt.Errorf("panic in the tool: %v", p)}
			}
		}()
		out, err := e.cmd.handler.Run(runCtx, e.args)
		done <- runResult{out: out, err: err}
	}()

	select {
	case r := <-done:
		if r.err == nil && ctx.Err() == nil {
			return Result{Status: StatusSuccess, Output: r.out}, nil
		}
		// A handler that returned kept the usage of its model calls, whatever
		// the outcome; the rest of its output is the success's only.
		res, err := e.failed(ctx, runCtx, r.err)
		res.Output = Output{Usage: r.out.Usage}
		return res, err
	case <-runCtx.Done():
		if grace := e.cmd.spec.StopGrace; grace > 0 {
			timer := time.NewTimer(grace)
			select {
			case <-done:
			case <-timer.C:
			}
			timer.Stop()
		}
		if ctx.Err() != nil {
			return cancelled(ctx)
		}
		return e.timeout()
	}
}

// failed is the result of a handler that returned without success: the
// call was cancelled, timed out, or the handler refused or failed.
func (e *execution) failed(ctx, runCtx context.Context, err error) (Result, error) {
	switch {
	case ctx.Err() != nil:
		return cancelled(ctx)
	case errors.Is(err, context.DeadlineExceeded) && runCtx.Err() != nil:
		return e.timeout()
	case errors.Is(err, ErrInvalidArgs):
		return issue(StatusInvalidArgs, err)
	default:
		return issue(StatusFailed, err)
	}
}

func (e *execution) timeout() (Result, error) {
	limit := e.cmd.core.timeout
	if e.cmd.spec.Timeout > 0 {
		limit = e.cmd.spec.Timeout
	}
	return Result{Status: StatusTimeout, Note: fmt.Sprintf("maximum delay exceeded (%s)", limit)}, nil
}

// record writes the journal entry. The call's context may be cancelled: the
// entry is written anyway.
func (e *execution) record(ctx context.Context, res Result) error {
	// Incognito with the audit switch in effect: nothing is recorded, and the
	// entry is not even built (ADR 0036). The checks above are unaffected.
	if inc := e.cmd.core.incognito; inc != nil {
		if st := inc.State(); st.Active && st.Switches.AuditLog {
			return nil
		}
	}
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
	if res.Status == StatusSuccess {
		entry.Warnings = warnings(res.Output.Warnings)
		entry.Facts = res.Output.Journal
	}
	entry.Escalations = slices.Clone(e.escalations)
	entry.EscalationState = e.decided.State
	if res.Error != nil {
		entry.Error = string(res.Error.Code)
	}
	if e.grant == nil {
		// What a permission request saved, whatever its outcome.
		e.grant = e.saved.Load()
	}
	entry.Grant = e.grant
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
		return fmt.Errorf("command: journal: %w", err)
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

// digest is what the journal keeps of the executed arguments (ADR 0025):
// "sha256:" and the hex SHA-256 of their canonical JSON (compact, keys
// sorted), never their content.
func digest(args json.RawMessage) string {
	sum := sha256.Sum256(compactOr(args))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// warnings are the handler's warnings as the journal keeps them: codes only,
// anything else replaced by InvalidWarning (ADR 0025).
func warnings(in []string) []string {
	return codes(in, InvalidWarning)
}

// codes are in with anything that is not a code replaced by invalid; nil
// for none.
func codes(in []string, invalid string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, w := range in {
		if warningCode.MatchString(w) {
			out[i] = w
		} else {
			out[i] = invalid
		}
	}
	return out
}

func compactJSON(raw json.RawMessage) ([]byte, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("unreadable arguments: %w", err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("unreadable arguments: %w", err)
	}
	return b, nil
}

func newApprovalID() ports.ApprovalID {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return ports.ApprovalID(hex.EncodeToString(b[:]))
}

// stop halts a call before the handler runs, with an outcome returned to the
// model.
func stop(status Status, note string) (*Result, error) {
	return &Result{Status: status, Note: note}, nil
}

// cancelled reports the cancellation by the user.
func cancelled(ctx context.Context) (Result, error) {
	return Result{Status: StatusCancelled, Note: "cancelled by the user"}, fmt.Errorf("command: %w", ctx.Err())
}

// issue turns an error of the call into a result returned to the model: it is
// not an execution error of the Command.
func issue(status Status, err error) (Result, error) {
	return Result{Status: status, Note: err.Error(), Error: coded(err)}, nil
}

// coded is the coded error in err's chain, if any: what the interface shows
// of a failed call.
func coded(err error) *errcode.Error {
	if c, ok := errcode.As(err); ok {
		return c
	}
	return nil
}
