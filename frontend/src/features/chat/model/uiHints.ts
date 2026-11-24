/**
 * The presentation hints of an agent question (schemaform.CheckUI, checked
 * by the backend before the question is shown), translated into the RJSF
 * uiSchema the form understands.
 *
 *   {"order": ["b"], "fields": {"a": {"widget": "textarea", "placeholder": "…"},
 *                               "s": {"order": […], "fields": {…}},
 *                               "g": {"items": {"order": […], "fields": {…}}}}}
 */

const widgets: Record<string, string> = {
  textarea: 'TextareaWidget',
  radio: 'RadioWidget',
  select: 'SelectWidget',
  checkboxes: 'CheckboxesWidget',
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

export function toUiSchema(ui: unknown): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  if (!isRecord(ui)) {
    return out
  }
  if (Array.isArray(ui['order'])) {
    // RJSF needs every field in ui:order: the fields not listed come after.
    out['ui:order'] = [...ui['order'].filter((n) => typeof n === 'string'), '*']
  }
  const fields = isRecord(ui['fields']) ? ui['fields'] : {}
  for (const [name, hint] of Object.entries(fields)) {
    if (!isRecord(hint)) {
      continue
    }
    if ('items' in hint) {
      out[name] = { items: toUiSchema(hint['items']) }
      continue
    }
    if ('fields' in hint || 'order' in hint) {
      out[name] = toUiSchema(hint)
      continue
    }
    const field: Record<string, unknown> = {}
    const widget = typeof hint['widget'] === 'string' ? widgets[hint['widget']] : undefined
    if (widget !== undefined) {
      field['ui:widget'] = widget
    }
    if (typeof hint['placeholder'] === 'string') {
      field['ui:placeholder'] = hint['placeholder']
    }
    out[name] = field
  }
  return out
}
