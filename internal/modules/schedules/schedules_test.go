package schedules_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // Europe/Paris on every CI machine

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/schedules"
	"github.com/easycraft/kleia/internal/ports"
)

// scheduler is a scripted schedule service that keeps the drafts it is
// given.
type scheduler struct {
	validateErr error
	createErr   error
	listErr     error
	stored      []ports.Schedule
	validated   []schedule.Draft
	created     []schedule.Draft
}

func (s *scheduler) Validate(_ context.Context, d schedule.Draft) error {
	s.validated = append(s.validated, d)
	return s.validateErr
}

func (s *scheduler) Create(_ context.Context, d schedule.Draft) (ports.ScheduleID, error) {
	s.created = append(s.created, d)
	if s.createErr != nil {
		return "", s.createErr
	}
	return "s1", nil
}

func (s *scheduler) List(context.Context) ([]ports.Schedule, error) {
	return s.stored, s.listErr
}

func paris(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// execute runs schedules.create through the security core at its default
// level (confirm, approved once) in the conversation conv.
func execute(t *testing.T, s *scheduler, conv ports.ConversationID, args string) command.Result {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{})
	cmd := env.Wrap(t, schedules.NewIn(s, paris(t)))
	res, err := cmd.Execute(context.Background(), command.Invocation{Conversation: conv}, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestSpec(t *testing.T) {
	h := schedules.New(&scheduler{})
	if spec := h.Spec(); spec.Name != schedules.CreateName || !spec.OnceOnly || len(spec.Fixed) != 0 {
		t.Errorf("spec %+v", spec)
	}
	if e := h.Effects(); e.Impact != command.SideEffect || e.Output != command.Trusted {
		t.Errorf("effects %+v", e)
	}
}

func TestCreatesAReminderAtALocalTime(t *testing.T) {
	s := &scheduler{}
	at := time.Date(2026, 11, 24, 9, 0, 0, 0, paris(t))
	s.stored = []ports.Schedule{{ID: "other"}, {ID: "s1", NextDue: at.UTC()}}
	res := execute(t, s, "c", `{"kind":"reminder","text":"Call the bank","at":"2026-11-24T09:00"}`)
	if res.Status != command.StatusSuccess || res.Output.Text != "Scheduled reminder s1 for 2026-11-24T09:00:00+01:00." {
		t.Fatalf("result %s %q %s", res.Status, res.Output.Text, res.Note)
	}
	if len(s.validated) != 1 || len(s.created) != 1 {
		t.Fatalf("validated %d, created %d, want 1 each", len(s.validated), len(s.created))
	}
	d := s.created[0]
	if d.Kind != ports.ScheduleReminder || d.Conversation != "" || d.Text != "Call the bank" || !d.At.Equal(at) || d.Cron != "" {
		t.Errorf("draft %+v", d)
	}
}

func TestAReminderFromAnIncognitoConversationIsAllowed(t *testing.T) {
	// D17: the service refuses only an agent_turn; the tool never gives a
	// reminder its conversation, so nothing ties it to the incognito one.
	s := &scheduler{}
	res := execute(t, s, "secret", `{"kind":"reminder","text":"x","at":"2026-11-24T09:00"}`)
	if res.Status != command.StatusSuccess || len(s.created) != 1 || s.created[0].Conversation != "" {
		t.Errorf("result %s %s, created %+v", res.Status, res.Note, s.created)
	}
}

func TestCreatesAnAgentTaskOnACron(t *testing.T) {
	next := time.Date(2026, 11, 30, 9, 0, 0, 0, paris(t))
	s := &scheduler{stored: []ports.Schedule{{ID: "s1", NextDue: next}}}
	res := execute(t, s, "conv-1", `{"kind":"agent_turn","text":"Summarise","cron":"0 9 * * 1"}`)
	want := "Scheduled agent task s1 every `0 9 * * 1`, next 2026-11-30T09:00:00+01:00."
	if res.Status != command.StatusSuccess || res.Output.Text != want {
		t.Fatalf("result %s %q %s", res.Status, res.Output.Text, res.Note)
	}
	if d := s.created[0]; d.Kind != ports.ScheduleAgentTurn || d.Conversation != "conv-1" || d.Cron != "0 9 * * 1" || !d.At.IsZero() {
		t.Errorf("draft %+v", d)
	}

	// The schedule cannot be read back: the result says what it can.
	s = &scheduler{listErr: errors.New("busy")}
	res = execute(t, s, "conv-1", `{"kind":"reminder","text":"x","cron":"0 9 * * 1"}`)
	if res.Status != command.StatusSuccess || res.Output.Text != "Scheduled reminder s1 every `0 9 * * 1`." {
		t.Errorf("result %s %q", res.Status, res.Output.Text)
	}
}

func TestRefusesBeforeTheDialog(t *testing.T) {
	cases := []struct {
		name, conv, args, note string
	}{
		{"daylight saving gap", "c", `{"kind":"reminder","text":"x","at":"2026-03-29T02:30"}`, "schedule.time_nonexistent"},
		{"no such date", "c", `{"kind":"reminder","text":"x","at":"2026-13-40T25:61"}`, "schedule.time_invalid"},
		{"an offset", "c", `{"kind":"reminder","text":"x","at":"2026-11-24T09:00+01:00"}`, ""},
		{"UTC", "c", `{"kind":"reminder","text":"x","at":"2026-11-24T09:00Z"}`, ""},
		{"both at and cron", "c", `{"kind":"reminder","text":"x","at":"2026-11-24T09:00","cron":"0 9 * * 1"}`, "exactly one of at and cron"},
		{"neither at nor cron", "c", `{"kind":"reminder","text":"x"}`, "exactly one of at and cron"},
		{"agent_turn outside a conversation", "", `{"kind":"agent_turn","text":"x","cron":"0 9 * * 1"}`, "agent_turn needs a conversation; use kind reminder"},
		{"unknown kind", "c", `{"kind":"alarm","text":"x","cron":"0 9 * * 1"}`, ""},
		{"empty text", "c", `{"kind":"reminder","text":"","cron":"0 9 * * 1"}`, ""},
	}
	for _, c := range cases {
		s := &scheduler{}
		env := commandtest.NewEnv(t, command.Deps{})
		res, err := env.Wrap(t, schedules.NewIn(s, paris(t))).Execute(context.Background(),
			command.Invocation{Conversation: ports.ConversationID(c.conv)}, json.RawMessage(c.args))
		if err != nil {
			t.Fatal(err)
		}
		if res.Status != command.StatusInvalidArgs || !strings.Contains(res.Note, c.note) {
			t.Errorf("%s: %s %q, want invalid_args with %q", c.name, res.Status, res.Note, c.note)
		}
		if len(s.validated)+len(s.created) != 0 || len(env.Approver.Requests()) != 0 {
			t.Errorf("%s: reached the service (%d, %d) or the user (%d)",
				c.name, len(s.validated), len(s.created), len(env.Approver.Requests()))
		}
	}
}

func TestTheServiceRefusal(t *testing.T) {
	past := errcode.New(errcode.ScheduleTimePast, "now", "2026-11-23T09:00:00+01:00", "weekday", "Monday")

	// In Prepare: the model reads the code, the user is not asked.
	s := &scheduler{validateErr: past}
	env := commandtest.NewEnv(t, command.Deps{})
	res, err := env.Wrap(t, schedules.NewIn(s, paris(t))).Execute(context.Background(),
		command.Invocation{Conversation: "c"}, json.RawMessage(`{"kind":"reminder","text":"x","at":"2026-11-23T08:30"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != command.StatusInvalidArgs || !strings.Contains(res.Note, past.Error()) ||
		len(env.Approver.Requests()) != 0 || len(s.created) != 0 {
		t.Errorf("prepare: %s %q, asked %d, created %d", res.Status, res.Note, len(env.Approver.Requests()), len(s.created))
	}

	// A blank text passes the schema's minLength; the service refuses it.
	s = &scheduler{validateErr: errcode.New(errcode.ScheduleTextEmpty)}
	env = commandtest.NewEnv(t, command.Deps{})
	res, err = env.Wrap(t, schedules.NewIn(s, paris(t))).Execute(context.Background(),
		command.Invocation{Conversation: "c"}, json.RawMessage(`{"kind":"reminder","text":"   ","cron":"0 9 * * 1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != command.StatusInvalidArgs || !strings.Contains(res.Note, string(errcode.ScheduleTextEmpty)) ||
		len(env.Approver.Requests()) != 0 || len(s.created) != 0 {
		t.Errorf("blank text: %s %q, asked %d, created %d", res.Status, res.Note, len(env.Approver.Requests()), len(s.created))
	}

	// In Run: the time passed while the user read the dialog.
	s = &scheduler{createErr: fmtWrap(past)}
	res = execute(t, s, "c", `{"kind":"reminder","text":"x","at":"2026-11-24T09:00"}`)
	if res.Status != command.StatusInvalidArgs || !strings.Contains(res.Note, "schedule.time_past now=") || len(s.created) != 1 {
		t.Errorf("run: %s %q, created %d", res.Status, res.Note, len(s.created))
	}

	// Any other failure: failed, without the store's message.
	for _, s := range []*scheduler{{validateErr: errors.New("disk full")}, {createErr: errors.New("disk full")}} {
		res = execute(t, s, "c", `{"kind":"reminder","text":"x","at":"2026-11-24T09:00"}`)
		if res.Status != command.StatusFailed || strings.Contains(res.Note, "disk full") {
			t.Errorf("store failure: %s %q", res.Status, res.Note)
		}
	}
}

func fmtWrap(err error) error {
	return errors.Join(errors.New("schedule"), err)
}

func TestRunOutsideTheCore(t *testing.T) {
	h := schedules.NewIn(&scheduler{}, paris(t))
	if _, err := h.Run(context.Background(), json.RawMessage(`{`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("malformed arguments: %v", err)
	}
	if _, err := h.Prepare(context.Background(), json.RawMessage(`{"kind":"agent_turn","text":"x","cron":"0 9 * * 1"}`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("agent_turn without an invocation: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	h = schedules.NewIn(&scheduler{createErr: context.Canceled}, paris(t))
	_, err := h.Run(ctx, json.RawMessage(`{"kind":"reminder","text":"x","cron":"0 9 * * 1"}`))
	if !errors.Is(err, context.Canceled) || errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("a cancelled call: %v", err)
	}
}
