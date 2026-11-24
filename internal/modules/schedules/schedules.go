// Package schedules is the tool schedules.create (E22-3, ADR 0043): the
// model adds a reminder or an agent schedule from the conversation. The
// tool writes one schedule through schedule.Service, the single write path
// of the schedules; it inserts no job and runs none.
//
// The schedule is checked in Prepare, before the user is asked, so an
// invalid one comes back to the model as its code without any dialog; Run
// writes it once confirmed, and the service checks it again. The tool is
// once only: every creation is confirmed, no session grant ever covers it.
package schedules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/schedule"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ID is the module, and the prefix of its tool.
const ID = "schedules"

// CreateName is the name of the tool.
const CreateName = ID + ".create"

const createSchema = `{
  "type": "object",
  "required": ["kind", "text"],
  "properties": {
    "kind": {"type": "string", "enum": ["reminder", "agent_turn"], "description": "reminder: a notification to the user, no model. agent_turn: the text is sent again as a user message in this conversation."},
    "text": {"type": "string", "minLength": 1, "description": "The reminder's text, or the message the agent receives."},
    "at": {"type": "string", "pattern": "^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}(:\\d{2})?$", "description": "Once, at this local wall time YYYY-MM-DDTHH:MM, without an offset. Not with cron."},
    "cron": {"type": "string", "minLength": 1, "description": "Repeat on this five-field cron expression, in local time (0 9 * * 1: Mondays at 09:00). Not with at."}
  },
  "additionalProperties": false
}`

const description = "Schedule a reminder or an agent task. " +
	"A reminder is a notification to the user at that time, with no model. " +
	"An agent task (agent_turn) sends the text again as a user message in THIS conversation at that time; " +
	"its tools may still ask the user. " +
	"Give at, a local wall time YYYY-MM-DDTHH:MM, never an offset or UTC; or cron, five fields in local time, no @. " +
	"You don't know today's date: a past time is refused with the current local date and time, " +
	"use it to resolve \"tomorrow at 9\" and call again. " +
	"Ask the user only when the intent is unclear, not to learn the date."

// textUnavailable is what the model is told when the schedule cannot be
// written: never the store's own error.
const textUnavailable = "the schedules are unavailable"

// errNoConversation refuses an agent_turn outside a conversation.
var errNoConversation = errors.New("agent_turn needs a conversation; use kind reminder")

// errWhen refuses a call that gives both at and cron, or neither.
var errWhen = errors.New("give exactly one of at and cron")

// Scheduler is the schedule service as the tool needs it
// (*schedule.Service).
type Scheduler interface {
	// Validate checks a draft with the rules of Create, writing nothing.
	Validate(ctx context.Context, d schedule.Draft) error
	// Create validates the draft again and writes it.
	Create(ctx context.Context, d schedule.Draft) (ports.ScheduleID, error)
	// List returns the schedules not cancelled: the tool reads back the
	// time it stored.
	List(ctx context.Context) ([]ports.Schedule, error)
}

// Create is the schedules.create tool.
type Create struct {
	svc  Scheduler
	zone *time.Location // the machine's (time.Local), where wall times are read
}

// New creates the tool over the schedule service.
func New(svc Scheduler) *Create {
	return &Create{svc: svc, zone: time.Local}
}

// Spec implements command.Handler. The tool is once only (human decision,
// E22-3): every creation is confirmed.
func (c *Create) Spec() command.Spec {
	return command.Spec{
		Name:        CreateName,
		Description: description,
		InputSchema: json.RawMessage(createSchema),
		OnceOnly:    true,
	}
}

// Effects implements command.Handler: a schedule acts later; the result is
// the tool's own.
func (c *Create) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

// Prepare implements command.Preparer: it checks the schedule before the
// user is asked, and changes nothing.
func (c *Create) Prepare(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
	d, err := c.draft(ctx, args)
	if err != nil {
		return command.Prepared{}, err
	}
	if err := c.svc.Validate(ctx, d); err != nil {
		return command.Prepared{}, refusal(ctx, err)
	}
	return command.Prepared{}, nil
}

// Run implements command.Handler: it writes the schedule, once.
func (c *Create) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	d, err := c.draft(ctx, args)
	if err != nil {
		return command.Output{}, err
	}
	id, err := c.svc.Create(ctx, d)
	if err != nil {
		return command.Output{}, refusal(ctx, err)
	}
	return command.Output{Text: c.result(ctx, id, d)}, nil
}

// result tells the model the schedule's id and the local time stored, with
// its offset, read back from the service; the draft's own time if it
// cannot be read.
func (c *Create) result(ctx context.Context, id ports.ScheduleID, d schedule.Draft) string {
	due := d.At
	if list, err := c.svc.List(ctx); err == nil {
		for _, sc := range list {
			if sc.ID == id {
				due = sc.NextDue
			}
		}
	}
	what := "reminder"
	if d.Kind == ports.ScheduleAgentTurn {
		what = "agent task"
	}
	if d.Cron == "" {
		return fmt.Sprintf("Scheduled %s %s for %s.", what, id, c.stamp(due))
	}
	if due.IsZero() {
		return fmt.Sprintf("Scheduled %s %s every `%s`.", what, id, d.Cron)
	}
	return fmt.Sprintf("Scheduled %s %s every `%s`, next %s.", what, id, d.Cron, c.stamp(due))
}

// stamp is a local time in RFC 3339, with its offset.
func (c *Create) stamp(t time.Time) string {
	return t.In(c.zone).Format(time.RFC3339)
}

// draft reads the arguments: exactly one of at and cron, and the
// conversation of the call for an agent_turn. A reminder never keeps a
// conversation.
func (c *Create) draft(ctx context.Context, args json.RawMessage) (schedule.Draft, error) {
	var in struct {
		Kind string  `json:"kind"`
		Text string  `json:"text"`
		At   *string `json:"at"`
		Cron *string `json:"cron"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return schedule.Draft{}, fmt.Errorf("%s: %w", CreateName, command.ErrInvalidArgs)
	}
	if (in.At == nil) == (in.Cron == nil) {
		return schedule.Draft{}, invalid(errWhen)
	}
	d := schedule.Draft{Kind: ports.ScheduleKind(in.Kind), Text: in.Text}
	if in.Cron != nil {
		d.Cron = *in.Cron
	} else {
		at, err := schedule.ParseLocal(*in.At, c.zone)
		if errors.Is(err, schedule.ErrTimeFormat) {
			return schedule.Draft{}, invalid(errcode.Wrap(errcode.ScheduleTimeInvalid, err))
		}
		if err != nil {
			return schedule.Draft{}, invalid(err)
		}
		d.At = at
	}
	if d.Kind == ports.ScheduleAgentTurn {
		inv, ok := command.InvocationFrom(ctx)
		if !ok || inv.Conversation == "" {
			return schedule.Draft{}, invalid(errNoConversation)
		}
		d.Conversation = inv.Conversation
	}
	return d, nil
}

// refusal is what the model is told of the service's error: a code of the
// rules (cron_invalid, time_past…) as invalid arguments, the model reading
// "code k=v"; anything else as a failure, without the store's message. A
// cancelled or expired call keeps its context error.
func refusal(ctx context.Context, err error) error {
	if _, ok := errcode.As(err); ok {
		return invalid(err)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", CreateName, ctx.Err())
	}
	return fmt.Errorf("%s: %s", CreateName, textUnavailable)
}

func invalid(err error) error {
	return fmt.Errorf("%s: %w: %w", CreateName, command.ErrInvalidArgs, err)
}
