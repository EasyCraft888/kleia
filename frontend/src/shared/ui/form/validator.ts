import type { RJSFSchema } from '@rjsf/utils'
import { customizeValidator } from '@rjsf/validator-ajv8'
import Ajv2020 from 'ajv/dist/2020'
import type { FieldError } from './errors'

/**
 * ajv for JSON Schema Draft 2020-12 (ADR 0009). It checks the same keyword
 * (format: email), checked again by the backend. Shared by SchemaForm and
 * validateArgs.
 */
export const validator = customizeValidator({ AjvClass: Ajv2020 })

interface AjvError {
  instancePath?: string
  keyword?: string
  params?: Record<string, unknown>
}

function stringParams(params: Record<string, unknown> | undefined): Record<string, string | undefined> {
  const out: Record<string, string | undefined> = {}
  for (const [key, value] of Object.entries(params ?? {})) {
    out[key] = typeof value === 'string' ? value : JSON.stringify(value)
  }
  return out
}

/**
 * Errors of a value against a tool's schema, as the user types, outside a
 * SchemaForm (a dedicated approval view): the same validation as the
 * generated forms, the same FieldError as the backend. Messages come from
 * keywordMessage (form.error.<keyword>).
 */
export function validateArgs(schema: unknown, value: unknown): FieldError[] {
  const { errors } = validator.rawValidation<AjvError>(schema as RJSFSchema, value)
  return (errors ?? []).map((e) => ({
    instancePath: e.instancePath ?? '',
    keyword: e.keyword ?? '',
    params: stringParams(e.params),
  }))
}
