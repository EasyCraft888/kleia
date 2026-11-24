# 0043 – Schedules: a schedule table, a job table, a cron loop and a worker

- Status: accepted
- Date: 2026-11-24

## Context

Epic E22 lets the user, and the model through a confirmed tool, ask Kleia to
do something later: a reminder at a time, or a message sent to the agent on
a conversation, once or on a cron. The plan is
[schedules.md](../design/schedules.md), which replaces the generic queue,
cron and cache plan.

Two constraints shape it. Security first: nothing scheduled may run a tool
the user did not still have a chance to refuse, and a schedule must not
widen a permission (audit K-6, K-12). Then the desktop: the app is closed
for hours, the machine sleeps, and a monotonic timer does not count the
sleep.

This record is proposed by E22-1 and completed by the later tickets of the
epic.

## Decision

### Two tables, one file

- `data/schedules.db`, opened through the SQLite helper with its own
  migrations, times in unix nanoseconds, listed from `appdirs.Protected()`
  (`Dirs.Schedules`).
- A **schedule** says when: `id`, `kind` (`reminder` or `agent_turn`),
  `conversation` (agent_turn only), `text`, `cron` (empty for a one-shot),
  `next_due`, `phase`, `cancelled`. Its id is 12 random bytes in hex,
  carried in notification parameters, never its text.
- A **job** says do this once: `id` (the row id), `schedule` (no foreign
  key: a consumed one-shot agent_turn is deleted, its job stays), `kind`,
  `conversation` and `text` copied at insert, `state` (`queued`, `running`,
  `succeeded`, `failed`), `not_before`.
- The ports (`internal/ports/schedule.go`, standard library only) are
  `ScheduleStore{Put, Cancel, Due, MarkMissed, Dispatch}` and
  `JobStore{Claim, Succeed, Fail, FailRunning}`. They grow ticket by ticket:
  `List` and `Dismiss` (E22-2), `Release` and `CancelByConversation`
  (E22-4). The adapter never reads the clock and never parses cron.
- `Cancel` also fails the schedule's `queued` job in the same transaction,
  without notifying: a cancelled schedule's job never runs. A `running` job
  is left alone; neither loop cancels a running turn.
- Its transactions begin `IMMEDIATE` (`_txlock=immediate`): `Dispatch`
  (and `Dismiss`, E22-2) read, then write, while the worker writes on
  another connection of the pool. A deferred transaction that turns from a
  read into a write gets `SQLITE_BUSY` at once instead of waiting on
  `busy_timeout`; an immediate one takes the write lock at `BEGIN` and
  waits (E22-1).

### Cron (D2)

- Exactly five fields. `@` descriptors and `TZ=`/`CRON_TZ=` are refused
  (`schedule.cron_invalid`). Evaluated in the machine's time zone;
  `next_due` is an absolute instant.
- The domain validates through an injected `next(expr, from)`. Only
  `cmd/assistant` imports `robfig/cron/v3`, whose `ParseStandard` computes
  the next occurrence and runs no clock. An expression without a next
  occurrence (a zero `Next`, e.g. `0 0 30 2 *`) is an error.
- A one-shot time is a local wall time without offset
  (`schedule.ParseLocal`): a time skipped by a daylight saving change is
  `schedule.time_nonexistent`, a repeated one is accepted, a time not in the
  future is `schedule.time_past`.

### Clock and waits (D3, D4)

- A `Clock{Now; After}` interface local to `internal/domain/schedule`, the
  system clock when nil. No clock port.
- Both loops sleep only through `Clock.After`, never more than 30 s, also
  when idle, and reread the wall clock and SQLite on every wake: macOS
  monotonic timers do not count sleep. A reminder may fire up to about 30 s
  after its minute.

### The cron loop only inserts jobs

- A pass reads `Due` (pending, not cancelled, by `next_due` then id):
  - on the first pass after start, everything already due is **missed**;
  - afterwards, a due time observed more than **one minute** late is
    missed;
  - otherwise the occurrence is dispatched; a cron whose next occurrence
    cannot be computed is missed.
- `Dispatch(id, due, next)` consumes exactly the occurrence `due` and
  inserts its job, `not_before = due`, in **one transaction**. A stored
  `next_due` other than `due` is `ErrScheduleState`.
- At most one queued-or-running job per schedule (D7): a partial unique
  index `jobs(schedule) WHERE state IN ('queued','running')`. Dispatch then
  returns `ErrJobPending`, rolls back, and `next_due` does not move; the next
  late pass marks the occurrence missed.
- The cron loop never notifies a schedule's delivery and never starts a
  turn. It sends one `schedule.missed` per pass that marked at least one
  schedule missed (D13).

### Phase (D6)

One column, `phase`: `pending`, `missed`, `fired`. Allowed transitions, any
other refused with `ErrScheduleState`:

- pending → missed: at start, or on a late wake.
- Dispatch of a pending one-shot: reminder → fired, agent_turn → row
  deleted; a cron stays pending with `next_due` advanced.
- Run on a missed schedule (E22-2): the same three outcomes.
- Dismiss (E22-2): a missed one-shot is deleted; a missed cron goes back to
  pending at its next future occurrence; a fired reminder is deleted.

A fired reminder stays on the screen, with its text, until dismissed.

### The worker is the only executor

- It claims with one `UPDATE … WHERE id = (SELECT … ORDER BY not_before, id
  LIMIT 1) RETURNING`, and runs each job in its own goroutine, **at most
  four at once**.
- A reminder sends `schedule.due` with `Params{schedule: id}` and
  `Target.View "schedules"`, no text (D12), then the job is `succeeded`.
- An agent job calls `session.Manager.Start` on the conversation copied onto
  the job (E22-4): an ordinary turn, through policy, confirmation,
  contamination and journal. No `registry.Execute` and no
  `Contaminated: false` on either loop. The job is `succeeded` when `Start`
  accepts. The runner is `schedule.Runner`, exactly the signature of
  `Manager.Start`; the text is sent with no attachment, no skill and no
  context value, as a `RoleUser`/`OriginUser` message, as if typed. A
  service built without a runner fails that kind
  (`schedule.runner_unavailable`).
- Outcomes (D10): `agent.busy` puts the job back to `queued` with
  `not_before = now + 1 min` (`JobStore.Release`, now being the claim's
  clock; Start was not called); `model.not_configured`, a deleted
  conversation or any other error fails it. The code is logged,
  never the text.
- `schedule.failed` (D11) is sent for every job the worker fails, with
  `Params{schedule: id}`; its click opens the conversation of an agent job,
  the schedules screen for a reminder or a deleted conversation.
- `schedule.finished` (D14, E22-4) is sent by an untracked watcher reading
  the turn's outcome after `Succeed`, outside the four slots and not waited
  for at shutdown. A turn the user stopped sends neither finished nor
  failed.
- The notification source of all of them is `schedules`, mutable like any
  source: muting it silences reminders.

### A deleted conversation (D19)

- `attachment.Keeper.DeleteConversation` is the only path that deletes a
  conversation. Its functional option `WithOnConversationDeleted` is called
  once the conversation is gone and before its blobs are, on a context
  detached with `WithoutCancel`; it returns nothing and never calls back
  into the Keeper. `cmd/assistant` wires it to
  `schedule.Service.CancelByConversation`, which cancels every agent
  schedule of that conversation (`ScheduleStore.CancelByConversation`,
  which fails their `queued` jobs as `Cancel` does),
  best effort: a failure logs its code, and a job of that conversation then
  fails with `schedule.failed` towards the schedules screen (D11). No
  domain package imports the other.

### Restart and shutdown (D5, D9)

- At `Start`, `FailRunning` fails every job left `running` and sends
  `schedule.failed` for each. It is never claimed again: at-most-once. A
  crash between `Start` accepting and `Succeed` fails a job whose turn ran,
  which is accepted. There is no lease and no visibility timeout.
- `Stop` cancels both loops and waits on one WaitGroup for them and for
  every job goroutine until its accept-or-notify step ends; that step runs
  on a context detached with `WithoutCancel`. `cmd/assistant` registers
  `defer Stop()` last, right before `Start` and the desktop run, so it runs
  first: the loops and the jobs in flight end before `schedules.db`, the
  journal, the knowledge index and the MCP servers close. A stopped service
  can be started again. Neither loop calls `Manager.Cancel`: a cancel records a refusal,
  the wrong record for a quit.

### Grants and retention (D20, D21)

- A "for this session" grant given on a clean conversation also covers a
  scheduled turn on that conversation until the app quits. There is no
  `Unattended` flag.
- A scheduled turn may start while Kleia is locked (ADR 0042): background
  work continues, the turn's stream is dropped by `AgentSink` while locked,
  a confirmation it raises waits for the unlock, and the session grants
  (D20) apply as for any turn.
- Ended jobs, succeeded or failed, are kept. This epic purges nothing.

## Consequences

- One write path: every schedule write goes through `schedule.Service`; the
  screen and the tool never call the store.
- No broker, retry, backoff, dead letter, `run_once` or `run_all`. A failed
  job stays failed; the user runs the schedule again.
- A reminder can be up to about 30 s late, and a machine asleep at the due
  time sees it missed, not fired.
- [ADR 0005](0005-command-model.md) is not amended: the schedules add no
  path around the Command.
