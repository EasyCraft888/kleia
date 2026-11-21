# Superseded — job queue, cron, and cache

Replaced on 2026-11-22 by [schedules.md](schedules.md).

The design in this file was a persistent job queue, a scheduler, and a RAM
cache. Its worker called `registry.Execute` with an empty conversation and
`Contaminated: false`. The architecture audit records that as K-6. That
worker is not built.

The replacement is one schedule table and a loop. An agent schedule runs
through `session.Manager.Start`, so contamination and confirmation stay those
of the conversation. The cache registry is not part of it.
