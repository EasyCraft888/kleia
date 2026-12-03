# 0005 – Command model for tool execution

- Status: accepted
- Date: 2026-11-21

## Context

Non-negotiable rule: only the user decides, in their configuration, that a
tool is automatic, to confirm or forbidden. Neither the model, nor a module,
nor a plugin can set or bypass this level. External content (email, web
page) can contain a prompt injection: a tainted session must no longer
trigger a side effect without confirmation.

Letting each module check its permissions itself exposes to omissions. Go
has neither inheritance nor abstract classes to impose a mandatory passage:
it has to be obtained through composition and field visibility.

## Decision

Every tool execution goes through a `Command` type of the
`internal/command` package, which belongs to the core:

- a module or a plugin writes only its business logic, through the
  `Handler` interface (`Spec`, `Effects`, `Run`);
- the core wraps each handler in a `Command` with unexported fields,
  obtained solely through its constructor;
- the registry (`internal/registry`) accepts only `*Command` values;
- `Execute` always runs, in this order: integrity (an empty `Command`
  refuses to execute), validation of the arguments against the schema,
  permission resolution (tainted + side effect: "automatic" becomes "to
  confirm"), refusal if forbidden, call to the Approver if to confirm
  (edited arguments validated again), a last check of what the decision
  rested on, execution of `Run` with a maximum delay and cancellation, journal whatever the outcome, marking of the
  result as untrusted by the `Command`, never by the handler;
- the last check: a handler that implements the optional `Escalator`
  ([ADR 0088](0088-artifacts.md)) is asked again, on the arguments that
  will run, just before `Run`. Its answer carries, besides its reasons, a
  `State`: what the decision rests on (the fingerprint of a file), compared
  and journalled, never shown. If the reasons (as a set) or the state differ
  from the escalation the call was decided on (the one read for the edited
  arguments, after an edit), `Run` is not called: the call fails with
  `command.changed_while_waiting`, the model is told to read again and call
  again, and no second dialog is asked in the same call. The journal keeps
  the code of a failed call's coded error and the decided state. The few
  milliseconds between this check and the handler's write are accepted: no
  lock is taken;
- for a plugin, `Run` is only a relay to the Wasm module or the process: the
  check takes place before the plugin receives the call. A module call by a
  plugin goes through the module's `Command`: double check, complete call
  chain passed on to validation and to the journal.

## Consequences

- No execution path bypasses the policy: the compiler prevents it
  (unexported fields), and a test walks through all registered tools to
  verify it.
- The security core fits in two small packages that are easy to audit.
- Modules stay simple: no permission code to write.
- Uniform behaviour for modules and plugins: journal, delays, cancellation,
  taint.
- Trade-off: any evolution of the sequence touches the core; it must be
  covered by the non-bypass tests.
