import type { ErrorSchema, RJSFValidationError } from '@rjsf/utils'

/** A per-field error, as the backend and ajv report it (ADR 0009). */
export interface FieldError {
  instancePath: string
  keyword: string
  params?: Record<string, string | undefined>
}

export type Translate = (key: string, params: Record<string, string>) => string

function stringParams(params: Record<string, unknown> | undefined): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [key, value] of Object.entries(params ?? {})) {
    if (value === undefined || value === null) {
      continue
    }
    if (Array.isArray(value)) {
      out[key] = value.map((v) => (typeof v === 'string' ? v : JSON.stringify(v))).join(', ')
    } else if (typeof value === 'string') {
      out[key] = value
    } else {
      out[key] = JSON.stringify(value)
    }
  }
  return out
}

/** Message of a keyword error, from the locale key form.error.<keyword>. */
export function keywordMessage(
  t: Translate,
  exists: (key: string) => boolean,
  keyword: string,
  params: Record<string, unknown> | undefined,
): string {
  const key = `form.error.${keyword}`
  return t(exists(key) ? key : 'form.error.unknown', stringParams(params))
}

/** Field path of an error: a missing property belongs to that property. */
function pathOf(error: FieldError): string[] {
  const parts = error.instancePath.split('/').filter((p) => p !== '')
  const missing = error.params?.['missingProperty']
  if (error.keyword === 'required' && missing !== undefined && missing !== '') {
    parts.push(missing)
  }
  return parts.map((p) => p.replaceAll('~1', '/').replaceAll('~0', '~'))
}

/** Backend errors as RJSF extra errors, under the field concerned. */
export function toErrorSchema(errors: readonly FieldError[], message: (error: FieldError) => string): ErrorSchema {
  const root: Record<string, unknown> = {}
  for (const error of errors) {
    let node = root
    for (const part of pathOf(error)) {
      const next = (node[part] ?? {}) as Record<string, unknown>
      node[part] = next
      node = next
    }
    const list = (node['__errors'] ?? []) as string[]
    list.push(message(error))
    node['__errors'] = list
  }
  return root as ErrorSchema
}

/** ajv errors, messages replaced by the locale ones. */
export function translateErrors(
  errors: RJSFValidationError[],
  t: Translate,
  exists: (key: string) => boolean,
): RJSFValidationError[] {
  return errors.map((error) => ({
    ...error,
    message: keywordMessage(t, exists, error.name ?? '', error.params as Record<string, unknown> | undefined),
  }))
}
