import Form from '@rjsf/core'
import { generateTemplates } from '@rjsf/shadcn'
import type { RegistryWidgetsType, RJSFSchema, UiSchema } from '@rjsf/utils'
import { useMemo, type ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { pointer, type SchemaFormContext } from './context'
import { keywordMessage, toErrorSchema, translateErrors, type FieldError } from './errors'
import {
  ArrayFieldItemTemplate,
  ArrayFieldTemplate,
  ErrorListTemplate,
  FieldErrorTemplate,
  FieldTemplate,
  ObjectFieldTemplate,
} from './templates'
import { validator } from './validator'
import { widgets } from './widgets'

const templates = {
  ...generateTemplates(),
  FieldTemplate,
  FieldErrorTemplate,
  ObjectFieldTemplate,
  ArrayFieldTemplate,
  ArrayFieldItemTemplate,
  ErrorListTemplate,
  ButtonTemplates: { ...generateTemplates().ButtonTemplates, SubmitButton: () => null },
}

export interface SchemaFormProps {
  /** JSON Schema (object, supported subset of ADR 0009). */
  schema: unknown
  uiSchema?: unknown
  value: unknown
  onChange: (value: unknown) => void
  /** Per-field errors returned by the backend on save. */
  errors?: readonly FieldError[]
  /** Secret fields (JSON pointers) and whether a value is stored. */
  secrets?: Record<string, boolean>
  /**
   * Locale key prefix of a built-in module's labels ("modules.notes.fields"):
   * <prefix>.<field> when it exists, else the schema title; the help shown
   * under a field is <prefix>.help.<field>, when it exists; an enum value is
   * labelled <prefix>.options.<field>.<value>, when it exists. Plugin labels
   * are shown as provided.
   */
  labelKey?: string
  disabled?: boolean
  /**
   * Widgets of the feature that renders the form, by the name a uiSchema
   * gives them ("ui:widget"), merged over the form's own.
   */
  widgets?: RegistryWidgetsType
  /** Footer (Save, Cancel…). */
  children?: ReactNode
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** The fields of an object, the ones its conditions add included (ADR 0051). */
function fieldsOf(schema: unknown): Record<string, unknown> {
  if (!isRecord(schema)) {
    return {}
  }
  const out: Record<string, unknown> = isRecord(schema['properties']) ? { ...schema['properties'] } : {}
  for (const branch of Array.isArray(schema['allOf']) ? (schema['allOf'] as unknown[]) : []) {
    const then = isRecord(branch) ? branch['then'] : undefined
    if (isRecord(then) && isRecord(then['properties'])) {
      Object.assign(out, then['properties'])
    }
  }
  return out
}

/**
 * Default presentation from the schema: checkboxes for arrays of enum values,
 * tags for other arrays, repeated groups item by item, secrets masked.
 */
function defaultUi(schema: unknown, ui: unknown): UiSchema {
  const out: Record<string, unknown> = isRecord(ui) ? { ...ui } : {}
  for (const [name, field] of Object.entries(fieldsOf(schema))) {
    if (!isRecord(field)) {
      continue
    }
    const own: Record<string, unknown> = isRecord(out[name]) ? { ...out[name] } : {}
    const items = isRecord(field['items']) ? field['items'] : {}
    if (field['type'] === 'array' && items['type'] === 'object') {
      own['items'] = defaultUi(items, own['items'])
    } else if (field['type'] === 'array' && own['ui:widget'] === undefined) {
      own['ui:widget'] = items['enum'] === undefined ? 'TagsWidget' : 'CheckboxesWidget'
    }
    if (
      (field['type'] === 'number' || field['type'] === 'integer') &&
      field['enum'] === undefined &&
      own['ui:widget'] === undefined
    ) {
      own['ui:widget'] = 'NumberWidget'
    }
    // A secret is always masked; one the form never shows may be hidden.
    if (field['format'] === 'password' && own['ui:widget'] !== 'hidden') {
      own['ui:widget'] = 'PasswordWidget'
    }
    if (field['type'] === 'object') {
      Object.assign(own, defaultUi(field, own))
    }
    out[name] = own
  }
  return out as UiSchema
}

/**
 * The one renderer of generated forms (ADR 0009): module and plugin
 * settings, tool arguments, agent questions. ajv validates each field as the
 * user types; the backend validates again and its errors show under the
 * fields.
 */
export function SchemaForm({
  schema,
  uiSchema,
  value,
  onChange,
  errors = [],
  secrets = {},
  labelKey,
  disabled = false,
  widgets: extraWidgets,
  children,
}: SchemaFormProps) {
  const { t, i18n } = useTranslation()
  const tr = t as unknown as (key: string, params?: Record<string, string>) => string
  const exists = (key: string) => i18n.exists(key)
  const context: SchemaFormContext = {
    secrets,
    label: (name, fallback) => {
      const key = labelKey === undefined ? undefined : `${labelKey}.${name}`
      if (key !== undefined && i18n.exists(key)) {
        return tr(key)
      }
      return fallback === '' ? name : fallback
    },
    help: (name) => {
      const key = labelKey === undefined ? undefined : `${labelKey}.help.${name}`
      return key !== undefined && i18n.exists(key) ? tr(key) : undefined
    },
    option: (name, value, fallback) => {
      const key = labelKey === undefined ? undefined : `${labelKey}.options.${name}.${value}`
      return key !== undefined && i18n.exists(key) ? tr(key) : fallback
    },
  }
  const ui = useMemo(() => defaultUi(schema, uiSchema), [schema, uiSchema])
  const allWidgets = useMemo(
    () => (extraWidgets === undefined ? widgets : { ...widgets, ...extraWidgets }),
    [extraWidgets],
  )
  const extraErrors = useMemo(
    () =>
      errors.length === 0 ? undefined : toErrorSchema(errors, (e) => keywordMessage(tr, exists, e.keyword, e.params)),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [errors, i18n.language],
  )

  return (
    <Form
      schema={schema as RJSFSchema}
      uiSchema={ui}
      formData={value}
      validator={validator}
      widgets={allWidgets}
      templates={templates}
      formContext={context}
      disabled={disabled}
      liveValidate="onChange"
      showErrorList={false}
      noHtml5Validate
      {...(extraErrors === undefined ? {} : { extraErrors })}
      transformErrors={(list) => translateErrors(list, tr, exists)}
      onChange={(event) => {
        onChange(event.formData)
      }}
    >
      {children ?? <></>}
    </Form>
  )
}

export { pointer }
