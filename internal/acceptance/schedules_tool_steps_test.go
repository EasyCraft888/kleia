package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// scheduleToolRun is one call of schedules.create through the agent loop:
// a scripted model calls the tool, the real Command (policy, approval,
// journal) wraps it, and the real schedule service writes to the
// schedules database of the world.
type scheduleToolRun struct {
	tainted  bool                   // the conversation already holds external content
	refuse   bool                   // the user refuses the confirmation
	rules    []ports.PermissionRule // the user's rules
	log      *commandtest.Log       // validate, approve, create, journal, in order
	approver *commandtest.Approver
	journal  *commandtest.Journal
	finished []agent.ToolCallFinished
}

// call has the model call schedules.create once in the conversation, then
// answer.
func (r *scheduleToolRun) call(w *schedulesWorld, conv string, args map[string]any) error {
	if err := w.open(); err != nil {
		return err
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("s1", scheduleToolName, string(raw))), llmtest.Text("Done."))
	rules, err := policy.New(r.rules)
	if err != nil {
		return err
	}
	r.log = &commandtest.Log{}
	r.approver = &commandtest.Approver{Log: r.log}
	if r.refuse {
		r.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictRejected}, nil
		}
	}
	r.journal = &commandtest.Journal{Log: r.log}
	core, err := command.NewCore(command.Deps{Policy: rules, Approver: r.approver, Journal: r.journal})
	if err != nil {
		return err
	}
	h, err := newScheduleTool(&loggedScheduler{svc: w.svc, log: r.log})
	if err != nil {
		return err
	}
	cmd, err := core.Wrap(h)
	if err != nil {
		return err
	}
	tools := registry.New()
	if err := tools.Register(cmd); err != nil {
		return err
	}
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, ok := e.(agent.ToolCallFinished); ok {
			r.finished = append(r.finished, f)
		}
	})
	a, err := agent.New(llm, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	c := ports.Conversation{ID: ports.ConversationID(conv), Contaminated: r.tainted}
	return a.Send(context.Background(), &c, "Remind me about it")
}

// last is the end of the single tool call of the scenario.
func (r *scheduleToolRun) last() (agent.ToolCallFinished, error) {
	if len(r.finished) != 1 {
		return agent.ToolCallFinished{}, fmt.Errorf("%d tool calls finished, want 1", len(r.finished))
	}
	return r.finished[0], nil
}

// success is the result text of the single call, which must have succeeded.
func (r *scheduleToolRun) success() (string, error) {
	f, err := r.last()
	if err != nil {
		return "", err
	}
	if f.Status != command.StatusSuccess {
		return "", fmt.Errorf("status %s: %s", f.Status, f.Result)
	}
	return f.Result, nil
}

// scheduleLocal reads a local wall time YYYY-MM-DDTHH:MM of a scenario in
// the machine's time zone, the one the schedules are read in (D18).
func scheduleLocal(s string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02T15:04", s, time.Local)
}

// storedSchedules reads the schedules through the store's port, as the
// cron loop sees them: pending, not cancelled.
func storedSchedules(w *schedulesWorld) ([]ports.Schedule, error) {
	if err := w.open(); err != nil {
		return nil, err
	}
	due, err := w.store.Due(context.Background())
	if err != nil {
		return nil, err
	}
	return due, nil
}

func scheduleLine(kind, text, conv string, due time.Time, cron string) string {
	return strings.Join([]string{kind, text, conv, due.In(time.Local).Format(time.RFC3339), cron}, " | ")
}

// initSchedulesTool holds the steps of the schedules.create tool (E22-3);
// the world is the one of initSchedules, its service and its database.
func initSchedulesTool(sc *godog.ScenarioContext, world func() *schedulesWorld) {
	var r *scheduleToolRun
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		r = &scheduleToolRun{}
		return ctx, nil
	})

	step(sc, `^the user refuses the confirmation of the schedule tool$`, func() { r.refuse = true })
	step(sc, `^the user's rules forbid "([^"]+)"$`, func(pattern string) {
		r.rules = append(r.rules, ports.PermissionRule{Pattern: pattern, Level: ports.LevelForbidden})
	})
	step(sc, `^the user's rules let "([^"]+)" run without asking$`, func(pattern string) {
		r.rules = append(r.rules, ports.PermissionRule{Pattern: pattern, Level: ports.LevelAuto})
	})
	step(sc, `^the conversation "[^"]+" already contains external content$`, func() { r.tainted = true })
	step(sc, `^the conversation "([^"]+)" was opened in incognito$`, func(conv string) {
		world().incognito[ports.ConversationID(conv)] = true
	})

	step(sc, `^the model schedules the (reminder|agent task) "([^"]+)" at "([^"]+)" in the conversation "([^"]+)"$`,
		func(kind, text, at, conv string) error {
			return r.call(world(), conv, map[string]any{"kind": scheduleKindOf(kind), "text": text, "at": at})
		})
	step(sc, `^the model schedules the (reminder|agent task) "([^"]+)" with the cron "([^"]+)" in the conversation "([^"]+)"$`,
		func(kind, text, expr, conv string) error {
			return r.call(world(), conv, map[string]any{"kind": scheduleKindOf(kind), "text": text, "cron": expr})
		})

	step(sc, `^the schedule call succeeds$`, func() error {
		_, err := r.success()
		return err
	})
	step(sc, `^the schedule call ends "([^"]+)"$`, func(status string) error {
		f, err := r.last()
		if err != nil {
			return err
		}
		if string(f.Status) != status {
			return fmt.Errorf("status %s (%s), want %s", f.Status, f.Result, status)
		}
		return nil
	})
	step(sc, `^the schedule call ends "([^"]+)" and the model reads "([^"]+)"$`, func(status, text string) error {
		f, err := r.last()
		if err != nil {
			return err
		}
		if string(f.Status) != status || !strings.Contains(f.Result, text) {
			return fmt.Errorf("status %s, the model reads %q; want %s and %q", f.Status, f.Result, status, text)
		}
		return nil
	})
	step(sc, `^the model reads the current local date and time, (\w+) (\S+) with its offset$`,
		func(weekday, wall string) error {
			f, err := r.last()
			if err != nil {
				return err
			}
			now, err := scheduleLocal(wall)
			if err != nil {
				return err
			}
			if !now.Equal(world().clock.Now()) {
				return fmt.Errorf("the scenario's now %s is not the clock's %s", now, world().clock.Now())
			}
			if now.Weekday().String() != weekday {
				return fmt.Errorf("%s is a %s, not a %s", wall, now.Weekday(), weekday)
			}
			stamp := now.Format(time.RFC3339)
			if !strings.Contains(f.Result, stamp) || !strings.Contains(f.Result, weekday) {
				return fmt.Errorf("the model reads %q, want the current local time %s and its weekday %s",
					f.Result, stamp, weekday)
			}
			return nil
		})

	step(sc, `^the user was asked once to confirm "([^"]+)", before the schedule was written$`, func(name string) error {
		reqs := r.approver.Requests()
		if len(reqs) != 1 || reqs[0].Tool != name {
			return fmt.Errorf("confirmations asked: %+v, want one for %s", reqs, name)
		}
		steps := r.log.Steps()
		validate, approve := slices.Index(steps, "validate"), slices.Index(steps, "approve")
		create := slices.Index(steps, "create")
		if validate < 0 || validate > approve || create < approve {
			return fmt.Errorf("steps %v: want the schedule checked, then confirmed, then written", steps)
		}
		if n := scheduleCount(steps, "create"); n != 1 {
			return fmt.Errorf("the schedule was written %d times (%v), want once", n, steps)
		}
		return nil
	})
	step(sc, `^the user is asked to confirm "([^"]+)" because (of the rules|the conversation is tainted), with only the choice "once"$`,
		func(name, why string) error {
			reason := ports.ReasonPolicy
			if why != "of the rules" {
				reason = ports.ReasonContaminated
			}
			reqs := r.approver.Requests()
			if len(reqs) != 1 {
				return fmt.Errorf("%d confirmations asked, want 1: %+v", len(reqs), reqs)
			}
			req := reqs[0]
			if req.Tool != name || req.Reason != reason ||
				!slices.Equal(req.Scopes, []ports.Scope{ports.ScopeOnce}) {
				return fmt.Errorf("asked for %s because %s with the choices %v; want %s because %s with [once]",
					req.Tool, req.Reason, req.Scopes, name, reason)
			}
			return nil
		})
	step(sc, `^the user was not asked to confirm anything$`, func() error {
		if reqs := r.approver.Requests(); len(reqs) != 0 {
			return fmt.Errorf("the user was asked: %+v", reqs)
		}
		return nil
	})
	step(sc, `^the schedule was neither checked nor shown to the user$`, func() error {
		if reqs := r.approver.Requests(); len(reqs) != 0 {
			return fmt.Errorf("the user was asked: %+v", reqs)
		}
		if steps := r.log.Steps(); slices.Contains(steps, "validate") || slices.Contains(steps, "create") {
			return fmt.Errorf("the schedule reached the service: %v", steps)
		}
		return nil
	})

	step(sc, `^the stored schedules are:$`, func(table *godog.Table) error {
		w := world()
		var want []string
		for i, row := range table.Rows {
			if i == 0 {
				continue
			}
			c := row.Cells
			if len(c) != 5 {
				return fmt.Errorf("row %d: want kind | text | conversation | due | cron", i)
			}
			due, err := scheduleLocal(c[3].Value)
			if err != nil {
				return err
			}
			want = append(want, scheduleLine(c[0].Value, c[1].Value, c[2].Value, due, c[4].Value))
		}
		list, err := storedSchedules(w)
		if err != nil {
			return err
		}
		var got []string
		for _, s := range list {
			got = append(got, scheduleLine(string(s.Kind), s.Text, string(s.Conversation), s.NextDue, s.Cron))
			w.ids[s.Text] = s.ID
		}
		if !slices.Equal(got, want) {
			return sameText("stored schedules", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})
	step(sc, `^no job is written$`, func() error {
		w := world()
		if err := w.open(); err != nil {
			return err
		}
		// No loop runs: a job the tool inserted would still be queued, and
		// the worker's claim would find it.
		job, ok, err := w.store.Claim(context.Background(), w.clock.Now().AddDate(10, 0, 0))
		if err != nil {
			return err
		}
		if ok {
			return fmt.Errorf("a job was written: %+v", job)
		}
		return nil
	})
	step(sc, `^nothing is scheduled$`, func() error {
		w := world()
		list, err := storedSchedules(w)
		if err != nil {
			return err
		}
		if len(list) != 0 {
			return fmt.Errorf("schedules written: %+v", list)
		}
		all, err := w.svc.List(context.Background())
		if err != nil {
			return err
		}
		if len(all) != 0 {
			return fmt.Errorf("schedules written: %+v", all)
		}
		job, ok, err := w.store.Claim(context.Background(), w.clock.Now().AddDate(10, 0, 0))
		if err != nil {
			return err
		}
		if ok {
			return fmt.Errorf("a job was written: %+v", job)
		}
		return nil
	})

	step(sc, `^the model is told the id of "([^"]+)" and its local time "([^"]+)" with its offset$`,
		func(text, wall string) error {
			got, err := r.success()
			if err != nil {
				return err
			}
			id, err := world().id(text)
			if err != nil {
				return err
			}
			at, err := scheduleLocal(wall)
			if err != nil {
				return err
			}
			want := fmt.Sprintf("Scheduled reminder %s for %s.", id, at.Format(time.RFC3339))
			return sameText("result", got, want)
		})
	step(sc, `^the model is told the id of "([^"]+)", the cron "([^"]+)" and its next local time "([^"]+)" with its offset$`,
		func(text, expr, wall string) error {
			got, err := r.success()
			if err != nil {
				return err
			}
			id, err := world().id(text)
			if err != nil {
				return err
			}
			next, err := scheduleLocal(wall)
			if err != nil {
				return err
			}
			for _, part := range []string{string(id), "every `" + expr + "`", "next " + next.Format(time.RFC3339)} {
				if !strings.Contains(got, part) {
					return fmt.Errorf("the model reads %q, want it to contain %q", got, part)
				}
			}
			return nil
		})
	step(sc, `^the journal records one approved and successful call of "([^"]+)"$`, func(name string) error {
		entries := r.journal.Entries()
		if len(entries) != 1 {
			return fmt.Errorf("%d journal entries, want 1: %+v", len(entries), entries)
		}
		e := entries[0]
		if e.Tool != name || e.Decision != ports.DecisionApproved || e.Outcome != ports.OutcomeSuccess {
			return fmt.Errorf("journal entry %s %s %s, want %s approved success", e.Tool, e.Decision, e.Outcome, name)
		}
		return nil
	})
}

// scheduleKindOf is the kind argument of the tool for a scenario's words.
func scheduleKindOf(words string) string {
	if words == "agent task" {
		return string(ports.ScheduleAgentTurn)
	}
	return string(ports.ScheduleReminder)
}

func scheduleCount(list []string, s string) int {
	n := 0
	for _, v := range list {
		if v == s {
			n++
		}
	}
	return n
}
