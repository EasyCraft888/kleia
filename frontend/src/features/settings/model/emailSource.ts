import type { DocumentsView } from '../api/documents'
import type { EmailSource, KnowledgeView, Rule } from '../api/knowledge'
import { remoteEmbedder, remoteStore } from './destinations'

/** The "since" presets of an email source, in months. */
export const SINCE_PRESETS = [3, 6, 12] as const

/** The since date an email source starts at: 12 months ago. */
export const DEFAULT_SINCE_MONTHS = 12

const pad = (n: number) => String(n).padStart(2, '0')

/**
 * The day `months` months before `today`, as YYYY-MM-DD in the local
 * calendar: the fixed date a preset writes. A day the target month does
 * not have is its last one (31 May − 3 months = 28 or 29 February).
 */
export function monthsBefore(today: Date, months: number): string {
  const year = today.getFullYear()
  const month = today.getMonth() - months
  const last = new Date(year, month + 1, 0).getDate()
  const d = new Date(year, month, Math.min(today.getDate(), last))
  return `${String(d.getFullYear())}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

/** Whether `d` is dot-separated labels of letters, digits and inner hyphens. */
function validDomain(d: string): boolean {
  return (
    d !== '' &&
    d
      .split('.')
      .every(
        (label) => label !== '' && !label.startsWith('-') && !label.endsWith('-') && /^[\p{L}\p{Nd}-]+$/u.test(label),
      )
  )
}

/**
 * Whether a sender rule's value is an address or an "@domain", as the
 * backend's scope.validSender decides (knowledge.invalid_rule_value).
 */
export function validSender(value: string): boolean {
  const at = value.indexOf('@')
  if (at < 0) {
    return false
  }
  const local = value.slice(0, at)
  if (!validDomain(value.slice(at + 1))) {
    return false
  }
  // As Go's unicode.IsSpace and unicode.IsControl (C0, DEL and C1).
  // eslint-disable-next-line no-control-regex -- control characters are what is refused
  return local === '' || !/[\s\u0000-\u001f\u007f-\u009f<>,;]/u.test(local)
}

/** The senders typed in a field: separated by commas, spaces or lines. */
export function senders(text: string): string[] {
  return text.split(/[\s,;]+/).filter((s) => s !== '')
}

/** The dimensions of the rules naming a contact or a group of contacts (ADR 0081). */
export const CONTACT_DIMENSIONS = ['contact', 'contact_group'] as const

/** Whether a rule names a contact or a group of contacts. */
export function contactRule(r: Rule): boolean {
  return (CONTACT_DIMENSIONS as readonly string[]).includes(r.dimension)
}

/** What the dialog shows of a source: the other rules are kept as they are. */
const SHOWN = {
  include: ['folder', 'sender', 'since', ...CONTACT_DIMENSIONS],
  exclude: ['sender', ...CONTACT_DIMENSIONS],
}

/** What the "Add emails" dialog edits. */
export interface EmailDraft {
  account: string
  folders: string[]
  include: string
  exclude: string
  /** YYYY-MM-DD, or '' for all the mail: the earliest since of the source. */
  since: string
  /** The contacts and groups whose addresses are included, and excluded (ADR 0081). */
  people: { include: Rule[]; exclude: Rule[] }
  /**
   * The rules of the source the dialog does not show (an excluded folder,
   * a dimension it does not know…), and its since values as they were:
   * saved back untouched (since: while the date shown is not changed).
   */
  untouched?: { include: Rule[]; exclude: Rule[]; since: string[] }
}

/** A new draft: no account yet, since 12 months before `today`. */
export function newDraft(today: Date): EmailDraft {
  return {
    account: '',
    folders: [],
    include: '',
    exclude: '',
    since: monthsBefore(today, DEFAULT_SINCE_MONTHS),
    people: { include: [], exclude: [] },
  }
}

/** The draft of an existing source, to edit it. */
export function draftOf(source: EmailSource): EmailDraft {
  const values = (rules: Rule[], dimension: string) =>
    rules.filter((r) => r.dimension === dimension).map((r) => r.value)
  const since = values(source.include, 'since')
  return {
    account: source.account,
    folders: values(source.include, 'folder'),
    include: values(source.include, 'sender').join(', '),
    exclude: values(source.exclude, 'sender').join(', '),
    // YYYY-MM-DD sorts as dates: the first is the earliest, the one that counts.
    since: [...since].sort()[0] ?? '',
    people: { include: source.include.filter(contactRule), exclude: source.exclude.filter(contactRule) },
    untouched: {
      include: source.include.filter((r) => !SHOWN.include.includes(r.dimension)),
      exclude: source.exclude.filter((r) => !SHOWN.exclude.includes(r.dimension)),
      since,
    },
  }
}

/** The senders of the draft the backend would refuse, include then exclude. */
export function invalidSenders(draft: EmailDraft): string[] {
  return [...senders(draft.include), ...senders(draft.exclude)].filter((s) => !validSender(s))
}

/** The source a draft saves: the rules chosen, and those it did not show. */
export function sourceOf(draft: EmailDraft): EmailSource {
  const rules = (dimension: string, values: string[]) => values.map((value) => ({ dimension, value }))
  const untouched = draft.untouched ?? { include: [], exclude: [], since: [] }
  const shownSince = [...untouched.since].sort()[0] ?? ''
  const since = draft.since === shownSince ? untouched.since : draft.since === '' ? [] : [draft.since]
  return {
    account: draft.account,
    include: [
      ...rules('folder', draft.folders),
      ...rules('sender', senders(draft.include)),
      ...rules('since', since),
      ...draft.people.include,
      ...untouched.include,
    ],
    exclude: [...rules('sender', senders(draft.exclude)), ...draft.people.exclude, ...untouched.exclude],
  }
}

/**
 * The document types an attachment of an indexed email is read as, through
 * the routes of document analysis (ADR 0068 § Attachments): the documents
 * the index reads. A plain-text attachment is read as it is.
 */
const ATTACHMENT_TYPES = new Set(['pdf', 'office', 'ebook'])

/**
 * The remote modules the routes give an attachment of an indexed email
 * to: those listed for its types that already have their consent (a
 * remote module without one reads nothing), in the order of the routes.
 */
export function attachmentModules(documents: DocumentsView | undefined): string[] {
  const consented = new Set((documents?.modules ?? []).filter((m) => m.remote && m.consented).map((m) => m.id))
  const ids = (documents?.types ?? []).filter((t) => ATTACHMENT_TYPES.has(t.type)).flatMap((t) => t.modules ?? [])
  return [...new Set(ids.filter((id) => consented.has(id)))]
}

/** A place the indexed emails go off this computer: their content, or only their attachments. */
export interface EmailDestination {
  host: string
  attachments: boolean
}

/**
 * Where indexed emails go off this computer: their content to the
 * embedder, when remote (named by `name`), and to the store's host, when
 * remote and not trusted; their attachments to the remote modules of
 * `modules` (attachmentModules, named). Empty: they stay here.
 */
export function emailDestinations(
  view: KnowledgeView,
  name: (provider: string) => string,
  modules: string[] = [],
): EmailDestination[] {
  const embedder = remoteEmbedder(view)
  const store = remoteStore(view)
  const content = [...(embedder === undefined ? [] : [name(embedder)]), ...(store === undefined ? [] : [store])]
  return [
    ...content.map((host) => ({ host, attachments: false })),
    ...modules.map((host) => ({ host, attachments: true })),
  ]
}

/** Whether a scope of the section holds an email source. */
export function hasEmailSources(view: KnowledgeView): boolean {
  return (view.scopes ?? []).some((s) => (s.emails ?? []).length > 0)
}
