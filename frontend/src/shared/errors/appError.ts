import { logger } from '@/shared/logging'
import { formatBytes } from '@/shared/lib/format'
import { providerName } from '@/shared/lib/providers'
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
    const params = withCount(error.code, error.params, localizedParams(translator, error.code, error.params))
    const message = translated(translator, key, error, params)
    // The generic word of a missing provider is written in lower case: it
    // starts the sentence in most messages.
    return withoutProvider(error) ? capitalized(message, translator.locale) : message
  }
  logger.error(`errors: no translation for the code "${error.code}"`, error.params)
  return translator.t('errors.unknown', { code: error.code })
}

function translated(
  translator: Translator,
  key: string,
  error: AppError,
  params: Record<string, string | number>,
): string {
  const missing = UNKNOWN_CONTEXT[error.code]
  // The message without the parameter, when the backend could not give it.
  if (missing !== undefined && error.params[missing] === undefined) {
    return translator.t(key, { ...params, context: 'unknown' })
  }
  // The variant a parameter names (errors.<code>§<value>), when it has one.
  const named = CONTEXT_PARAMS[error.code]
  const context = named === undefined ? undefined : error.params[named]
  return translator.t(
    key,
    context !== undefined && translator.exists(`${key}§${context}`) ? { ...params, context } : params,
  )
}

/** Whether a code that names a model provider came without it. */
function withoutProvider(error: AppError): boolean {
  const formats = PARAM_FORMATS[error.code] ?? {}
  return Object.entries(formats).some(([name, format]) => format === 'provider' && error.params[name] === undefined)
}

function capitalized(text: string, locale: string): string {
  return text.charAt(0).toLocaleUpperCase(locale) + text.slice(1)
}

/**
 * How a parameter is shown: bytes in binary units, an attachment kind or a
 * document type through its locale key, a model provider by its name.
 */
type ParamFormat = 'bytes' | 'attachmentKind' | 'documentType' | 'provider'

/**
 * The parameters of a code that are not shown as they come (E17-4): sizes
 * in bytes ("32 MB", the unit of the settings), attachment kinds through
 * `attachmentKinds.<kind>`, document types through `documents.types.<type>`,
 * model providers by their name (F1-2), never their raw code.
 */
const PARAM_FORMATS: Readonly<Record<string, Readonly<Record<string, ParamFormat>>>> = {
  'attachment.too_large': { size: 'bytes', limit: 'bytes' },
  'attachment.message_too_large': { size: 'bytes', limit: 'bytes' },
  'attachment.images_too_large': { size: 'bytes', limit: 'bytes' },
  'attachment.kind_not_supported': { kind: 'attachmentKind' },
  'attachment.unsupported_by_model': { kind: 'attachmentKind' },
  'attachment.over_budget': { size: 'bytes', limit: 'bytes' },
  'document_analysis.not_configured': { type: 'documentType' },
  'model.unauthorized': { provider: 'provider' },
  'model.unreachable': { provider: 'provider' },
  'model.rate_limited': { provider: 'provider' },
  'model.context_too_long': { provider: 'provider' },
  'model.not_found': { provider: 'provider' },
}

/**
 * The codes whose parameter may be missing (the language a provider
 * detected, E17-13; the delay a model provider asked for, F1-2): without it,
 * the message of the "unknown" context (`errors.<code>§unknown`).
 */
const UNKNOWN_CONTEXT: Readonly<Record<string, string>> = {
  'transcription.language_unsupported': 'language',
  'model.rate_limited': 'retry_after',
}

/**
 * The codes whose message has variants named by a parameter: its value is
 * the context of the message (`errors.<code>§<value>`, E38-2: a
 * `transcription.file_too_large` with `source: provider` is a part the
 * provider refused; E45-4: a `settings.provider_timeout` with
 * `capability: transcription` is a recording the toolkit took too long on;
 * F1-3: a `model.unreachable` with `reason: timeout` is a provider that sent
 * nothing in time).
 */
const CONTEXT_PARAMS: Readonly<Record<string, string>> = {
  'transcription.file_too_large': 'source',
  'settings.provider_timeout': 'capability',
  'settings.invalid_constraint': 'kind',
  'model.unreachable': 'reason',
}

/**
 * The codes whose message has plural forms (`errors.<code>_one`): the
 * parameter that counts, given to i18next as its `count`, a number.
 */
const PLURAL_PARAMS: Readonly<Record<string, string>> = {
  'dictation.too_long': 'limit',
  'model.rate_limited': 'retry_after',
}

function withCount(
  code: string,
  raw: Record<string, string>,
  params: Record<string, string>,
): Record<string, string | number> {
  const name = PLURAL_PARAMS[code]
  const count = name === undefined ? undefined : Number(raw[name])
  return count === undefined || !Number.isFinite(count) ? params : { ...params, count }
}

function formatParam(translator: Translator, format: ParamFormat, value: string): string {
  if (format === 'provider') {
    return providerName(value)
  }
  if (format === 'bytes') {
    const bytes = Number(value)
    return value.trim() === '' || !Number.isFinite(bytes)
      ? value
      : formatBytes(bytes, translator.locale, { binary: true })
  }
  // A document type under the name the Documents section lists it by (E38-9).
  const key = format === 'documentType' ? `documents.types.${value}` : `attachmentKinds.${value}`
  // An unknown kind or type (a newer backend) is shown as it comes.
  return translator.exists(key) ? translator.t(key, {}) : value
}

function localizedParams(translator: Translator, code: string, params: Record<string, string>): Record<string, string> {
  const formats = PARAM_FORMATS[code]
  if (formats === undefined) {
    return params
  }
  const out = { ...params }
  for (const [name, format] of Object.entries(formats)) {
    const value = params[name]
    if (value !== undefined) {
      out[name] = formatParam(translator, format, value)
    } else if (format === 'provider') {
      // A provider the backend could not name: a generic word, never the
      // raw placeholder.
      out[name] = translator.t('errors.model.unnamedProvider', {})
    }
  }
  return out
}

/** The part of i18next that maps codes to messages. */
export interface Translator {
  t: (key: string, params: Record<string, string | number>) => string
  exists: (key: string) => boolean
  /** The active locale, for the numbers of the parameters. */
  locale: string
}

/**
 * Codes come from the backend: their keys are only known at runtime, so the
 * typed `t` of i18next is called through a plain signature.
 */
export function untyped(t: unknown): Translator['t'] {
  return t as Translator['t']
}

/** The translator of an i18next instance, in its active language. */
export function translatorOf(i18n: { t: unknown; exists: (key: string) => boolean; language: string }): Translator {
  return {
    t: (key, params) => untyped(i18n.t)(key, params),
    exists: (key) => i18n.exists(key),
    locale: i18n.language,
  }
}
