# Plan: schedules

Two tables share one database. A schedule says when. A job says do this
once. The cron loop only inserts a job. A second loop claims jobs and runs
them, each in its own goroutine. Security stays ahead of both: a schedule
never runs a tool, a job never invents a permission, and nothing starts work
the user did not still have a chance to refuse.

This replaces [queues-cron-cache.md](queues-cron-cache.md). The decisions
are recorded in [ADR 0043](../adr/0043-schedules.md). It is the
behaviour that was [E13-17](https://github.com/EasyCraft888/kleia/issues/129),
now epic [E22](https://github.com/EasyCraft888/kleia/issues/253):
[#254](https://github.com/EasyCraft888/kleia/issues/254),
[#255](https://github.com/EasyCraft888/kleia/issues/255),
[#256](https://github.com/EasyCraft888/kleia/issues/256),
[#257](https://github.com/EasyCraft888/kleia/issues/257).

## Security

These rules win over every later section.

1. The cron loop does not execute anything. It inserts one job. The worker
   is the only executor. A reminder job emits a notification. An agent job
   calls `session.Manager.Start` on the conversation copied onto the job.
   The turn then follows the same path as a message the user sent: policy,
   confirmation, contamination, journal. There is no `registry.Execute` on
   either loop, no `CallerScheduler`, and no `Contaminated: false`.
   Contamination is the conversation's, loaded with it and updated by the
   agent loop. This closes the taint gap in audit K-6.
2. Permissions are read when the worker runs the turn, not when the schedule
   is saved and not when the job is inserted. A change in Settings applies
   to a job that has not started. Neither loop stores a permission decision.
3. Nothing that is "to confirm" or forbidden runs because the app is
   unattended. Confirmation is the chat dialog and `validation.pending`, and
   it lives only as long as the process does. A quit drops that dialog. The
   same call is not resumed, and it is not started again on the next launch.
4. A schedule that is already due when the cron loop starts does not insert
   a job. The screen shows it. A job is inserted only from an explicit user
   action, or from a fire the loop was waiting for and observes within one
   minute of its due time. A later wake leaves the schedule missed and
   inserts nothing. Opening the app, or opening the lid, does not start a
   turn.
5. Inserting the job and advancing the schedule happen in one transaction.
   The job is marked succeeded when `Start` accepts, or when the reminder
   has been handed off, not when the turn finishes. A job still `running`
   when the process starts is marked `failed` and is never claimed again.
   There is no lease that puts a running job back on the queue. Replaying
   would repeat a side effect that may already have happened.
6. Creating a schedule from the model is a tool, wrapped by the security
   core, defaulting to confirm. The tool writes a schedule. It does not
   insert a job and it does not run one. The screen writes a schedule only
   from a user action, the same way Settings does. The model cannot reach
   that service. Firing a schedule the user already confirmed does not ask
   a second time. The tools inside the turn still do.
7. A conversation that is already running is refused with the existing
   busy error. The worker does not start a second turn on it. `Start` has
   not been called, so the job returns to `queued` with a later
   `not_before`. It is not failed and it is not shown as missed.
8. Native notifications carry a code and no reminder text, no prompt, and
   no tool arguments. That text stays in the app. The lock screen stays as
   quiet as the budget and validation notifications.
9. The database file lives under the data directory, mode `0700` like the
   other databases, and its path is listed from `appdirs.Protected()`. A
   schedule and a job hold the user's text and nothing else: no keys, no
   message history, no tool output.

## Mechanism

A schedule holds the next due time, an optional cron expression, the text,
the kind, and whether it has been cancelled. `robfig/cron` `ParseStandard`
computes the next fire. The library does not run a clock. The cron loop
reads SQLite and inserts a job. It does not notify, and it does not call
`Start`.

The worker claims queued jobs whose `not_before` has passed, one
`UPDATE … RETURNING` each, and starts a goroutine per claim. At most four
run at once. The goroutine is the only place a reminder is sent or a turn
is started.

If the app was closed, the schedule is still due and the screen shows it.
No job exists for that occurrence until the user runs it.

Shutdown stops both loops and waits until every goroutine has either
finished its accept-or-notify step or put its job back to `queued`. Then
the databases close. `Start` detaches an accepted turn from that
cancellation, which is what the session already does. Neither loop calls
`Manager.Cancel`: a cancel while an approval is pending makes the Command
journal a rejection, the wrong record for "the process is exiting".

The clock and the function `next(expr, from) (time.Time, error)` are
injected. Tests pass a fake clock. `cmd/assistant` passes `ParseStandard`,
and an expression whose `Next` is zero (`0 0 30 2 *`) is an error. Both
loops sleep only through the clock, never more than 30 s, also when idle,
and reread the wall clock and SQLite on every wake: a monotonic timer does
not count the machine's sleep. A reminder may come up to about 30 s after
its minute.

### Schedule

| Column | Meaning |
| --- | --- |
| `id` | Stable id. |
| `kind` | `reminder` or `agent_turn`. |
| `conversation` | Required for `agent_turn`. Empty for a reminder. |
| `text` | Reminder text, or the message given to the agent. |
| `cron` | Empty, or a five-field cron expression accepted by `ParseStandard`. |
| `next_due` | Unix nanoseconds. Always set. For a cron row, the next occurrence. |
| `cancelled` | A cancelled row never dispatches. |
| `phase` | `pending`, `missed` or `fired`. Missed when a due time was not observed within the grace; fired for a delivered one-shot reminder, kept until dismissed. |

The phase changes only along these transitions; any other is refused with
`ports.ErrScheduleState`:

- pending → missed: at start, or on a late wake.
- Dispatch of a pending one-shot: a reminder becomes fired, an agent_turn
  row is deleted. A cron stays pending with `next_due` advanced.
- Run on a missed schedule: the same three outcomes.
- Dismiss: a missed one-shot is deleted, a missed cron goes back to pending
  at its next future occurrence, a fired reminder is deleted.

One-shot and cron share the table. "Tomorrow at 9" is a `next_due` and an
empty `cron`. "Every Monday at 9" is a cron expression and a `next_due`
computed from it. A row with neither a future `next_due` nor a cron is
rejected at the boundary.

### Job

| Column | Meaning |
| --- | --- |
| `id` | The row id. |
| `schedule` | The schedule this occurrence came from. No foreign key: a consumed one-shot agent_turn is deleted, its job stays. |
| `kind`, `conversation`, `text` | Copied from the schedule at insert. The worker does not read the schedule again. |
| `state` | `queued`, `running`, `succeeded`, `failed`. |
| `not_before` | Unix nanoseconds. A busy conversation sets this so the worker waits before claiming again. |

Claim moves `queued` to `running`. Succeeded and failed are terminal. A
running job found at startup is marked failed and is not claimed.

### What the cron loop does

On start, every schedule with `next_due` already past is marked `missed`
and gets no job. The timer is armed for the soonest `next_due` strictly
after now.

On wake, for the schedule that is due:

- Later than one minute after `next_due`: mark it missed, insert nothing.
- `cancelled`: insert nothing.
- A job for this schedule is already `queued` or `running`: insert nothing
  and do not advance `next_due`. The next wake decides again.
- Otherwise, one transaction inserts the job, copied from the schedule, and
  consumes the occurrence. A one-shot schedule is done. A cron schedule's
  `next_due` becomes the next occurrence strictly after this fire. If that
  computation fails, the schedule is marked missed and no job is inserted.

A pass that marked at least one schedule missed sends one `schedule.missed`.

Dismiss, from the screen, on a missed schedule: a one-shot is deleted; a
cron moves `next_due` to the next future occurrence and goes back to
pending.
Run, from the screen, inserts one job the same way, without waiting for the
grace. It still refuses a second job while one is `queued` or `running`.

### What the worker does

Claim one queued job with `not_before` in the past. Run it in a goroutine.
Stop claiming while four are in flight.

- `reminder`: emit `schedule.due` with no text parameter, then `succeeded`.
- `agent_turn`: call `Start`. If it accepts, `succeeded`. The turn's later
  outcome is the finished or failed notification, not a second job.
- Busy conversation: `Start` was not called. The job returns to `queued`
  with `not_before` one minute past now.
- No model configured, a deleted conversation, or anything else the worker
  cannot carry out: `failed`, and `schedule.failed` is sent. It is not
  claimed again. The user runs the schedule to insert a new job.

### Notifications

| Code | When | Parameters |
| --- | --- | --- |
| `schedule.due` | A reminder was delivered. | `schedule`: its id, never its text. The click opens the schedules screen on that line. |
| `schedule.missed` | A cron-loop pass marked at least one schedule missed. | None. The click opens the schedules screen. |
| `schedule.finished` | A scheduled turn accepted by `Start` has ended. | None. The click opens the conversation. |
| `schedule.failed` | The worker failed a job, or that turn ended with an error. | `schedule`. The click opens the conversation; for a reminder or a deleted conversation, the schedules screen. |

Their source is `schedules`.

`validation.pending` is unchanged and is the only notification of a
confirmation. `en` and `fr` locale keys ship with the codes. The backend
still returns codes, never sentences.

## Where it lives

`internal/domain/schedule` holds both loops. The cron loop decides what is
due, missed, or dispatched. The worker claims and executes. The package
imports ports only. It receives a `Runner` whose method is `Start`,
satisfied by `session.Manager`, and a `Notifier`. It does not import the
registry, Wails, adapters, or `robfig/cron`.

`internal/ports/schedule.go` is the two stores, stdlib only, grown ticket
by ticket:

- `ScheduleStore`: `Put(ctx, Schedule)`, `Cancel(ctx, id)` (already
  cancelled is nil, unknown is `ErrScheduleNotFound`; its `queued` job is
  failed in the same transaction, without a notification, a `running` one
  left alone), `Due(ctx)` (pending
  and not cancelled, by `next_due` then id), `MarkMissed(ctx, id, due)`,
  `Dispatch(ctx, id, due, next)` (consumes exactly the occurrence `due` and
  inserts its job, one transaction; `ErrJobPending` while a job is queued or
  running, `ErrScheduleState` for another occurrence). `List` and `Dismiss`
  come with the screen.
- `JobStore`: `Claim(ctx, now) (Job, bool, error)` (one `UPDATE …
  RETURNING`), `Succeed(ctx, id)`, `Fail(ctx, id)`, `FailRunning(ctx)
  ([]Job, error)`. `Release` comes with agent jobs.

`ports/doc.go` names the ports and the `TestPorts` map lists them.

`internal/adapters/sqlite` opens `Dirs.Schedules`, which is
`data/schedules.db`, through the existing `open` helper, with its own
migrations. Times are unix nanoseconds, as in the other databases. The path
is included in `Protected()`.

`cmd/assistant` builds the stores, passes `ParseStandard` and the clock,
starts both loops before `desktop.Run`, and on the way out cancels them and
waits before any `Close`. The first implementation commit records the next
free ADR, adds its row to `docs/adr/README.md`, and adds it to the VitePress
sidebar. ADR 0005 is not amended. 0011 is not assumed: other open epics
record ADRs too.

The screen lives in `frontend/src/features/schedules/`, imported through its
`index.ts`. Strings go through the locales.

## Delivery

Four slices. Each one is behaviour, covered by Gherkin, and `task check`
stays green. Security scenarios are part of the first slice that can express
them, not a later pass.

1. **Stores and both loops.** A reminder due while the app is running
   becomes one job, and a goroutine notifies once. A reminder due while the
   app was closed is listed as missed and gets no job. A wake more than a
   minute late inserts nothing. Cancel prevents the dispatch. A job left
   `running` is failed on the next start and is not claimed. Restart leaves
   the schedules in place. Shutdown waits for both loops. Invalid cron is
   refused.
2. **Screen.** The user lists upcoming and missed schedules, creates one,
   cancels one, dismisses a missed one, and runs a missed one. Run inserts
   a job. The user-guide page ships with the screen. An agent job waits for
   slice 4 to gain a handler; until then the worker fails that kind.
3. **The agent creates a schedule.** The tool goes through the security core
   and asks for confirmation. A tainted conversation still asks. The tool's
   effect is the schedule, nothing more. "Tomorrow at 9" and a cron
   expression both persist.
4. **Agent jobs.** The worker calls `Start` and marks the job succeeded when
   `Start` accepts. A busy conversation puts the job back to `queued`. A
   quit during the turn does not insert another job and does not reclaim
   the one already succeeded. Confirmation during the turn is the chat
   dialog. `schedule.finished` and `schedule.failed` carry no text. The
   Monday mail digest waits on the mail module; this slice runs against the
   tools that already exist.

## Out of this plan

No broker, in-process or not. No visibility timeout, no retry, no backoff,
and no dead-letter queue. A failed job stays failed. No parked approval and
no paused turn. No generic cache, and the provider catalog keeps its own
map. No second agent loop. Catch-up modes `run_once` and `run_all` are not
built: a missed occurrence is shown once, and a cron continues at its next
future time after the user dismisses or runs it.

Another caller may insert a job later. It gets the same worker, the same
four goroutines, and the same rule that a running job is never claimed
again. That caller is not part of this epic.
