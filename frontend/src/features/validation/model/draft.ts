import { validateArgs, type FieldError } from '@/shared/ui/form'

/** An email draft as email.send takes it (E10-5). */
export interface EmailDraft {
  to: string[]
  cc: string[]
  bcc: string[]
  subject: string
  body: string
}

/** The draft as the user types it: the recipients are free text. */
export interface DraftText {
  to: string
  cc: string
  bcc: string
  subject: string
  body: string
}

export type RecipientField = 'to' | 'cc' | 'bcc'

export const recipientFields: readonly RecipientField[] = ['to', 'cc', 'bcc']

/** Addresses typed in a field: split on , ; or a new line, trimmed, empties dropped. */
export function splitAddresses(text: string): string[] {
  return text
    .split(/[,;\n]/)
    .map((a) => a.trim())
    .filter((a) => a !== '')
}

function joined(value: unknown): string {
  if (Array.isArray(value)) {
    return value.filter((v): v is string => typeof v === 'string').join(', ')
  }
  return typeof value === 'string' ? value : ''
}

/** The text of the draft proposed by the model. */
export function draftTextOf(args: Record<string, unknown>): DraftText {
  return {
    to: joined(args['to']),
    cc: joined(args['cc']),
    bcc: joined(args['bcc']),
    subject: typeof args['subject'] === 'string' ? args['subject'] : '',
    body: typeof args['body'] === 'string' ? args['body'] : '',
  }
}

export function draftOf(text: DraftText): EmailDraft {
  return {
    to: splitAddresses(text.to),
    cc: splitAddresses(text.cc),
    bcc: splitAddresses(text.bcc),
    subject: text.subject,
    body: text.body,
  }
}

/**
 * The arguments of the edited draft: the proposal with the draft's fields;
 * an empty cc or bcc the proposal did not have stays absent.
 */
export function draftArgs(args: Record<string, unknown>, draft: EmailDraft): Record<string, unknown> {
  const kept = (field: 'cc' | 'bcc') => (draft[field].length > 0 || field in args ? { [field]: draft[field] } : {})
  return { ...args, to: draft.to, ...kept('cc'), ...kept('bcc'), subject: draft.subject, body: draft.body }
}

/** Problems of a draft: the schema's (an invalid address), and no recipient at all. */
export interface DraftProblems {
  fields: FieldError[]
  noRecipient: boolean
}

export function draftProblems(schema: unknown, args: Record<string, unknown>, draft: EmailDraft): DraftProblems {
  return {
    fields: schema === undefined || schema === null ? [] : validateArgs(schema, args),
    noRecipient: draft.to.length + draft.cc.length + draft.bcc.length === 0,
  }
}

/** The errors of one field: /to, /to/1… */
export function errorsOf(errors: readonly FieldError[], field: string): FieldError[] {
  return errors.filter((e) => e.instancePath === `/${field}` || e.instancePath.startsWith(`/${field}/`))
}
