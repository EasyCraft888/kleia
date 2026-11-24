package schedule_test

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// memStore is an in-memory ScheduleStore and JobStore with the semantics
// of the sqlite adapter, enough for the loops.
type memStore struct {
	mu        sync.Mutex
	schedules map[ports.ScheduleID]ports.Schedule
	jobs      []ports.Job
	putErr    error
	dueErr    error
	listErr   error
	cancelErr error
}

func newMemStore() *memStore {
	return &memStore{schedules: map[ports.ScheduleID]ports.Schedule{}}
}

func (m *memStore) Put(_ context.Context, s ports.Schedule) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.putErr != nil {
		return m.putErr
	}
	m.schedules[s.ID] = s
	return nil
}

func (m *memStore) Cancel(_ context.Context, id ports.ScheduleID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.schedules[id]
	if !ok {
		return ports.ErrScheduleNotFound
	}
	s.Cancelled = true
	m.schedules[id] = s
	for i, j := range m.jobs {
		if j.Schedule == id && j.State == ports.JobQueued {
			m.jobs[i].State = ports.JobFailed
		}
	}
	return nil
}

func (m *memStore) Due(context.Context) ([]ports.Schedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dueErr != nil {
		return nil, m.dueErr
	}
	var out []ports.Schedule
	for _, s := range m.schedules {
		if s.Phase == ports.SchedulePending && !s.Cancelled {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NextDue.Before(out[j].NextDue) })
	return out, nil
}

func (m *memStore) MarkMissed(_ context.Context, id ports.ScheduleID, due time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.schedules[id]
	if !ok || s.Phase != ports.SchedulePending || s.Cancelled || !s.NextDue.Equal(due) {
		return ports.ErrScheduleState
	}
	s.Phase = ports.ScheduleMissed
	m.schedules[id] = s
	return nil
}

func (m *memStore) Dispatch(_ context.Context, id ports.ScheduleID, due, next time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.schedules[id]
	if !ok {
		return ports.ErrScheduleNotFound
	}
	if s.Phase == ports.ScheduleFired || s.Cancelled || !s.NextDue.Equal(due) {
		return ports.ErrScheduleState
	}
	for _, j := range m.jobs {
		if j.Schedule == id && (j.State == ports.JobQueued || j.State == ports.JobRunning) {
			return ports.ErrJobPending
		}
	}
	m.jobs = append(m.jobs, ports.Job{
		ID: ports.JobID(len(m.jobs) + 1), Schedule: id, Kind: s.Kind, Conversation: s.Conversation,
		Text: s.Text, State: ports.JobQueued, NotBefore: due,
	})
	switch {
	case s.Cron != "":
		s.NextDue, s.Phase = next, ports.SchedulePending
		m.schedules[id] = s
	case s.Kind == ports.ScheduleAgentTurn:
		delete(m.schedules, id)
	default:
		s.Phase = ports.ScheduleFired
		m.schedules[id] = s
	}
	return nil
}

func (m *memStore) List(context.Context) ([]ports.Schedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	var out []ports.Schedule
	for _, s := range m.schedules {
		if !s.Cancelled {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NextDue.Before(out[j].NextDue) })
	return out, nil
}

func (m *memStore) Dismiss(_ context.Context, id ports.ScheduleID, next time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.schedules[id]
	if !ok {
		return ports.ErrScheduleNotFound
	}
	if s.Cancelled || s.Phase == ports.SchedulePending {
		return ports.ErrScheduleState
	}
	if s.Cron != "" && s.Phase == ports.ScheduleMissed {
		s.NextDue, s.Phase = next, ports.SchedulePending
		m.schedules[id] = s
		return nil
	}
	delete(m.schedules, id)
	return nil
}

func (m *memStore) Claim(_ context.Context, now time.Time) (ports.Job, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, j := range m.jobs {
		if j.State == ports.JobQueued && !j.NotBefore.After(now) {
			m.jobs[i].State = ports.JobRunning
			return m.jobs[i], true, nil
		}
	}
	return ports.Job{}, false, nil
}

func (m *memStore) end(id ports.JobID, state ports.JobState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, j := range m.jobs {
		if j.ID == id && j.State == ports.JobRunning {
			m.jobs[i].State = state
			return nil
		}
	}
	return ports.ErrJobState
}

func (m *memStore) Succeed(_ context.Context, id ports.JobID) error {
	return m.end(id, ports.JobSucceeded)
}
func (m *memStore) Fail(_ context.Context, id ports.JobID) error { return m.end(id, ports.JobFailed) }

func (m *memStore) Release(_ context.Context, id ports.JobID, notBefore time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, j := range m.jobs {
		if j.ID == id && j.State == ports.JobRunning {
			m.jobs[i].State, m.jobs[i].NotBefore = ports.JobQueued, notBefore
			return nil
		}
	}
	return ports.ErrJobState
}

func (m *memStore) CancelByConversation(_ context.Context, conv ports.ConversationID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancelErr != nil {
		return m.cancelErr
	}
	for id, s := range m.schedules {
		if s.Kind == ports.ScheduleAgentTurn && s.Conversation == conv {
			s.Cancelled = true
			m.schedules[id] = s
			for i, j := range m.jobs {
				if j.Schedule == id && j.State == ports.JobQueued {
					m.jobs[i].State = ports.JobFailed
				}
			}
		}
	}
	return nil
}

func (m *memStore) FailRunning(context.Context) ([]ports.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ports.Job
	for i, j := range m.jobs {
		if j.State == ports.JobRunning {
			m.jobs[i].State = ports.JobFailed
			out = append(out, m.jobs[i])
		}
	}
	return out, nil
}

// queue adds a queued reminder job as Dispatch would have.
func (m *memStore) queue(schedule ports.ScheduleID, kind ports.ScheduleKind, notBefore time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs = append(m.jobs, ports.Job{
		ID: ports.JobID(len(m.jobs) + 1), Schedule: schedule, Kind: kind, State: ports.JobQueued, NotBefore: notBefore,
	})
}

func (m *memStore) states() map[ports.JobState]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[ports.JobState]int{}
	for _, j := range m.jobs {
		out[j.State]++
	}
	return out
}

func (m *memStore) schedule(id ports.ScheduleID) (ports.Schedule, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.schedules[id]
	return s, ok
}

// fakeClock moves only when the test says so.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []fakeWait
	armed   int
}

type fakeWait struct {
	at time.Time
	ch chan time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.armed++
	c.waiters = append(c.waiters, fakeWait{at: c.now.Add(d), ch: ch})
	return ch
}

func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
	kept := c.waiters[:0]
	for _, w := range c.waiters {
		if w.at.After(t) {
			kept = append(kept, w)
			continue
		}
		w.ch <- t
	}
	c.waiters = kept
}

func (c *fakeClock) arms() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.armed
}

// notes records the notifications; block, when set, holds every Notify
// until it is closed.
type notes struct {
	mu      sync.Mutex
	items   []ports.Notification
	ctxs    []context.Context
	block   chan struct{}
	entered chan struct{}
	err     error
}

func (n *notes) Notify(ctx context.Context, note ports.Notification) error {
	n.mu.Lock()
	n.items = append(n.items, note)
	n.ctxs = append(n.ctxs, ctx)
	block, entered, err := n.block, n.entered, n.err
	n.mu.Unlock()
	if entered != nil {
		entered <- struct{}{}
	}
	if block != nil {
		<-block
	}
	return err
}

func (n *notes) codes() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]string, len(n.items))
	for i, it := range n.items {
		out[i] = it.Code
	}
	return out
}

func (n *notes) list() []ports.Notification {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]ports.Notification(nil), n.items...)
}

func waitFor(cond func() bool) error {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return nil
		}
		time.Sleep(2 * time.Millisecond)
	}
	if cond() {
		return nil
	}
	return errors.New("timed out")
}
