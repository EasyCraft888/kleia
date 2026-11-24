# 0051 – Repeated groups and conditional fields in generated forms

- Status: accepted
- Date: 2026-11-24
- Amends: [0009](0009-generated-forms-json-schema.md) in part (the supported
  subset)

## Context

The subset of ADR 0009 has no way to ask for several items of the same
shape (three guests, each with a name and an email), nor for a field that
only matters given another answer (the car plate, only when parking is
needed). ADR 0009 says such a form needs a dedicated view or a new ADR.

The agent needs both through `ask_user` (ADR 0050). RJSF renders arrays of
objects and `if`/`then` natively, and both the frontend (ajv, Draft 2020-12)
and the backend (`santhosh-tekuri/jsonschema`) validate them. What has to be
bounded is the shape: full JSON Schema conditionals are easy to get wrong,
for a model as much as for a person, and a wrong condition silently shows or
hides the wrong fields.

## Decision

The shared subset (`schemaform.CheckSubset`) gains two shapes, and only
these.

- **Repeated groups.** A top-level `array` whose `items` is an object of
  primitive or enum fields, with `required`, `minItems` and `maxItems`. No
  nesting inside an item, and no group inside a section, so the form stays
  at most one level deep.
- **Conditional fields**, on the root object only, in one form:

  ```json
  "allOf": [{"if": {"properties": {"<f>": {"const": <v>}}, "required": ["<f>"]},
             "then": {"properties": {...}, "required": [...]}}]
  ```

  - `<f>` is a top-level enum or boolean field, and `<v>` one of its values.
  - The condition must list `<f>` in `required`: without it, a missing
    answer would satisfy the condition.
  - `then` adds new primitive or enum fields, and may make fields required.
  - No `else`, `oneOf`, `anyOf`, `dependentSchemas` or `not`.
  - A root with `additionalProperties: false` cannot have conditions: in
    Draft 2020-12, the fields a branch adds would count as additional.
- **Secrets are found everywhere.** `schemaform.Secrets` also walks the items
  of a group and the fields of a branch, so `ask_user` refuses them, and a
  settings form stores them in the keychain.
- **Presentation hints follow.** `schemaform.CheckUI` accepts hints for the
  fields of a branch, and for the fields of a group under
  `{"items": {"order", "fields"}}`.
- **The interface.** A group is a titled frame with numbered items, a
  **Remove** button per item, and **Add** while `maxItems` allows. A field
  of a branch appears while its condition holds.

## Consequences

- The agent can collect a list of records, and only the fields that apply,
  in one question.
- Module and plugin settings and edited tool arguments get the same two
  shapes, since the subset is shared.
- A branch field that was filled and then hidden again stays in the answer.
  The backend accepts it, because the schema allows extra fields when there
  are conditions. The model reads the condition field to know whether the
  branch applies.
- Any other conditional form is still refused, with the path and keyword,
  before anything is shown.
