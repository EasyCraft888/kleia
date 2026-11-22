import { logger } from '@/shared/logging'

/**
 * An error as the backend sends it: a code of the Go catalogue
 * (`internal/errcode`) and its parameters, never human text (E7-12).
 */
export interface AppError {
  code: string
  params: Record<string, string>
  /** Per-field errors of a form (ADR 0009). */
  fields?: FieldError[]
}

/** A per-field error, as the backend reports it. */
export interface FieldError {
  instancePath: string
  keyword: string
  params?: Record<string, string>
}

export const INTERNAL: AppError = { code: 'internal', params: {} }

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function asPayload(value: unknown): AppError | undefined {
  if (!isRecord(value) || typeof value['code'] !== 'string') {
    return undefined
  }
  const params: Record<string, string> = {}
  const raw = value['params']
  if (isRecord(raw)) {
    for (const [key, param] of Object.entries(raw)) {
      params[key] = String(param)
    }
  }
  const out: AppError = { code: value['code'], params }
  const fields = value['fields']
  if (Array.isArray(fields)) {
    out.fields = fields.filter(isRecord).map((f) => {
      const field: FieldError = {
        instancePath: typeof f['instancePath'] === 'string' ? f['instancePath'] : '',
        keyword: typeof f['keyword'] === 'string' ? f['keyword'] : '',
      }
      if (isRecord(f['params'])) {
        field.params = Object.fromEntries(Object.entries(f['params']).map(([k, v]) => [k, String(v)]))
      }
      return field
    })
  }
  return out
}

/**
 * Reads the error of a failed binding call (a Wails RuntimeError whose
 * `cause` is the payload) or of an event (`{ code, params }`). Anything else
 * is an internal error.
 */
export function toAppError(error: unknown): AppError {
  const direct = asPayload(error)
  if (direct !== undefined) {
    return direct
  }
  if (error instanceof Error) {
    const cause = typeof error.cause === 'string' ? safeParse(error.cause) : error.cause
    const payload = asPayload(cause)
    if (payload !== undefined) {
      return payload
    }
  }
  return INTERNAL
}

function safeParse(text: string): unknown {
  try {
    return JSON.parse(text) as unknown
  } catch {
    return undefined
  }
}

/** Locale key of a code: `errors.<code>`. */
export function errorKey(code: string): string {
  return `errors.${code}`
}

/**
 * Message of an error in the active locale. An unknown code (a backend newer
 * than the interface, or a missing translation) shows a generic message with
 * the code, and is logged.
 */
export function errorMessage(translator: Translator, error: AppError): string {
  const key = errorKey(error.code)
  if (translator.exists(key)) {
    return translator.t(key, error.params)
  }
  logger.error(`errors: no translation for the code "${error.code}"`, error.params)
  return translator.t('errors.unknown', { code: error.code })
}

/** The part of i18next that maps codes to messages. */
export interface Translator {
  t: (key: string, params: Record<string, string>) => string
  exists: (key: string) => boolean
}

/**
 * Codes come from the backend: their keys are only known at runtime, so the
 * typed `t` of i18next is called through a plain signature.
 */
export function untyped(t: unknown): Translator['t'] {
  return t as Translator['t']
}
