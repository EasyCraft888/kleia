package schedule_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// fakeRunner answers Start with err, or accepts and hands back done.
type fakeRunner struct {
	mu    sync.Mutex
	err   error
	done  chan error
	calls []runnerCall
}

type runnerCall struct {
	ctx  context.Context
	conv ports.ConversationID
	text string
	refs int
}

func (f *fakeRunner) Start(ctx context.Context, id ports.ConversationID, text string, refs ...ports.AttachmentRef) (<-chan error, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, runnerCall{ctx: ctx, conv: id, text: text, refs: len(refs)})
	if f.err != nil {
		return nil, f.err
	}
	return f.done, nil
}

func (f *fakeRunner) started() []runnerCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]runnerCall(nil), f.calls...)
}

// agentRig is a rig whose worker runs agent jobs through runner, with one
// agent job queued on conv-1 at t0.
func agentRig(t *testing.T, runner *fakeRunner) *rig {
	t.Helper()
	r := &rig{store: newMemStore(), clock: &fakeClock{now: t0}, notes: &notes{}}
	svc, err := schedule.New(schedule.Deps{
		Schedules: r.store, Jobs: r.store, Notifier: r.notes, Next: everyMinute, Clock: r.clock, Runner: runner,
	})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	t.Cleanup(svc.Stop)
	r.store.queue("s", ports.ScheduleAgentTurn, t0)
	r.store.mu.Lock()
	r.store.jobs[0].Conversation, r.store.jobs[0].Text = "conv-1", "Summarise my inbox"
	r.store.mu.Unlock()
	return r
}

func (r *rig) job() ports.Job {
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	return r.store.jobs[0]
}

func (r *rig) codesOf(code string) []ports.Notification {
	var out []ports.Notification
	for _, n := range r.notes.list() {
		if n.Code == code {
			out = append(out, n)
		}
	}
	return out
}

// classify: one case per row, in order.
func TestARefusedTurnIsClassified(t *testing.T) {
	failedTo := func(target ports.NotificationTarget) []ports.Notification {
		return []ports.Notification{{
			Source: schedule.Source, Code: ports.NotifyScheduleFailed,
			Params: map[string]string{"schedule": "s"}, Target: target,
		}}
	}
	cases := []struct {
		name  string
		err   error
		state ports.JobState
		notes []ports.Notification
	}{
		{"a busy conversation", fmt.Errorf("session: %w", errcode.New(errcode.AgentBusy)), ports.JobQueued, nil},
		{"a deleted conversation", fmt.Errorf("session: %w", ports.ErrConversationNotFound), ports.JobFailed,
			failedTo(ports.NotificationTarget{View: schedule.View})},
		{"no model", fmt.Errorf("session: %w", errcode.New(errcode.ModelNotConfigured)), ports.JobFailed,
			failedTo(ports.NotificationTarget{Conversation: "conv-1"})},
		{"anything else", errors.New("disk full"), ports.JobFailed,
			failedTo(ports.NotificationTarget{Conversation: "conv-1"})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{err: tc.err}
			r := agentRig(t, runner)
			r.clock.set(t0.Add(5 * time.Second)) // the claim's clock
			r.svc.Start(context.Background())
			if err := waitFor(func() bool { return len(runner.started()) == 1 && r.job().State != ports.JobRunning }); err != nil {
				t.Fatalf("job %+v, starts %d", r.job(), len(runner.started()))
			}
			r.svc.Stop()
			job := r.job()
			if job.State != tc.state {
				t.Errorf("job state %s, want %s", job.State, tc.state)
			}
			if tc.state == ports.JobQueued && !job.NotBefore.Equal(t0.Add(5*time.Second+time.Minute)) {
				t.Errorf("not before %v, want one minute after the claim", job.NotBefore)
			}
			got := r.notes.list()
			if len(got) != len(tc.notes) {
				t.Fatalf("notifications %+v, want %+v", got, tc.notes)
			}
			for i := range got {
				if got[i].Code != tc.notes[i].Code || got[i].Target != tc.notes[i].Target ||
					got[i].Source != tc.notes[i].Source || got[i].Params["schedule"] != "s" || len(got[i].Params) != 1 {
					t.Errorf("notification %+v, want %+v", got[i], tc.notes[i])
				}
			}
		})
	}
}

// An accepted turn: the job succeeds at once, with the job's conversation
// and text and nothing else, on a context Stop does not cancel.
func TestAnAcceptedTurnSucceedsAtOnce(t *testing.T) {
	runner := &fakeRunner{done: make(chan error, 1)}
	r := agentRig(t, runner)
	r.svc.Start(context.Background())
	if err := waitFor(func() bool { return r.job().State == ports.JobSucceeded }); err != nil {
		t.Fatalf("job %+v", r.job())
	}
	r.svc.Stop()
	calls := runner.started()
	if len(calls) != 1 || calls[0].conv != "conv-1" || calls[0].text != "Summarise my inbox" || calls[0].refs != 0 {
		t.Fatalf("starts %+v", calls)
	}
	if calls[0].ctx.Err() != nil {
		t.Errorf("the turn's context was cancelled by Stop: %v", calls[0].ctx.Err())
	}
	if got := r.notes.list(); len(got) != 0 {
		t.Errorf("notified before the turn ended: %+v", got)
	}
}

// The watcher, after Stop: finished on nil, nothing on the user's Stop,
// failed towards the conversation on any other error.
func TestTheWatcherTellsHowTheTurnEnded(t *testing.T) {
	cases := []struct {
		name string
		end  error
		code string
	}{
		{"ended normally", nil, ports.NotifyScheduleFinished},
		{"stopped by the user", fmt.Errorf("agent: %w", context.Canceled), ""},
		{"failed", errcode.New(errcode.ModelFailed), ports.NotifyScheduleFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{done: make(chan error, 1)}
			r := agentRig(t, runner)
			r.svc.Start(context.Background())
			if err := waitFor(func() bool { return r.job().State == ports.JobSucceeded }); err != nil {
				t.Fatalf("job %+v", r.job())
			}
			r.svc.Stop() // the watcher is not waited for
			runner.done <- tc.end
			close(runner.done)
			if tc.code == "" {
				time.Sleep(20 * time.Millisecond)
				if got := r.notes.list(); len(got) != 0 {
					t.Errorf("notified %+v after the user's Stop", got)
				}
				return
			}
			if err := waitFor(func() bool { return len(r.codesOf(tc.code)) == 1 }); err != nil {
				t.Fatalf("notifications %+v, want one %s", r.notes.list(), tc.code)
			}
			n := r.codesOf(tc.code)[0]
			if n.Target != (ports.NotificationTarget{Conversation: "conv-1"}) || n.Params["schedule"] != "s" ||
				len(n.Params) != 1 || n.Source != schedule.Source {
				t.Errorf("notification %+v", n)
			}
			if len(r.notes.list()) != 1 {
				t.Errorf("notifications %+v, want only %s", r.notes.list(), tc.code)
			}
		})
	}
}

// CancelByConversation cancels the agent schedules of one conversation
// and says the schedules changed; a store failure is returned.
func TestCancelByConversation(t *testing.T) {
	r, changed := changedRig(t)
	ctx := context.Background()
	for _, sc := range []ports.Schedule{
		{ID: "a", Kind: ports.ScheduleAgentTurn, Conversation: "conv-1", NextDue: t0.Add(time.Hour)},
		{ID: "b", Kind: ports.ScheduleAgentTurn, Conversation: "conv-2", NextDue: t0.Add(time.Hour)},
	} {
		if err := r.store.Put(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.svc.CancelByConversation(ctx, "conv-1"); err != nil {
		t.Fatal(err)
	}
	if a, _ := r.store.schedule("a"); !a.Cancelled {
		t.Error("the schedule of conv-1 is not cancelled")
	}
	if b, _ := r.store.schedule("b"); b.Cancelled {
		t.Error("the schedule of conv-2 was cancelled")
	}
	if changed.Load() != 1 {
		t.Errorf("changed %d times, want 1", changed.Load())
	}
	r.store.cancelErr = errors.New("locked")
	if err := r.svc.CancelByConversation(ctx, "conv-2"); !errors.Is(err, r.store.cancelErr) {
		t.Errorf("store failure: %v", err)
	}
}
