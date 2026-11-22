# Plan: persistent job queue + cron scheduler + RAM cache registry

## Context
Kleia needs scheduled/proactive tasks that survive restarts. Today there is no queue, scheduler or
background lifecycle (main.go uses a never-cancelled `context.Background()`, no shutdown ordering).
Permissions are already in RAM (`atomic.Pointer[policy.Policy]` in `internal/command/core.go:35`),
so they need no cache. Decisions made with the user:
- Headless confirm-level tools: **park as pending** (new "awaiting approval" job state, reuse the `validation.pending` notification, resume on approve).
- Cron: **robfig/cron parser only** (ParseStandard for next-fire computation); firing is driven by us from SQLite.
- Storage: **separate `jobs.db`** next to `journal.db`.
- Missed runs: **per-schedule setting** (`skip` | `run_once` | `run_all`), default `run_once`.

## Steps
1. **ADR** (English, next free number — 0011 is the wasm plugin crash): queue + scheduler + cache decision; add row in `docs/adr/README.md` and sidebar in `docs/.vitepress/config.mts`.
2. **Ports** (`internal/ports/jobs.go`, stdlib only): `JobQueue` (Enqueue, Claim, Ack, Fail, Park/Resume, Stats), `ScheduleStore` (CRUD, due), `Job`/`Schedule` types. Update `TestSevenPorts` in `ports_test.go` (rename, add names).
3. **SQLite adapter** (`internal/adapters/sqlite/jobs.go`): `OpenJobs` reusing `open()` (`db.go:29`) with its own `jobsMigrations`; tables `jobs`, `schedules`. Claim via single `UPDATE ... RETURNING` (no pool limit exists, so serialize claims). Times as unix-nanos (`nanos`/`fromNanos`). Add jobs.db path to `appdirs.Dirs` and `Protected()`.
4. **Domain worker + scheduler** (`internal/domain/jobs`): named queues, concurrency limit, retry with backoff, visibility timeout to recover jobs claimed before a crash; scheduler loop computes next fire with robfig parser, enqueues into queues, applies the missed-run policy on startup. Injected clock for tests.
5. **Execution through the security core**: worker runs tools via `registry.Execute` with `Invocation{Conversation:"", Chain:[{CallerScheduler,"scheduler"}], Contaminated:false}`. Add `CallerScheduler` to `ports/approver.go` (+ journal chain encoding). Headless approver parks the request instead of blocking; a UI approval resumes the job.
6. **Notifications**: new codes `job.failed`, `job.completed` in `ports/notifier.go` + en/fr locale keys (`wails/notifications_test.go:87` enforces translation).
7. **Cache registry** (`internal/adapters/cache` or domain): generic TTL+max-size `Cache[K,V]`, `Registry` built once in `cmd/assistant` and injected (no global singleton); hit/miss/eviction/size stats exposed via a Wails service. Migrate `providers/catalog` map cache onto it.
8. **Lifecycle in `cmd/assistant/main.go`**: `signal.NotifyContext`; start worker + scheduler before `desktop.Run()`; cancel and wait after it returns, before DB `Close`. Hook config reload into the Settings `applied` callback. depguard: add new core packages to `.golangci.yml` `core` list.
9. **Docs/UI**: user-guide page for schedules if UI added; frontend work is out of scope for this plan's first pass.

## Verification
- Gherkin scenarios in `features/jobs/*.feature` (tag per ticket), steps in `internal/acceptance`: enqueue, restart survival, retry/backoff, cron fire, each missed-run mode, parked approval resume.
- Unit tests with temp-dir DB and injected clock; `-race` for claim concurrency.
- `task check` green (coverage Go >= 85%).

## Open items
- Backlog epic/tickets to create (GitHub Project #2) before implementation.
- UI for managing schedules not yet scoped.
