# 0031 – Wasm plugin crash

- Status: superseded by [0086](0086-refocus.md)
- Date: 2026-11-22

## Context

[ADR 0003](0003-wasm-plugins.md) runs plugins in-process.
[ADR 0034](0034-wasm-host-abi.md) says a cancelled or timed-out call is
not a crash, and that the sandbox may replace the instance on cancel.
The supervisor still has to decide when a plugin has failed, what it
removes from the tool list, and what it tells the user. That state must
not be written beside `enabled`: the configuration switch is the user's,
not a failure flag.

## Decision

A lifecycle failure is the loss of the instance: compilation or
instantiation failed, or the instance is closed. A guest error, a trap
that leaves the instance callable, a Command timeout and a user
cancellation are call outcomes. They do not count, and the host does
not close the instance to make them count.

The counter counts consecutive failures to reach a serving instance
(the instance is up and its tools are registered). A completed start
resets it. The counter and the failed state are process memory. On the
third failure the supervisor unregisters that plugin's tool prefix and
notifies once (`plugin.failed`).

Inside the run, the user leaves failed by turning the plugin off and
on, or by reinstalling. Off clears the counter and moves the plugin to
stopped without notifying and without registering tools. On, and
reinstall, start it again from zero. The next process start does the
same for every enabled plugin, because no flag was stored, and quitting
itself sends no notification.

Enabled in the configuration is not the failure flag. A failed plugin
stays enabled until the user turns it off. The notification parameter
is the plugin id only. The trap text is not a parameter.

## Consequences

- The prefix removed on failure is `local.<id>`, the same string
  `host.Plugin.Close` passes to `UnregisterPrefix`. The bare prefix
  `local` is never removed, so one plugin's failure does not drop every
  local plugin.
- Backoff between attempts is injected. The default delays grow: 200ms,
  then 400ms, then 800ms. A test wait returns immediately and does not
  read the clock.
- Nothing is written to the configuration when a plugin fails.
  Restarting the process starts every enabled plugin from zero and does
  not send `plugin.failed` for the previous run.
- The install screen and the SDK are unchanged by this decision.
