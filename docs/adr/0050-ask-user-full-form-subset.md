# 0050 – ask_user uses the full form subset

- Status: accepted
- Date: 2026-11-24
- Amends: [0009](0009-generated-forms-json-schema.md) in part (the schema of
  `ask_user`)

## Context

ADR 0009 defines one subset of JSON Schema for every generated form:
primitive fields, enums, arrays of primitives, one level of sections, and
`required`. It then narrows `ask_user` further, to the MCP elicitation
subset: a flat object of primitive fields.

With that narrower subset, the agent cannot ask for a list (three guests'
names), several values of a choice (the days that suit), or grouped fields.
It asks one field per option instead, or falls back to free text it then has
to parse. Yet the renderer, the frontend validator and the backend validator
already handle the whole shared subset for module and plugin settings.

## Decision

- **`ask_user` accepts the shared form subset** of ADR 0009, checked by
  `schemaform.CheckSubset`. That adds arrays of primitives (with `minItems`,
  `maxItems`, `uniqueItems`) and one level of object fields shown as sections.
- **An array of enum values is a multi-select.** It is shown as a group of
  checkboxes, for every generated form. Other arrays stay a tag list.
- **No secret, at any depth.** A `"format": "password"` field is refused
  wherever it is, sections included.
- **The refusal names the cause.** A schema outside the subset ends the call
  with `invalid_args` before anything is shown. The note sent back to the
  model gives the path and the keyword, so it can fix its schema and retry.
- **The tool description lists the subset** with a short example, so the
  model knows `required`, multi-select and sections are available.

MCP elicitation requests stay a strict subset of what the form accepts: a
plugin asking through MCP later uses the same check and the same component.

## Consequences

- The agent collects lists, multi-select answers and grouped data in one
  question.
- Every generated form shows arrays of enum values as checkboxes, not only
  agent questions.
- The tool description is longer: it is sent with every request, so it stays
  short.
- Conditional fields, arrays of objects and presentation hints are still out
  of the subset. They need their own decision.
