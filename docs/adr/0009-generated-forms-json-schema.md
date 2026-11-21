# 0009 – Generated forms from JSON Schema

- Status: accepted
- Date: 2026-11-21

## Context

Several screens show a form whose shape is not known when the interface is
written:

- module settings, described by `Manifest.ConfigSchema`
  (`internal/modules/module`, E5-5);
- plugin settings, described by the configuration schema of `plugin.yaml`
  (E11-3);
- tool arguments the user edits before approving them (`EditedArgs`), described
  by the tool's `InputSchema` (`internal/command`);
- questions the agent asks the user in the middle of a task.

All of these are already JSON Schema on the Go side: module configurations and
tool arguments are validated with `santhosh-tekuri/jsonschema/v6`, tool schemas
use Draft 2020-12, and MCP (ADR 0004) describes tools and elicitation requests
with the same format. The frontend has no form library yet.

We considered adding zod. It would be a second schema language next to JSON
Schema, with nothing written in it today: every schema comes from Go, a plugin
or the model. Converting JSON Schema to zod at runtime only to validate a form
adds a step without adding a guarantee, since the backend validates again.

## Decision

**JSON Schema is the only form contract.** Every generated form is described
by a JSON Schema Draft 2020-12 schema whose root is an object. No zod, and no
form described in another format.

**One renderer.** A single `SchemaForm` component in
`frontend/src/shared/ui/form` renders every generated form. It is built on
react-jsonschema-form (`@rjsf/core`, `@rjsf/utils`) with
`@rjsf/validator-ajv8` configured for Draft 2020-12 (`Ajv2020`). The theme
starts from `@rjsf/shadcn`; any widget that differs from our `shared/ui`
components is replaced by one built on them, so generated forms look like the
rest of the interface.

**A supported subset.** Fields: `object` (one level of nesting for sections),
`string` with the formats `email`, `uri`, `date` and `date-time`, `number`,
`integer`, `boolean`, `enum`, and arrays of primitives. Constraints:
`required`, `minimum`/`maximum`, `minLength`/`maxLength`, `pattern`,
`default`. A schema outside this subset is refused when it is loaded (module
start, plugin install, tool registration), with a clear error, instead of
producing a broken form. Presentation hints are optional and limited to a
`uiSchema` subset: field order, widget, placeholder, help text.

**Secrets.** A field marked as a secret (`"format": "password"`) is shown
masked, is written to the system
keychain (E5-2) and never appears in the configuration file.

**Validation.** ajv gives immediate feedback on each field. The backend
validates again and stays the authority. Its errors cross the Wails boundary
as structured per-field errors (`instancePath`, `keyword`, `params`) carried
by an error code (E7-12), never as text.

**Text (ADR 0008).**

- Error messages are locale keys per JSON Schema keyword
  (`form.error.<keyword>`), shared by ajv and backend errors.
- Labels of built-in modules are locale keys.
- Labels of plugins come from their manifest, with optional per-locale
  translations; the interface shows them as provided.
- Questions from the agent show the text written by the model.

**Asking the user.** A core tool, `ask_user`, lets the agent ask for
structured input. Its schema follows the MCP elicitation subset: a flat object
of primitive fields, no secrets. The form is shown inline in the conversation
and the answer comes back as the tool result, with one of three outcomes:
`accept` with the data, `decline`, or `cancel`. MCP plugins asking for input
later use the same component.

## Consequences

- Module, plugin, tool and agent forms share one component, one validator and
  one set of error messages.
- Go code that today flattens validation errors into a string
  (`module.describe`, `command.validateArgs`) has to return structured
  per-field errors.
- The subset is narrower than JSON Schema: a module or plugin that needs more
  (conditional fields, `oneOf`) needs a dedicated view or a new ADR.
- The frontend depends on RJSF and ajv; `@rjsf/shadcn` is checked against our
  Tailwind and shadcn/ui versions when E7-10 starts.
- `ask_user` brings data from the user into the agent loop: it is user
  provenance, but a tainted conversation could use it to phish. Secret fields
  are refused, and the form shows who is asking and the taint warning.
